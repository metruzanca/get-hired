package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

func completeJobRating(t *testing.T, st *Store, postingID int64, company string, isJob bool) {
	t.Helper()
	ctx := context.Background()
	claimed, ok, err := st.ClaimPendingPosting(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || claimed.ID != postingID {
		t.Fatalf("claimed %d, ok=%v, want %d", claimed.ID, ok, postingID)
	}
	rating := domain.Rating{
		IsJobPosting: isJob,
		Score:        80,
		Verdict:      "good_match",
		Summary:      "A match.",
		Extracted:    domain.Extracted{Company: company},
	}
	if err := st.CompleteRating(ctx, postingID, rating, "raw", "test/model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizeCompanyName(t *testing.T) {
	cases := map[string]string{
		"Acme, Inc.":          "acme",
		"Acme LLC":            "acme",
		"Acme Labs GmbH":      "acme labs",
		"  AT&T  ":            "at and t",
		"Acme & Sons Limited": "acme and sons",
		"Acme Technologies":   "acme technologies",
		"Co":                  "co",
		"!!!":                 "",
	}
	for input, want := range cases {
		if got := normalizeCompanyName(input); got != want {
			t.Errorf("normalizeCompanyName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestEnsureCompanyMatchesNameAndAlias(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	id1, err := st.EnsureCompany(ctx, "Acme, Inc.")
	if err != nil {
		t.Fatal(err)
	}
	id2, err := st.EnsureCompany(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("normalized names created different companies: %d and %d", id1, id2)
	}
	other, err := st.EnsureCompany(ctx, "Acme Labs")
	if err != nil {
		t.Fatal(err)
	}
	if other == id1 {
		t.Fatal("Acme Labs should be a separate company")
	}
	if _, err := st.RenameCompany(ctx, other, "Acme"); err != nil {
		t.Fatal(err)
	}
	// The old name is now an alias of Acme.
	id3, err := st.EnsureCompany(ctx, "Acme Labs")
	if err != nil {
		t.Fatal(err)
	}
	if id3 != id1 {
		t.Fatalf("alias did not resolve to Acme: %d != %d", id3, id1)
	}
}

func TestCompleteRatingLinksCompany(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting1 := testPosting(t, st, src, "1")
	completeJobRating(t, st, posting1.ID, "Acme, Inc.", true)

	got, err := st.GetPosting(ctx, posting1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CompanyID == 0 {
		t.Fatal("posting was not linked to a company")
	}
	companies, err := st.ListCompanies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(companies) != 1 || companies[0].Name != "Acme, Inc." || companies[0].PostingCount != 1 {
		t.Fatalf("companies = %+v", companies)
	}

	posting2 := testPosting(t, st, src, "2")
	completeJobRating(t, st, posting2.ID, "Acme", true)
	got2, _ := st.GetPosting(ctx, posting2.ID)
	if got2.CompanyID != got.CompanyID {
		t.Fatalf("second posting linked to %d, want %d", got2.CompanyID, got.CompanyID)
	}
	companies, _ = st.ListCompanies(ctx)
	if len(companies) != 1 || companies[0].PostingCount != 2 || companies[0].SourceCount != 1 {
		t.Fatalf("companies after second posting = %+v", companies)
	}
}

func TestCompleteRatingUnlinksNonJob(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	completeJobRating(t, st, posting.ID, "Acme", true)
	if err := st.SetPostingRatingPending(ctx, posting.ID); err != nil {
		t.Fatal(err)
	}
	completeJobRating(t, st, posting.ID, "Acme", false)
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.CompanyID != 0 {
		t.Fatalf("company id = %d, want 0", got.CompanyID)
	}
	companies, _ := st.ListCompanies(ctx)
	if len(companies) != 1 || companies[0].PostingCount != 0 {
		t.Fatalf("company should remain without postings: %+v", companies)
	}
}

func TestCreateCompanyExisting(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	first, err := st.CreateCompany(ctx, CompanyInput{Name: "Acme, Inc."})
	if err != nil {
		t.Fatal(err)
	}
	if !first.Created {
		t.Fatal("first create should be new")
	}
	second, err := st.CreateCompany(ctx, CompanyInput{Name: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Created || second.ID != first.ID {
		t.Fatalf("second = %+v, first = %+v", second, first)
	}
}

func TestSaveCompanyAndApplied(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	created, err := st.CreateCompany(ctx, CompanyInput{Name: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCompany(ctx, created.ID, "https://acme.example", "Met at a meetup.", "2026-01-15"); err != nil {
		t.Fatal(err)
	}
	detail, err := st.GetCompany(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Notes != "Met at a meetup." || detail.AppliedOn != "2026-01-15" || detail.Website != "https://acme.example" {
		t.Fatalf("detail = %+v", detail)
	}
	if err := st.SetCompanyApplied(ctx, created.ID, ""); err != nil {
		t.Fatal(err)
	}
	detail, _ = st.GetCompany(ctx, created.ID)
	if detail.AppliedOn != "" {
		t.Fatalf("applied = %q", detail.AppliedOn)
	}
}

func TestMergeCompanies(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	target, _ := st.EnsureCompany(ctx, "Acme")
	source, _ := st.EnsureCompany(ctx, "Acme Labs")
	if err := st.SaveCompany(ctx, target, "https://acme.example", "Target note.", "2026-03-01"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCompany(ctx, source, "", "Source note.", "2026-01-15"); err != nil {
		t.Fatal(err)
	}
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	if _, err := st.db.ExecContext(ctx, `UPDATE postings SET company_id = ? WHERE id = ?`, source, posting.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.MergeCompany(ctx, source, target); err != nil {
		t.Fatal(err)
	}
	detail, err := st.GetCompany(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if detail.PostingCount != 1 {
		t.Fatalf("posting count = %d", detail.PostingCount)
	}
	if detail.Website != "https://acme.example" {
		t.Fatalf("website = %q", detail.Website)
	}
	if detail.AppliedOn != "2026-01-15" {
		t.Fatalf("applied = %q, want earliest", detail.AppliedOn)
	}
	if detail.Notes != "Target note.\n\nSource note." {
		t.Fatalf("notes = %q", detail.Notes)
	}
	foundAlias := false
	for _, alias := range detail.Aliases {
		if alias == "Acme Labs" {
			foundAlias = true
		}
	}
	if !foundAlias {
		t.Fatalf("aliases = %#v", detail.Aliases)
	}
	if _, err := st.GetCompany(ctx, source); err == nil {
		t.Fatal("source company still exists")
	}
}

func TestRenameCompanyMerges(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	a, _ := st.EnsureCompany(ctx, "Globex")
	b, _ := st.EnsureCompany(ctx, "Globex Labs")
	result, err := st.RenameCompany(ctx, b, "Globex")
	if err != nil {
		t.Fatal(err)
	}
	if result != a {
		t.Fatalf("result = %d, want %d", result, a)
	}
	if _, err := st.GetCompany(ctx, b); err == nil {
		t.Fatal("merged company still exists")
	}
}

func TestBackfillCompanies(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	if _, err := st.db.ExecContext(ctx,
		`UPDATE postings SET rating_status = 'done', is_job_posting = 1 WHERE id = ?`, posting.ID,
	); err != nil {
		t.Fatal(err)
	}
	if err := st.backfillCompanies(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.CompanyID == 0 {
		t.Fatal("posting was not backfilled")
	}
	companies, _ := st.ListCompanies(ctx)
	if len(companies) != 1 || companies[0].PostingCount != 1 {
		t.Fatalf("companies = %+v", companies)
	}
	if err := st.backfillCompanies(ctx); err != nil {
		t.Fatal(err)
	}
	companies, _ = st.ListCompanies(ctx)
	if len(companies) != 1 {
		t.Fatalf("backfill duplicated companies: %+v", companies)
	}
}

func TestMigrationV2BackfillsExistingPostings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if err := migrateV1(db); err != nil {
		t.Fatal(err)
	}
	now := dbTime(time.Now())
	if _, err := db.Exec(
		`INSERT INTO sources(plugin, url, label, enabled, created_at, updated_at)
		 VALUES('test', 'https://example.com', 'Example', 1, ?, ?)`, now, now,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO leads(source_id, external_id, company, stage, priority, rating_status,
			is_job_posting, created_at, updated_at)
		 VALUES(1, '1', 'Acme, Inc.', 'lead', 'backlog', 'done', 1, ?, ?)`, now, now,
	); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var version int
	if err := st.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 6 {
		t.Fatalf("user_version = %d", version)
	}
	companies, err := st.ListCompanies(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(companies) != 1 || companies[0].Name != "Acme, Inc." || companies[0].PostingCount != 1 {
		t.Fatalf("companies = %+v", companies)
	}
}

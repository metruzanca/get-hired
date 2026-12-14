package store

import (
	"context"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestRerateFilterCountsAndQueue(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	nextMonth := monthStart.AddDate(0, 1, 0)
	inMonth := monthStart.Add(12 * time.Hour)
	old := monthStart.Add(-24 * time.Hour)

	hn, err := st.AddSource(ctx, "hn-whoishiring", "https://example.test/hn", "Hacker News")
	if err != nil {
		t.Fatal(err)
	}
	reddit, err := st.AddSource(ctx, "reddit", "https://example.test/reddit", "Reddit")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	hnPosts := []struct {
		name   string
		posted time.Time
	}{
		{"done", inMonth}, {"pending", monthStart}, {"running", inMonth},
		{"old", old}, {"nonjob", inMonth}, {"hidden", inMonth},
		{"failed", inMonth}, {"skipped", inMonth}, {"nextmonth", nextMonth},
	}
	for i, item := range hnPosts {
		res, err := st.UpsertPostings(ctx, hn.ID, []domain.PostingInput{{
			ExternalID: item.name, Title: item.name, PostedAt: item.posted,
		}})
		if err != nil {
			t.Fatal(err)
		}
		ids[item.name] = res.NewIDs[0]
		_ = i
	}
	redditPost, err := st.UpsertPostings(ctx, reddit.ID, []domain.PostingInput{{
		ExternalID: "reddit-done", Title: "reddit", PostedAt: inMonth,
	}})
	if err != nil {
		t.Fatal(err)
	}
	ids["reddit"] = redditPost.NewIDs[0]

	statuses := map[string]string{
		"done": "done", "pending": "pending", "running": "running",
		"old": "done", "nonjob": "done", "hidden": "done",
		"failed": "error", "skipped": "skipped", "nextmonth": "done",
		"reddit": "done",
	}
	for name, status := range statuses {
		isJob := 1
		if name == "nonjob" {
			isJob = 0
		}
		if _, err := st.db.ExecContext(ctx,
			`UPDATE postings SET rating_status = ?, is_job_posting = ? WHERE id = ?`,
			status, isJob, ids[name],
		); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE postings SET hidden = 1 WHERE id = ?`, ids["hidden"]); err != nil {
		t.Fatal(err)
	}

	filter := RerateFilter{
		SourcePlugin: "hn-whoishiring", PostedFrom: monthStart, PostedTo: nextMonth,
		OnlyJobPostings: true,
	}
	counts, err := st.CountRerate(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Total != 5 || counts.WillQueue != 3 || counts.Pending != 1 || counts.Running != 1 {
		t.Fatalf("counts = %+v", counts)
	}
	samples, err := st.SampleRerate(ctx, filter, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 3 {
		t.Fatalf("sample len = %d, want 3", len(samples))
	}

	filter.IncludeHidden = true
	counts, err = st.CountRerate(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Total != 6 || counts.WillQueue != 4 {
		t.Fatalf("include hidden counts = %+v", counts)
	}
	filter.IncludeHidden = false
	filter.OnlyJobPostings = false
	counts, err = st.CountRerate(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Total != 6 || counts.WillQueue != 4 {
		t.Fatalf("include non-jobs counts = %+v", counts)
	}
	filter.OnlyJobPostings = true
	filter.SourcePlugin = "reddit"
	counts, err = st.CountRerate(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Total != 1 || counts.WillQueue != 1 {
		t.Fatalf("reddit counts = %+v", counts)
	}

	filter.SourcePlugin = "hn-whoishiring"
	n, err := st.QueueRerate(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("queued = %d, want 3", n)
	}
	for name, want := range map[string]string{
		"done": domain.RatingPending, "failed": domain.RatingPending,
		"skipped": domain.RatingPending, "pending": domain.RatingPending,
		"running": domain.RatingRunning, "old": domain.RatingDone,
		"nonjob": domain.RatingDone, "hidden": domain.RatingDone,
		"nextmonth": domain.RatingDone, "reddit": domain.RatingDone,
	} {
		posting, err := st.GetPosting(ctx, ids[name])
		if err != nil {
			t.Fatal(err)
		}
		if posting.RatingStatus != want {
			t.Errorf("%s status = %q, want %q", name, posting.RatingStatus, want)
		}
	}
	counts, err = st.CountRerate(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if counts.WillQueue != 0 || counts.Pending != 4 || counts.Running != 1 {
		t.Fatalf("counts after queue = %+v", counts)
	}
}

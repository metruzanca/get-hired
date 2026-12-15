package store

import (
	"context"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestRecruiterInteractionsAndBriefState(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	recruiter, err := st.CreateRecruiter(ctx, domain.RecruiterInput{Name: "Dan Dowd", Agency: "AJ Chambers", Email: "dan@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, time.December, 15, 14, 30, 0, 0, time.UTC)
	first, err := st.CreateRecruiterInteraction(ctx, domain.RecruiterInteractionInput{
		RecruiterID: recruiter.ID, Kind: domain.InteractionEmail, Direction: domain.DirectionInbound,
		OccurredAt: at, Subject: "Founding Product Engineer",
		Content: "Hi Sam, please find the role details.", Notes: "Call follow-up.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == 0 || first.Kind != domain.InteractionEmail {
		t.Fatalf("interaction = %+v", first)
	}
	items, err := st.ListRecruiterInteractions(ctx, recruiter.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("list = %+v, %v", items, err)
	}
	detail, err := st.GetRecruiter(ctx, recruiter.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.InteractionCount != 1 || len(detail.Interactions) != 1 || !detail.LastInteractionAt.Equal(at) {
		t.Fatalf("recruiter detail = %+v", detail)
	}

	if err := st.QueueRecruiterBriefRefresh(ctx, recruiter.ID); err != nil {
		t.Fatal(err)
	}
	brief, ok, err := st.ClaimPendingRecruiterBrief(ctx)
	if err != nil || !ok || brief.Status != domain.BriefRunning {
		t.Fatalf("claim = %+v, %t, %v", brief, ok, err)
	}
	data := domain.RecruiterBriefData{
		Summary: "Recruiter at AJ Chambers.",
		Roles:   []domain.RecruiterBriefFact{{Text: "Founding Product Engineer", InteractionIDs: []int64{first.ID}}},
	}
	if err := st.CompleteRecruiterBrief(ctx, recruiter.ID, data, "test/model"); err != nil {
		t.Fatal(err)
	}
	brief, err = st.GetRecruiterBrief(ctx, recruiter.ID)
	if err != nil {
		t.Fatal(err)
	}
	if brief.Status != domain.BriefDone || brief.Stale || len(brief.Data.Roles) != 1 || brief.Model != "test/model" {
		t.Fatalf("brief = %+v", brief)
	}

	second, err := st.CreateRecruiterInteraction(ctx, domain.RecruiterInteractionInput{
		RecruiterID: recruiter.ID, Kind: domain.InteractionCall, Direction: domain.DirectionOutbound,
		OccurredAt: at.Add(time.Hour), Content: "Call transcript.",
	})
	if err != nil {
		t.Fatal(err)
	}
	brief, _ = st.GetRecruiterBrief(ctx, recruiter.ID)
	if !brief.Stale || len(brief.Data.Roles) != 1 {
		t.Fatalf("brief after create = %+v", brief)
	}
	if _, err := st.UpdateRecruiterInteraction(ctx, second.ID, domain.RecruiterInteractionInput{
		Kind: domain.InteractionCall, Direction: domain.DirectionOutbound,
		OccurredAt: at.Add(2 * time.Hour), Content: "Updated transcript.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRecruiterInteraction(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	brief, _ = st.GetRecruiterBrief(ctx, recruiter.ID)
	if !brief.Stale || brief.Status != domain.BriefDone {
		t.Fatalf("brief after edit/delete = %+v", brief)
	}
	if err := st.FailRecruiterBrief(ctx, recruiter.ID, "upstream failed"); err != nil {
		t.Fatal(err)
	}
	brief, _ = st.GetRecruiterBrief(ctx, recruiter.ID)
	if brief.Status != domain.BriefError || brief.Error != "upstream failed" || len(brief.Data.Roles) != 1 {
		t.Fatalf("failed brief = %+v", brief)
	}

	if err := st.DeleteRecruiter(ctx, recruiter.ID); err != nil {
		t.Fatal(err)
	}
	var interactions, briefs int
	_ = st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recruiter_interactions`).Scan(&interactions)
	_ = st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recruiter_briefs`).Scan(&briefs)
	if interactions != 0 || briefs != 0 {
		t.Fatalf("cascade left interactions=%d briefs=%d", interactions, briefs)
	}
}

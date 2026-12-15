package brief

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/openrouter"
	"github.com/metruzanca/get-hired/internal/store"
)

type fakeGenerator struct {
	data domain.RecruiterBriefData
	err  error
}

func (f fakeGenerator) GenerateRecruiterBrief(context.Context, openrouter.BriefInput) (openrouter.BriefResult, error) {
	return openrouter.BriefResult{Data: f.data}, f.err
}

func TestWorkerRefreshesRecruiterBrief(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	recruiter, err := st.CreateRecruiter(ctx, domain.RecruiterInput{Name: "Dan Dowd"})
	if err != nil {
		t.Fatal(err)
	}
	interaction, err := st.CreateRecruiterInteraction(ctx, domain.RecruiterInteractionInput{
		RecruiterID: recruiter.ID, Kind: domain.InteractionEmail, Direction: domain.DirectionInbound,
		OccurredAt: time.Now(), Content: "Role details attached.",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Settings{OpenRouterKey: "key", OpenRouterModel: "test/model"}
	w := New(st, func(context.Context) (store.Settings, error) { return cfg, nil })
	w.newGenerator = func(store.Settings) Generator {
		return fakeGenerator{data: domain.RecruiterBriefData{
			Summary: "Recruiter shared a role.",
			Roles:   []domain.RecruiterBriefFact{{Text: "Founding Product Engineer", InteractionIDs: []int64{interaction.ID}}},
		}}
	}
	if err := st.QueueRecruiterBriefRefresh(ctx, recruiter.ID); err != nil {
		t.Fatal(err)
	}
	more, err := w.processOne(ctx)
	if err != nil || !more {
		t.Fatalf("processOne = %t, %v", more, err)
	}
	brief, err := st.GetRecruiterBrief(ctx, recruiter.ID)
	if err != nil {
		t.Fatal(err)
	}
	if brief.Status != domain.BriefDone || brief.Stale || len(brief.Data.Roles) != 1 {
		t.Fatalf("brief = %+v", brief)
	}

	w.newGenerator = func(store.Settings) Generator { return fakeGenerator{err: errors.New("upstream down")} }
	if _, err := st.CreateRecruiterInteraction(ctx, domain.RecruiterInteractionInput{
		RecruiterID: recruiter.ID, Kind: domain.InteractionCall, Direction: domain.DirectionOutbound,
		OccurredAt: time.Now().Add(time.Hour), Content: "Call notes.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.QueueRecruiterBriefRefresh(ctx, recruiter.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.processOne(ctx); err == nil {
		t.Fatal("expected refresh failure")
	}
	brief, _ = st.GetRecruiterBrief(ctx, recruiter.ID)
	if brief.Status != domain.BriefError || brief.Error == "" || !brief.Stale || len(brief.Data.Roles) != 1 {
		t.Fatalf("failed brief = %+v", brief)
	}
}

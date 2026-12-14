package app

import (
	"context"
	"strings"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/store"
)

func TestPastePostingCreatesTemporaryPosting(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	if err := st.SaveSettings(ctx, store.Settings{
		OpenRouterKey: "test-key", OpenRouterModel: "test/model",
		ResumeJSON: `{"basics":{"name":"Ada"}}`,
	}); err != nil {
		t.Fatal(err)
	}
	text := "Acme is hiring a Senior Backend Engineer. Remote. $180k."
	result, err := a.PastePosting(ctx, text, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Created || result.PostingID == 0 {
		t.Fatalf("result = %+v", result)
	}
	posting, err := st.GetPosting(ctx, result.PostingID)
	if err != nil {
		t.Fatal(err)
	}
	if !posting.TitlePlaceholder || !strings.HasPrefix(posting.Title, "Pasted posting - ") {
		t.Fatalf("title = %q placeholder=%t", posting.Title, posting.TitlePlaceholder)
	}
	if posting.Body != text || posting.RatingStatus != domain.RatingPending {
		t.Fatalf("posting = %+v", posting)
	}
	if posting.Company != "" || posting.Role != "" || posting.URL != "" {
		t.Fatalf("AI fields should start empty: %+v", posting)
	}

	again, err := a.PastePosting(ctx, "  "+text+"\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.PostingID != result.PostingID {
		t.Fatalf("duplicate paste = %+v", again)
	}
}

func TestPastePostingRequiresAIAndResume(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	if _, err := a.PastePosting(ctx, "A job post.", 0); err == nil || !strings.Contains(err.Error(), "OpenRouter API key") {
		t.Fatalf("missing key error = %v", err)
	}
	if err := st.SaveSettings(ctx, store.Settings{OpenRouterKey: "test-key"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PastePosting(ctx, "A job post.", 0); err == nil || !strings.Contains(err.Error(), "master resume") {
		t.Fatalf("missing resume error = %v", err)
	}
	if _, err := a.PastePosting(ctx, "  ", 0); err == nil {
		t.Fatal("empty paste was accepted")
	}
}

package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

const (
	maxInteractionSubject = 300
	maxInteractionContent = 64 << 10
	maxInteractionNotes   = 32 << 10
)

func normalizeInteractionInput(in domain.RecruiterInteractionInput) (domain.RecruiterInteractionInput, error) {
	in.Kind = strings.TrimSpace(in.Kind)
	in.Direction = strings.TrimSpace(in.Direction)
	in.Subject = strings.TrimSpace(in.Subject)
	in.Content = strings.TrimSpace(in.Content)
	in.Notes = strings.TrimSpace(in.Notes)
	if !domain.ValidInteractionKind(in.Kind) {
		return domain.RecruiterInteractionInput{}, fmt.Errorf("kind must be email, linkedin, call, meeting, or other")
	}
	if !domain.ValidInteractionDirection(in.Direction) {
		return domain.RecruiterInteractionInput{}, fmt.Errorf("direction must be inbound or outbound")
	}
	if in.OccurredAt.IsZero() {
		return domain.RecruiterInteractionInput{}, fmt.Errorf("interaction needs a date and time")
	}
	if len(in.Subject) > maxInteractionSubject {
		return domain.RecruiterInteractionInput{}, fmt.Errorf("subject is too long")
	}
	if in.Content == "" {
		return domain.RecruiterInteractionInput{}, fmt.Errorf("content is empty")
	}
	if len(in.Content) > maxInteractionContent {
		return domain.RecruiterInteractionInput{}, fmt.Errorf("content is larger than 64 KB")
	}
	if len(in.Notes) > maxInteractionNotes {
		return domain.RecruiterInteractionInput{}, fmt.Errorf("notes are larger than 32 KB")
	}
	return in, nil
}

func (a *App) CreateRecruiterInteraction(ctx context.Context, in domain.RecruiterInteractionInput) (domain.RecruiterInteraction, error) {
	if in.RecruiterID <= 0 {
		return domain.RecruiterInteraction{}, fmt.Errorf("recruiter_id must be positive")
	}
	in, err := normalizeInteractionInput(in)
	if err != nil {
		return domain.RecruiterInteraction{}, err
	}
	if _, err := a.Store.GetRecruiter(ctx, in.RecruiterID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.RecruiterInteraction{}, fmt.Errorf("recruiter %d not found", in.RecruiterID)
		}
		return domain.RecruiterInteraction{}, err
	}
	return a.Store.CreateRecruiterInteraction(ctx, in)
}

func (a *App) UpdateRecruiterInteraction(ctx context.Context, id int64, in domain.RecruiterInteractionInput) (domain.RecruiterInteraction, error) {
	if id <= 0 {
		return domain.RecruiterInteraction{}, fmt.Errorf("interaction id must be positive")
	}
	in, err := normalizeInteractionInput(in)
	if err != nil {
		return domain.RecruiterInteraction{}, err
	}
	item, err := a.Store.UpdateRecruiterInteraction(ctx, id, in)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RecruiterInteraction{}, fmt.Errorf("interaction %d not found", id)
	}
	return item, err
}

func (a *App) DeleteRecruiterInteraction(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("interaction id must be positive")
	}
	err := a.Store.DeleteRecruiterInteraction(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("interaction %d not found", id)
	}
	return err
}

// SaveRecruiterInteraction creates or updates an interaction and returns the
// refreshed recruiter detail.
func (a *App) SaveRecruiterInteraction(ctx context.Context, id, recruiterID int64, in domain.RecruiterInteractionInput) (RecruiterDetail, error) {
	if id > 0 {
		current, err := a.Store.GetRecruiterInteraction(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return RecruiterDetail{}, fmt.Errorf("interaction %d not found", id)
		}
		if err != nil {
			return RecruiterDetail{}, err
		}
		recruiterID = current.RecruiterID
		if _, err := a.UpdateRecruiterInteraction(ctx, id, in); err != nil {
			return RecruiterDetail{}, err
		}
	} else {
		in.RecruiterID = recruiterID
		if _, err := a.CreateRecruiterInteraction(ctx, in); err != nil {
			return RecruiterDetail{}, err
		}
	}
	return a.GetRecruiter(ctx, recruiterID)
}

// DeleteRecruiterInteractionAndReload removes an interaction and returns the
// recruiter detail.
func (a *App) DeleteRecruiterInteractionAndReload(ctx context.Context, id int64) (RecruiterDetail, error) {
	current, err := a.Store.GetRecruiterInteraction(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return RecruiterDetail{}, fmt.Errorf("interaction %d not found", id)
	}
	if err != nil {
		return RecruiterDetail{}, err
	}
	if err := a.DeleteRecruiterInteraction(ctx, id); err != nil {
		return RecruiterDetail{}, err
	}
	return a.GetRecruiter(ctx, current.RecruiterID)
}

// RefreshRecruiterBrief waits for the background refresh to finish and returns
// the updated recruiter detail.
func (a *App) RefreshRecruiterBriefAndWait(ctx context.Context, recruiterID int64) (RecruiterDetail, error) {
	if _, err := a.RefreshRecruiterBrief(ctx, recruiterID); err != nil {
		return RecruiterDetail{}, err
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		brief, err := a.Store.GetRecruiterBrief(ctx, recruiterID)
		if err != nil {
			return RecruiterDetail{}, err
		}
		if brief.Status == domain.BriefDone || brief.Status == domain.BriefError {
			return a.GetRecruiter(ctx, recruiterID)
		}
		select {
		case <-ctx.Done():
			return a.GetRecruiter(ctx, recruiterID)
		case <-ticker.C:
		}
	}
}

// RefreshRecruiterBrief queues a manual brief rebuild and wakes the worker.
func (a *App) RefreshRecruiterBrief(ctx context.Context, recruiterID int64) (domain.RecruiterBrief, error) {
	if recruiterID <= 0 {
		return domain.RecruiterBrief{}, fmt.Errorf("recruiter_id must be positive")
	}
	detail, err := a.Store.GetRecruiter(ctx, recruiterID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RecruiterBrief{}, fmt.Errorf("recruiter %d not found", recruiterID)
	}
	if err != nil {
		return domain.RecruiterBrief{}, err
	}
	if len(detail.Interactions) == 0 {
		return domain.RecruiterBrief{}, fmt.Errorf("add an interaction before refreshing the recruiter brief")
	}
	if err := a.Store.QueueRecruiterBriefRefresh(ctx, recruiterID); err != nil {
		return domain.RecruiterBrief{}, err
	}
	if a.Brief != nil {
		a.Brief.Wake()
	}
	return a.Store.GetRecruiterBrief(ctx, recruiterID)
}

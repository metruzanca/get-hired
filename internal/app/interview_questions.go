package app

import (
	"context"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

// GenerateInterviewQuestions queues a manual question generation run and wakes
// the worker.
func (a *App) GenerateInterviewQuestions(ctx context.Context, applicationID int64) (int64, error) {
	runID, err := a.Store.QueueManualInterviewQuestionRun(ctx, applicationID)
	if err != nil {
		return 0, err
	}
	if a.Questions != nil {
		a.Questions.Wake()
	}
	return runID, nil
}

// GenerateInterviewQuestionsAndWait waits for the queued run and returns the
// refreshed application page.
func (a *App) GenerateInterviewQuestionsAndWait(ctx context.Context, applicationID int64) (ApplicationDetail, error) {
	runID, err := a.GenerateInterviewQuestions(ctx, applicationID)
	if err != nil {
		return ApplicationDetail{}, err
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		run, err := a.Store.GetInterviewQuestionRun(ctx, runID)
		if err != nil {
			return ApplicationDetail{}, err
		}
		if run.Status == domain.QuestionRunDone || run.Status == domain.QuestionRunError {
			return a.GetApplication(ctx, applicationID)
		}
		select {
		case <-ctx.Done():
			return a.GetApplication(ctx, applicationID)
		case <-ticker.C:
		}
	}
}

func (a *App) UpdateInterviewQuestionText(ctx context.Context, applicationID, questionID int64, text string) (ApplicationDetail, error) {
	if err := a.Store.UpdateInterviewQuestionText(ctx, applicationID, questionID, text); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

func (a *App) AskInterviewQuestion(ctx context.Context, applicationID, questionID int64, answer string) (ApplicationDetail, error) {
	if err := a.Store.AskInterviewQuestion(ctx, applicationID, questionID, answer); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

func (a *App) DismissInterviewQuestion(ctx context.Context, applicationID, questionID int64) (ApplicationDetail, error) {
	if err := a.Store.DismissInterviewQuestion(ctx, applicationID, questionID); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

func (a *App) RestoreInterviewQuestion(ctx context.Context, applicationID, questionID int64) (ApplicationDetail, error) {
	if err := a.Store.RestoreInterviewQuestion(ctx, applicationID, questionID); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

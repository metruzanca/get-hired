package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

const questionColumns = `
	id, application_id, COALESCE(run_id, 0), text, why, audience, meeting_kinds,
	origin, status, answer, supersede_reason, asked_at, created_at, updated_at`

const runColumns = `
	id, application_id, trigger_kind, status, error, model, context_version,
	prompt_tokens, completion_tokens, cost_usd, created_at, started_at, finished_at`

// getInterviewQuestionState loads the question set and generation status.
func (s *Store) getInterviewQuestionState(ctx context.Context, applicationID int64) (domain.InterviewQuestionState, error) {
	state := domain.InterviewQuestionState{}
	if err := s.db.QueryRowContext(ctx,
		`SELECT question_context_version FROM applications WHERE id = ?`, applicationID,
	).Scan(&state.ContextVersion); err != nil {
		return domain.InterviewQuestionState{}, err
	}
	questions, err := listInterviewQuestions(ctx, s.db, applicationID)
	if err != nil {
		return domain.InterviewQuestionState{}, err
	}
	state.Questions = questions
	run, ok, err := getLatestQuestionRun(ctx, s.db, applicationID)
	if err != nil {
		return domain.InterviewQuestionState{}, err
	}
	if ok {
		state.LatestRun = run
		state.Busy = run.Status == domain.QuestionRunQueued || run.Status == domain.QuestionRunRunning
	}
	var doneCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(context_version), 0), COUNT(*) FROM interview_question_runs
		 WHERE application_id = ? AND status = ?`,
		applicationID, domain.QuestionRunDone,
	).Scan(&state.LastDoneVersion, &doneCount); err != nil {
		return domain.InterviewQuestionState{}, err
	}
	state.HasGenerated = doneCount > 0
	state.Stale = state.HasGenerated && state.LastDoneVersion < state.ContextVersion
	if state.HasGenerated {
		var finished string
		if err := s.db.QueryRowContext(ctx,
			`SELECT finished_at FROM interview_question_runs
			 WHERE application_id = ? AND status = ? ORDER BY id DESC LIMIT 1`,
			applicationID, domain.QuestionRunDone).Scan(&finished); err != nil {
			return domain.InterviewQuestionState{}, err
		}
		state.LastGeneratedAt = parseTime(finished)
	}
	return state, nil
}

type questionQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func listInterviewQuestions(ctx context.Context, q questionQueryer, applicationID int64) ([]domain.InterviewQuestion, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+questionColumns+` FROM interview_questions
		 WHERE application_id = ? ORDER BY id`, applicationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.InterviewQuestion
	for rows.Next() {
		item, err := scanInterviewQuestion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func scanInterviewQuestion(row scanner) (domain.InterviewQuestion, error) {
	var item domain.InterviewQuestion
	var kinds, asked, created, updated string
	if err := row.Scan(
		&item.ID, &item.ApplicationID, &item.RunID, &item.Text, &item.Why,
		&item.Audience, &kinds, &item.Origin, &item.Status, &item.Answer,
		&item.SupersedeReason, &asked, &created, &updated,
	); err != nil {
		return domain.InterviewQuestion{}, err
	}
	_ = json.Unmarshal([]byte(kinds), &item.MeetingKinds)
	item.AskedAt = parseTime(asked)
	item.CreatedAt = parseTime(created)
	item.UpdatedAt = parseTime(updated)
	return item, nil
}

func scanQuestionRun(row scanner) (domain.InterviewQuestionRun, error) {
	var run domain.InterviewQuestionRun
	var created, started, finished string
	if err := row.Scan(
		&run.ID, &run.ApplicationID, &run.Trigger, &run.Status, &run.Error,
		&run.Model, &run.ContextVersion, &run.PromptTokens, &run.CompletionTokens,
		&run.CostUSD, &created, &started, &finished,
	); err != nil {
		return domain.InterviewQuestionRun{}, err
	}
	run.CreatedAt = parseTime(created)
	run.StartedAt = parseTime(started)
	run.FinishedAt = parseTime(finished)
	return run, nil
}

func getLatestQuestionRun(ctx context.Context, q questionQueryer, applicationID int64) (domain.InterviewQuestionRun, bool, error) {
	run, err := scanQuestionRun(q.QueryRowContext(ctx,
		`SELECT `+runColumns+` FROM interview_question_runs
		 WHERE application_id = ? ORDER BY id DESC LIMIT 1`, applicationID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.InterviewQuestionRun{}, false, nil
	}
	if err != nil {
		return domain.InterviewQuestionRun{}, false, err
	}
	return run, true, nil
}

// GetInterviewQuestionRun returns one generation run.
func (s *Store) GetInterviewQuestionRun(ctx context.Context, id int64) (domain.InterviewQuestionRun, error) {
	return scanQuestionRun(s.db.QueryRowContext(ctx,
		`SELECT `+runColumns+` FROM interview_question_runs WHERE id = ?`, id))
}

// GetInterviewQuestionState loads the question set and generation status.
func (s *Store) GetInterviewQuestionState(ctx context.Context, applicationID int64) (domain.InterviewQuestionState, error) {
	return s.getInterviewQuestionState(ctx, applicationID)
}

// GetInterviewQuestionDossier loads all application-scoped context for a run.
func (s *Store) GetInterviewQuestionDossier(ctx context.Context, applicationID int64) (domain.InterviewQuestionDossier, error) {
	detail, err := s.GetApplicationDetail(ctx, applicationID)
	if err != nil {
		return domain.InterviewQuestionDossier{}, err
	}
	dossier := domain.InterviewQuestionDossier{
		Application: detail,
		Questions:   detail.Questions.Questions,
	}
	if detail.Posting.CompanyID > 0 {
		var notes string
		err := s.db.QueryRowContext(ctx,
			`SELECT notes FROM companies WHERE id = ?`, detail.Posting.CompanyID).Scan(&notes)
		if err == nil {
			dossier.CompanyNotes = notes
		} else if !errors.Is(err, sql.ErrNoRows) {
			return domain.InterviewQuestionDossier{}, err
		}
	}
	if detail.Posting.RecruiterID > 0 {
		err := s.db.QueryRowContext(ctx,
			`SELECT name, agency, notes FROM recruiters WHERE id = ?`,
			detail.Posting.RecruiterID).Scan(
			&dossier.RecruiterName, &dossier.RecruiterAgency, &dossier.RecruiterNotes)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return domain.InterviewQuestionDossier{}, err
		}
	}
	if dossier.RecruiterName == "" {
		dossier.RecruiterName = detail.Posting.RecruiterName
		dossier.RecruiterAgency = detail.Posting.RecruiterAgency
	}
	return dossier, nil
}

// markQuestionContextTx bumps the application's context version. An automatic
// change also ensures one queued run exists. A plain stale change does not.
func markQuestionContextTx(ctx context.Context, tx *sql.Tx, applicationID int64, auto bool, now string) error {
	var stage string
	err := tx.QueryRowContext(ctx,
		`SELECT stage FROM applications WHERE id = ?`, applicationID).Scan(&stage)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE applications
		 SET question_context_version = question_context_version + 1
		 WHERE id = ?`, applicationID); err != nil {
		return err
	}
	if !auto || stage == domain.StageClosed {
		return nil
	}
	return queueQuestionRunTx(ctx, tx, applicationID, domain.QuestionTriggerAuto, now)
}

func queueQuestionRunTx(ctx context.Context, tx *sql.Tx, applicationID int64, trigger, now string) error {
	var id int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM interview_question_runs
		 WHERE application_id = ? AND status = ? ORDER BY id LIMIT 1`,
		applicationID, domain.QuestionRunQueued,
	).Scan(&id)
	if err == nil {
		if trigger == domain.QuestionTriggerManual {
			_, err = tx.ExecContext(ctx,
				`UPDATE interview_question_runs SET trigger_kind = ? WHERE id = ?`,
				trigger, id)
		}
		return err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO interview_question_runs(application_id, trigger_kind, status, created_at)
		 VALUES(?, ?, ?, ?)`,
		applicationID, trigger, domain.QuestionRunQueued, now)
	return err
}

// markPostingQuestionContextTx marks every application for a posting.
func markPostingQuestionContextTx(ctx context.Context, tx *sql.Tx, postingID int64, auto bool, now string) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM applications WHERE posting_id = ?`, postingID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, id := range ids {
		if err := markQuestionContextTx(ctx, tx, id, auto, now); err != nil {
			return err
		}
	}
	return nil
}

// QueueManualInterviewQuestionRun requests a manual generation run and returns
// the queued run ID.
func (s *Store) QueueManualInterviewQuestionRun(ctx context.Context, applicationID int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx,
		`SELECT 1 FROM applications WHERE id = ?`, applicationID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("application %d not found", applicationID)
		}
		return 0, err
	}
	now := dbTime(time.Now())
	if err := queueQuestionRunTx(ctx, tx, applicationID, domain.QuestionTriggerManual, now); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM interview_question_runs
		 WHERE application_id = ? AND status = ? ORDER BY id LIMIT 1`,
		applicationID, domain.QuestionRunQueued,
	).Scan(&id); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// ResetInterviewQuestionRuns requeues runs interrupted by a restart.
func (s *Store) ResetInterviewQuestionRuns(ctx context.Context) (int64, error) {
	now := dbTime(time.Now())
	res, err := s.db.ExecContext(ctx,
		`UPDATE interview_question_runs
		 SET status = ?, error = ?, started_at = ?
		 WHERE status = ?`,
		domain.QuestionRunQueued, "Generation was interrupted and will retry", now,
		domain.QuestionRunRunning)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ClaimQueuedInterviewQuestionRun atomically starts the oldest queued run and
// captures the application's current context version.
func (s *Store) ClaimQueuedInterviewQuestionRun(ctx context.Context) (domain.InterviewQuestionRun, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.InterviewQuestionRun{}, false, err
	}
	defer tx.Rollback()
	var id, applicationID int64
	err = tx.QueryRowContext(ctx,
		`SELECT id, application_id FROM interview_question_runs
		 WHERE status = ? ORDER BY id LIMIT 1`,
		domain.QuestionRunQueued,
	).Scan(&id, &applicationID)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return domain.InterviewQuestionRun{}, false, err
		}
		return domain.InterviewQuestionRun{}, false, nil
	}
	if err != nil {
		return domain.InterviewQuestionRun{}, false, err
	}
	var version int
	if err := tx.QueryRowContext(ctx,
		`SELECT question_context_version FROM applications WHERE id = ?`,
		applicationID).Scan(&version); err != nil {
		return domain.InterviewQuestionRun{}, false, err
	}
	now := dbTime(time.Now())
	if _, err := tx.ExecContext(ctx,
		`UPDATE interview_question_runs SET status = ?, error = '', context_version = ?,
		 started_at = ?, finished_at = ''
		 WHERE id = ?`,
		domain.QuestionRunRunning, version, now, id); err != nil {
		return domain.InterviewQuestionRun{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return domain.InterviewQuestionRun{}, false, err
	}
	run, err := s.GetInterviewQuestionRun(ctx, id)
	return run, err == nil, err
}

func normalizeQuestionText(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

func trimRunes(text string, limit int) string {
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return strings.TrimSpace(string(runes[:limit]))
}

// CompleteInterviewQuestionRun stores generated questions and superseding in
// one transaction. Asked questions are protected from superseding.
func (s *Store) CompleteInterviewQuestionRun(ctx context.Context, run domain.InterviewQuestionRun, result domain.InterviewQuestionResult, usage domain.Usage, model string) error {
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var status string
	if err := tx.QueryRowContext(ctx,
		`SELECT status FROM interview_question_runs WHERE id = ? AND application_id = ?`,
		run.ID, run.ApplicationID).Scan(&status); err != nil {
		return err
	}
	if status != domain.QuestionRunRunning {
		return fmt.Errorf("question run %d is not running", run.ID)
	}

	existing, err := listInterviewQuestions(ctx, tx, run.ApplicationID)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(existing))
	byID := make(map[int64]domain.InterviewQuestion, len(existing))
	for _, item := range existing {
		seen[normalizeQuestionText(item.Text)] = true
		byID[item.ID] = item
	}

	added := 0
	for _, candidate := range result.NewQuestions {
		if added >= 5 {
			break
		}
		text := trimRunes(candidate.Text, 600)
		why := trimRunes(candidate.Why, 400)
		origin := trimRunes(candidate.Origin, 300)
		audience := strings.TrimSpace(candidate.Audience)
		if text == "" || why == "" || origin == "" || !domain.ValidQuestionAudience(audience) {
			continue
		}
		key := normalizeQuestionText(text)
		if seen[key] {
			continue
		}
		var kinds []string
		kindSeen := map[string]bool{}
		for _, kind := range candidate.MeetingKinds {
			kind = strings.TrimSpace(kind)
			if domain.ValidMeetingKind(kind) && !kindSeen[kind] {
				kindSeen[kind] = true
				kinds = append(kinds, kind)
			}
		}
		if len(kinds) == 0 {
			for _, kind := range domain.MeetingKinds {
				kinds = append(kinds, kind.ID)
			}
		}
		kindsJSON, err := json.Marshal(kinds)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO interview_questions(
				application_id, run_id, text, why, audience, meeting_kinds, origin,
				status, created_at, updated_at
			 ) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ApplicationID, run.ID, text, why, audience, string(kindsJSON), origin,
			domain.QuestionPlanned, now, now,
		); err != nil {
			return err
		}
		seen[key] = true
		added++
	}

	superseded := map[int64]bool{}
	for _, item := range result.Superseded {
		if superseded[item.ID] {
			continue
		}
		reason := trimRunes(item.Reason, 400)
		current, ok := byID[item.ID]
		if !ok || reason == "" || current.Status != domain.QuestionPlanned {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE interview_questions
			 SET status = ?, supersede_reason = ?, updated_at = ?
			 WHERE id = ? AND application_id = ? AND status = ?`,
			domain.QuestionSuperseded, reason, now, item.ID, run.ApplicationID,
			domain.QuestionPlanned,
		); err != nil {
			return err
		}
		superseded[item.ID] = true
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE interview_question_runs SET
			status = ?, error = '', model = ?, prompt_tokens = ?, completion_tokens = ?,
			cost_usd = ?, finished_at = ?
		 WHERE id = ?`,
		domain.QuestionRunDone, model, usage.PromptTokens, usage.CompletionTokens,
		usage.CostUSD, now, run.ID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// FailInterviewQuestionRun records a failed run without touching questions.
func (s *Store) FailInterviewQuestionRun(ctx context.Context, runID int64, message string) error {
	message = trimRunes(message, 1000)
	now := dbTime(time.Now())
	_, err := s.db.ExecContext(ctx,
		`UPDATE interview_question_runs SET status = ?, error = ?, finished_at = ?
		 WHERE id = ?`,
		domain.QuestionRunError, message, now, runID)
	return err
}

// UpdateInterviewQuestionText edits a question's wording.
func (s *Store) UpdateInterviewQuestionText(ctx context.Context, applicationID, questionID int64, text string) error {
	text = trimRunes(text, 1000)
	if text == "" {
		return fmt.Errorf("question is empty")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE interview_questions SET text = ?, updated_at = ?
		 WHERE id = ? AND application_id = ?`,
		text, dbTime(time.Now()), questionID, applicationID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// AskInterviewQuestion marks a planned question asked and stores the answer.
// A changed answer marks the question context stale for a later generation.
func (s *Store) AskInterviewQuestion(ctx context.Context, applicationID, questionID int64, answer string) error {
	answer = strings.TrimSpace(answer)
	if len(answer) > 32<<10 {
		return fmt.Errorf("answer is larger than 32 KB")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status, oldAnswer, askedAt string
	err = tx.QueryRowContext(ctx,
		`SELECT status, answer, asked_at FROM interview_questions
		 WHERE id = ? AND application_id = ?`, questionID, applicationID,
	).Scan(&status, &oldAnswer, &askedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return sql.ErrNoRows
	}
	if err != nil {
		return err
	}
	if status != domain.QuestionPlanned && status != domain.QuestionAsked {
		return fmt.Errorf("only planned or asked questions can be marked asked")
	}
	now := dbTime(time.Now())
	if askedAt == "" {
		askedAt = now
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE interview_questions SET status = ?, answer = ?, asked_at = ?, updated_at = ?
		 WHERE id = ? AND application_id = ?`,
		domain.QuestionAsked, answer, askedAt, now, questionID, applicationID,
	); err != nil {
		return err
	}
	if answer != oldAnswer {
		if err := markQuestionContextTx(ctx, tx, applicationID, false, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DismissInterviewQuestion hides a planned question without deleting it.
func (s *Store) DismissInterviewQuestion(ctx context.Context, applicationID, questionID int64) error {
	return setQuestionStatus(ctx, s, applicationID, questionID, domain.QuestionPlanned, domain.QuestionDismissed)
}

// RestoreInterviewQuestion returns a dismissed or superseded question to Planned.
func (s *Store) RestoreInterviewQuestion(ctx context.Context, applicationID, questionID int64) error {
	now := dbTime(time.Now())
	res, err := s.db.ExecContext(ctx,
		`UPDATE interview_questions
		 SET status = ?, supersede_reason = '', updated_at = ?
		 WHERE id = ? AND application_id = ? AND status IN (?, ?)`,
		domain.QuestionPlanned, now, questionID, applicationID,
		domain.QuestionDismissed, domain.QuestionSuperseded)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("only dismissed or superseded questions can be restored")
	}
	return nil
}

func setQuestionStatus(ctx context.Context, s *Store, applicationID, questionID int64, from, to string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE interview_questions SET status = ?, updated_at = ?
		 WHERE id = ? AND application_id = ? AND status = ?`,
		to, dbTime(time.Now()), questionID, applicationID, from)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("only planned questions can be dismissed")
	}
	return nil
}

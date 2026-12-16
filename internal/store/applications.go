package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

const applicationColumns = `
	a.id, a.posting_id, a.stage, a.outcome, a.applied_at, a.created_at, a.updated_at,
	COALESCE((
	  SELECT m.starts_at FROM application_meetings m
	  WHERE m.application_id = a.id AND m.status = 'scheduled'
	    AND m.starts_at >= strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
	  ORDER BY m.starts_at LIMIT 1
	), '')`

// ListApplications returns every application with its posting, in board order.
func (s *Store) ListApplications(ctx context.Context) ([]domain.Application, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+applicationColumns+`, `+postingColumns+`
		 FROM applications a
		 JOIN postings p ON p.id = a.posting_id
		 JOIN sources s ON s.id = p.source_id
		 LEFT JOIN recruiters r ON r.id = p.recruiter_id
		 ORDER BY CASE a.stage
		            WHEN 'to_apply' THEN 0
		            WHEN 'applied' THEN 1
		            WHEN 'interviewing' THEN 2
		            WHEN 'offer' THEN 3
		            ELSE 4 END,
		          CASE WHEN p.score IS NULL THEN 1 ELSE 0 END,
		          p.score DESC, p.posted_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Application
	for rows.Next() {
		app, err := scanApplication(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, app)
	}
	return out, rows.Err()
}

// GetApplication returns one application with its posting.
func (s *Store) GetApplication(ctx context.Context, id int64) (domain.Application, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+applicationColumns+`, `+postingColumns+`
		 FROM applications a
		 JOIN postings p ON p.id = a.posting_id
		 JOIN sources s ON s.id = p.source_id
		 LEFT JOIN recruiters r ON r.id = p.recruiter_id
		 WHERE a.id = ?`, id)
	return scanApplication(row)
}

// OpenApplicationForPosting returns the open application for a posting.
func (s *Store) OpenApplicationForPosting(ctx context.Context, postingID int64) (domain.Application, bool, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+applicationColumns+`, `+postingColumns+`
		 FROM applications a
		 JOIN postings p ON p.id = a.posting_id
		 JOIN sources s ON s.id = p.source_id
		 LEFT JOIN recruiters r ON r.id = p.recruiter_id
		 WHERE a.posting_id = ? AND a.stage <> ?
		 ORDER BY a.id DESC LIMIT 1`, postingID, domain.StageClosed)
	app, err := scanApplication(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Application{}, false, nil
	}
	if err != nil {
		return domain.Application{}, false, err
	}
	return app, true, nil
}

// EnsureApplication returns the open application for a posting, creating a To
// apply application when there is none.
func (s *Store) EnsureApplication(ctx context.Context, postingID int64) (domain.Application, bool, error) {
	existing, ok, err := s.OpenApplicationForPosting(ctx, postingID)
	if err != nil || ok {
		return existing, false, err
	}

	var hidden int
	if err := s.db.QueryRowContext(ctx,
		`SELECT hidden FROM postings WHERE id = ?`, postingID).Scan(&hidden); err != nil {
		return domain.Application{}, false, err
	}

	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Application{}, false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO applications(posting_id, stage, created_at, updated_at)
		 SELECT id, ?, ?, ? FROM postings
		 WHERE id = ? AND NOT EXISTS (
		   SELECT 1 FROM applications a WHERE a.posting_id = postings.id AND a.stage <> ?
		 )`,
		domain.StageToApply, now, now, postingID, domain.StageClosed,
	)
	if err != nil {
		return domain.Application{}, false, err
	}
	created, _ := res.RowsAffected()
	if created == 0 {
		// Another writer created it between the check and the insert.
		if err := tx.Commit(); err != nil {
			return domain.Application{}, false, err
		}
		app, _, err := s.OpenApplicationForPosting(ctx, postingID)
		return app, false, err
	}
	appID, err := res.LastInsertId()
	if err != nil {
		return domain.Application{}, false, err
	}
	if err := insertEventTx(ctx, tx, appID, domain.EventCreated, "", "", "", now); err != nil {
		return domain.Application{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Application{}, false, err
	}
	app, err := s.GetApplication(ctx, appID)
	return app, true, err
}

// MoveApplication changes an application's stage and records the transition.
func (s *Store) MoveApplication(ctx context.Context, id int64, stage string) error {
	if !domain.ValidStage(stage) {
		return fmt.Errorf("unknown stage %q", stage)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var from, appliedAt, outcome string
	if err := tx.QueryRowContext(ctx,
		`SELECT stage, applied_at, outcome FROM applications WHERE id = ?`, id,
	).Scan(&from, &appliedAt, &outcome); err != nil {
		return err
	}
	if from == stage {
		return nil
	}
	now := dbTime(time.Now())
	if appliedAt == "" && domain.IsOpenStage(stage) {
		appliedAt = now
	}
	if stage == domain.StageClosed {
		// Keep an outcome the user already recorded.
	} else {
		outcome = ""
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE applications SET stage = ?, outcome = ?, applied_at = ?, updated_at = ? WHERE id = ?`,
		stage, outcome, appliedAt, now, id,
	); err != nil {
		return err
	}
	if err := insertEventTx(ctx, tx, id, domain.EventStageChanged, from, stage, "", now); err != nil {
		return err
	}
	return tx.Commit()
}

// SetApplicationOutcome records why a closed application ended.
func (s *Store) SetApplicationOutcome(ctx context.Context, id int64, outcome string) error {
	outcome = strings.TrimSpace(outcome)
	if !domain.ValidOutcome(outcome) {
		return fmt.Errorf("unknown outcome %q", outcome)
	}
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`UPDATE applications SET outcome = ?, updated_at = ? WHERE id = ?`,
		outcome, now, id,
	); err != nil {
		return err
	}
	if err := insertEventTx(ctx, tx, id, domain.EventOutcome, "", "", outcome, now); err != nil {
		return err
	}
	return tx.Commit()
}

// GetApplicationDetail returns an application with its events, meetings, and
// submissions.
func (s *Store) GetApplicationDetail(ctx context.Context, id int64) (domain.ApplicationDetail, error) {
	app, err := s.GetApplication(ctx, id)
	if err != nil {
		return domain.ApplicationDetail{}, err
	}
	detail := domain.ApplicationDetail{Application: app}
	if detail.Events, err = s.ListApplicationEvents(ctx, id); err != nil {
		return domain.ApplicationDetail{}, err
	}
	if detail.Meetings, err = s.ListMeetings(ctx, id); err != nil {
		return domain.ApplicationDetail{}, err
	}
	if detail.Submissions, err = s.ListSubmissions(ctx, id); err != nil {
		return domain.ApplicationDetail{}, err
	}
	if detail.Questions, err = s.getInterviewQuestionState(ctx, id); err != nil {
		return domain.ApplicationDetail{}, err
	}
	return detail, nil
}

// ---- events and notes ----

func (s *Store) ListApplicationEvents(ctx context.Context, applicationID int64) ([]domain.ApplicationEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, application_id, kind, from_stage, to_stage, body, occurred_at, edited_at
		 FROM application_events WHERE application_id = ? ORDER BY occurred_at, id`, applicationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ApplicationEvent
	for rows.Next() {
		var e domain.ApplicationEvent
		var occurred, edited string
		if err := rows.Scan(&e.ID, &e.ApplicationID, &e.Kind, &e.FromStage, &e.ToStage,
			&e.Body, &occurred, &edited); err != nil {
			return nil, err
		}
		e.OccurredAt = parseTime(occurred)
		e.EditedAt = parseTime(edited)
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddNote appends a timestamped note to an application and queues an automatic
// question refresh.
func (s *Store) AddNote(ctx context.Context, applicationID int64, body string) (domain.ApplicationEvent, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return domain.ApplicationEvent{}, fmt.Errorf("note is empty")
	}
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ApplicationEvent{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO application_events(application_id, kind, body, occurred_at)
		 VALUES(?, ?, ?, ?)`, applicationID, domain.EventNote, body, now)
	if err != nil {
		return domain.ApplicationEvent{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.ApplicationEvent{}, err
	}
	if err := markQuestionContextTx(ctx, tx, applicationID, true, now); err != nil {
		return domain.ApplicationEvent{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ApplicationEvent{}, err
	}
	return domain.ApplicationEvent{
		ID: id, ApplicationID: applicationID, Kind: domain.EventNote,
		Body: body, OccurredAt: parseTime(now),
	}, nil
}

func noteApplicationIDTx(ctx context.Context, tx *sql.Tx, id int64) (int64, error) {
	var applicationID int64
	err := tx.QueryRowContext(ctx,
		`SELECT application_id FROM application_events WHERE id = ? AND kind = ?`,
		id, domain.EventNote).Scan(&applicationID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, sql.ErrNoRows
	}
	return applicationID, err
}

// UpdateNote rewrites the body of a note and marks the question context stale.
func (s *Store) UpdateNote(ctx context.Context, id int64, body string) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return fmt.Errorf("note is empty")
	}
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	applicationID, err := noteApplicationIDTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE application_events SET body = ?, edited_at = ?
		 WHERE id = ? AND kind = ?`, body, now, id, domain.EventNote); err != nil {
		return err
	}
	if err := markQuestionContextTx(ctx, tx, applicationID, false, now); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteNote removes a note from the timeline and marks the question context stale.
func (s *Store) DeleteNote(ctx context.Context, id int64) error {
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	applicationID, err := noteApplicationIDTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM application_events WHERE id = ? AND kind = ?`, id, domain.EventNote); err != nil {
		return err
	}
	if err := markQuestionContextTx(ctx, tx, applicationID, false, now); err != nil {
		return err
	}
	return tx.Commit()
}

func insertEventTx(ctx context.Context, tx *sql.Tx, applicationID int64, kind, from, to, body, at string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO application_events(application_id, kind, from_stage, to_stage, body, occurred_at)
		 VALUES(?, ?, ?, ?, ?, ?)`, applicationID, kind, from, to, body, at)
	return err
}

func scanApplication(row scanner) (domain.Application, error) {
	var app domain.Application
	var applied, created, updated, nextMeeting string
	ps := newPostingScan(&app.Posting)
	dest := []any{&app.ID, &app.PostingID, &app.Stage, &app.Outcome, &applied, &created, &updated, &nextMeeting}
	dest = append(dest, ps.dest()...)
	if err := row.Scan(dest...); err != nil {
		return domain.Application{}, err
	}
	ps.finish()
	app.AppliedAt = parseTime(applied)
	app.CreatedAt = parseTime(created)
	app.UpdatedAt = parseTime(updated)
	app.NextMeeting = parseTime(nextMeeting)
	return app, nil
}

// ---- meetings ----

func (s *Store) ListMeetings(ctx context.Context, applicationID int64) ([]domain.Meeting, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, application_id, kind, starts_at, duration_minutes, attendees,
		        location, link, notes, status, created_at, updated_at
		 FROM application_meetings WHERE application_id = ?
		 ORDER BY starts_at, id`, applicationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Meeting
	for rows.Next() {
		m, err := scanMeeting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func scanMeeting(row scanner) (domain.Meeting, error) {
	var m domain.Meeting
	var starts, created, updated string
	if err := row.Scan(&m.ID, &m.ApplicationID, &m.Kind, &starts, &m.DurationMinutes,
		&m.Attendees, &m.Location, &m.Link, &m.Notes, &m.Status, &created, &updated); err != nil {
		return domain.Meeting{}, err
	}
	m.StartsAt = parseTime(starts)
	m.CreatedAt = parseTime(created)
	m.UpdatedAt = parseTime(updated)
	return m, nil
}

// AddMeeting schedules a meeting and advances an Applied application to
// Interviewing.
func (s *Store) AddMeeting(ctx context.Context, applicationID int64, in domain.MeetingInput) (domain.Meeting, error) {
	kind, status, err := normalizeMeeting(in)
	if err != nil {
		return domain.Meeting{}, err
	}
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Meeting{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO application_meetings(application_id, kind, starts_at, duration_minutes,
		   attendees, location, link, notes, status, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		applicationID, kind, dbTime(in.StartsAt), in.DurationMinutes,
		in.Attendees, in.Location, in.Link, in.Notes, status, now, now)
	if err != nil {
		return domain.Meeting{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.Meeting{}, err
	}
	if err := advanceForMeetingTx(ctx, tx, applicationID, now); err != nil {
		return domain.Meeting{}, err
	}
	if err := markQuestionContextTx(ctx, tx, applicationID, true, now); err != nil {
		return domain.Meeting{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Meeting{}, err
	}
	return s.getMeeting(ctx, id)
}

// UpdateMeeting rewrites a meeting. Content changes queue an automatic refresh;
// cancelling or changing status alone only marks the question context stale.
func (s *Store) UpdateMeeting(ctx context.Context, id int64, in domain.MeetingInput) error {
	kind, status, err := normalizeMeeting(in)
	if err != nil {
		return err
	}
	now := dbTime(time.Now())
	starts := dbTime(in.StartsAt)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var applicationID int64
	var oldKind, oldStarts, oldAttendees, oldLocation, oldLink, oldNotes, oldStatus string
	var oldDuration int
	err = tx.QueryRowContext(ctx,
		`SELECT application_id, kind, starts_at, duration_minutes, attendees,
		        location, link, notes, status
		 FROM application_meetings WHERE id = ?`, id,
	).Scan(&applicationID, &oldKind, &oldStarts, &oldDuration, &oldAttendees,
		&oldLocation, &oldLink, &oldNotes, &oldStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return sql.ErrNoRows
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE application_meetings SET kind = ?, starts_at = ?, duration_minutes = ?,
		   attendees = ?, location = ?, link = ?, notes = ?, status = ?, updated_at = ?
		 WHERE id = ?`,
		kind, starts, in.DurationMinutes, in.Attendees, in.Location,
		in.Link, in.Notes, status, now, id); err != nil {
		return err
	}
	contentChanged := kind != oldKind || starts != oldStarts ||
		in.DurationMinutes != oldDuration || in.Attendees != oldAttendees ||
		in.Location != oldLocation || in.Link != oldLink || in.Notes != oldNotes
	if contentChanged || status != oldStatus {
		auto := status != domain.MeetingCancelled &&
			(contentChanged || (status == domain.MeetingDone && strings.TrimSpace(in.Notes) != ""))
		if err := markQuestionContextTx(ctx, tx, applicationID, auto, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteMeeting removes a meeting and marks the question context stale.
func (s *Store) DeleteMeeting(ctx context.Context, id int64) error {
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var applicationID int64
	err = tx.QueryRowContext(ctx,
		`SELECT application_id FROM application_meetings WHERE id = ?`, id).Scan(&applicationID)
	if errors.Is(err, sql.ErrNoRows) {
		return sql.ErrNoRows
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM application_meetings WHERE id = ?`, id); err != nil {
		return err
	}
	if err := markQuestionContextTx(ctx, tx, applicationID, false, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) getMeeting(ctx context.Context, id int64) (domain.Meeting, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, application_id, kind, starts_at, duration_minutes, attendees,
		        location, link, notes, status, created_at, updated_at
		 FROM application_meetings WHERE id = ?`, id)
	return scanMeeting(row)
}

func advanceForMeetingTx(ctx context.Context, tx *sql.Tx, applicationID int64, now string) error {
	var stage string
	if err := tx.QueryRowContext(ctx,
		`SELECT stage FROM applications WHERE id = ?`, applicationID).Scan(&stage); err != nil {
		return err
	}
	if stage != domain.StageApplied {
		return nil
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE applications SET stage = ?, updated_at = ? WHERE id = ?`,
		domain.StageInterviewing, now, applicationID); err != nil {
		return err
	}
	return insertEventTx(ctx, tx, applicationID, domain.EventStageChanged,
		domain.StageApplied, domain.StageInterviewing, "", now)
}

func normalizeMeeting(in domain.MeetingInput) (string, string, error) {
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = domain.MeetingCall
	}
	if !domain.ValidMeetingKind(kind) {
		return "", "", fmt.Errorf("unknown meeting kind %q", kind)
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = domain.MeetingScheduled
	}
	if !domain.ValidMeetingStatus(status) {
		return "", "", fmt.Errorf("unknown meeting status %q", status)
	}
	if in.StartsAt.IsZero() {
		return "", "", fmt.Errorf("meeting needs a start time")
	}
	if in.DurationMinutes < 0 || in.DurationMinutes > 24*60 {
		return "", "", fmt.Errorf("meeting duration is out of range")
	}
	return kind, status, nil
}

// ---- stats ----

func (s *Store) Stats(ctx context.Context) (domain.Stats, error) {
	var st domain.Stats
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(hidden), 0),
		        COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0),
		        COALESCE(SUM(cost_usd), 0)
		 FROM postings`).Scan(&st.Postings, &st.HiddenPostings,
		&st.PromptTokens, &st.CompletionTokens, &st.CostUSD); err != nil {
		return domain.Stats{}, err
	}

	ratingRows, err := s.db.QueryContext(ctx,
		`SELECT rating_status, COUNT(*) FROM postings GROUP BY rating_status`)
	if err != nil {
		return domain.Stats{}, err
	}
	defer ratingRows.Close()
	for ratingRows.Next() {
		var status string
		var count int
		if err := ratingRows.Scan(&status, &count); err != nil {
			return domain.Stats{}, err
		}
		switch status {
		case domain.RatingPending:
			st.PendingRatings += count
		case domain.RatingRunning:
			st.RunningRatings += count
		case domain.RatingError:
			st.FailedRatings += count
		case domain.RatingDone:
			st.DoneRatings += count
		}
	}
	if err := ratingRows.Err(); err != nil {
		return domain.Stats{}, err
	}

	stageRows, err := s.db.QueryContext(ctx,
		`SELECT stage, COUNT(*) FROM applications GROUP BY stage`)
	if err != nil {
		return domain.Stats{}, err
	}
	defer stageRows.Close()
	for stageRows.Next() {
		var stage string
		var count int
		if err := stageRows.Scan(&stage, &count); err != nil {
			return domain.Stats{}, err
		}
		switch stage {
		case domain.StageToApply:
			st.ToApply += count
		case domain.StageApplied:
			st.Applied += count
		case domain.StageInterviewing:
			st.Interviewing += count
		case domain.StageOffer:
			st.Offer += count
		case domain.StageClosed:
			st.Closed += count
		}
	}
	if err := stageRows.Err(); err != nil {
		return domain.Stats{}, err
	}
	st.OpenApplications = st.Applied + st.Interviewing + st.Offer

	weekAgo := dbTime(time.Now().AddDate(0, 0, -7))
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM submissions WHERE submitted_at >= ?`, weekAgo).
		Scan(&st.SubmissionsThisWeek); err != nil {
		return domain.Stats{}, err
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM recruiter_briefs WHERE status IN (?, ?)`,
		domain.BriefPending, domain.BriefRunning).Scan(&st.BriefPending); err != nil {
		return domain.Stats{}, err
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM interview_question_runs WHERE status IN (?, ?)`,
		domain.QuestionRunQueued, domain.QuestionRunRunning).Scan(&st.QuestionPending); err != nil {
		return domain.Stats{}, err
	}

	atsRows, err := s.db.QueryContext(ctx,
		`SELECT ats_status, COUNT(*) FROM postings GROUP BY ats_status`)
	if err != nil {
		return domain.Stats{}, err
	}
	defer atsRows.Close()
	for atsRows.Next() {
		var status string
		var count int
		if err := atsRows.Scan(&status, &count); err != nil {
			return domain.Stats{}, err
		}
		switch status {
		case domain.ATSUnchecked, domain.ATSChecking:
			st.ATSPending += count
		case domain.ATSOpen:
			st.ATSOpen += count
		case domain.ATSClosed:
			st.ATSClosed += count
		case domain.ATSError:
			st.ATSError += count
		}
	}
	return st, atsRows.Err()
}

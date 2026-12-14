package store

import (
	"context"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

// PostingFilter narrows the postings library for search.
type PostingFilter struct {
	Tokens       []string
	CompanyID    int64
	RecruiterID  int64
	SourcePlugin string
	RatingStatus string
	ATSStatus    *string
	IsJobPosting *bool
	MinScore     *int
	MaxScore     *int
	PostedFrom   time.Time // inclusive; zero is unbounded
	PostedTo     time.Time // exclusive; zero is unbounded
	Visibility   string    // exclude (default), include, only
	Sort         string    // score (default), newest, posted, title
}

// SearchPostings returns filtered postings in a deterministic order.
func (s *Store) SearchPostings(ctx context.Context, filter PostingFilter, limit, offset int) ([]domain.Posting, error) {
	if limit <= 0 {
		limit = 50
	}
	var where []string
	var args []any
	switch filter.Visibility {
	case "include":
	case "only":
		where = append(where, "p.hidden = 1")
	default:
		where = append(where, "p.hidden = 0")
	}
	if filter.CompanyID > 0 {
		where = append(where, "p.company_id = ?")
		args = append(args, filter.CompanyID)
	}
	if filter.RecruiterID > 0 {
		where = append(where, "p.recruiter_id = ?")
		args = append(args, filter.RecruiterID)
	}
	if filter.SourcePlugin != "" {
		where = append(where, "s.plugin = ?")
		args = append(args, filter.SourcePlugin)
	}
	if filter.RatingStatus != "" {
		where = append(where, "p.rating_status = ?")
		args = append(args, filter.RatingStatus)
	}
	if filter.ATSStatus != nil {
		where = append(where, "p.ats_status = ?")
		args = append(args, *filter.ATSStatus)
	}
	if filter.IsJobPosting != nil {
		where = append(where, "p.is_job_posting = ?")
		args = append(args, boolInt(*filter.IsJobPosting))
	}
	if filter.MinScore != nil {
		where = append(where, "p.score >= ?")
		args = append(args, *filter.MinScore)
	}
	if filter.MaxScore != nil {
		where = append(where, "p.score <= ?")
		args = append(args, *filter.MaxScore)
	}
	if !filter.PostedFrom.IsZero() {
		where = append(where, "COALESCE(NULLIF(p.posted_at, ''), p.created_at) >= ?")
		args = append(args, dbTime(filter.PostedFrom))
	}
	if !filter.PostedTo.IsZero() {
		where = append(where, "COALESCE(NULLIF(p.posted_at, ''), p.created_at) < ?")
		args = append(args, dbTime(filter.PostedTo))
	}
	for _, token := range filter.Tokens {
		token = strings.ToLower(strings.TrimSpace(token))
		if token == "" {
			continue
		}
		where = append(where, `instr(lower(
			COALESCE(p.title, '') || ' ' || COALESCE(p.company, '') || ' ' ||
			COALESCE(p.role, '') || ' ' || COALESCE(p.location, '') || ' ' ||
			COALESCE(p.body, '') || ' ' || COALESCE(p.author, '') || ' ' ||
			COALESCE(p.ats_title, '') || ' ' || COALESCE(p.ats_company, '')
		), ?) > 0`)
		args = append(args, token)
	}
	order := `CASE WHEN p.score IS NULL THEN 1 ELSE 0 END, p.score DESC, p.posted_at DESC, p.id DESC`
	switch filter.Sort {
	case "newest":
		order = "p.created_at DESC, p.id DESC"
	case "posted":
		order = "CASE WHEN p.posted_at = '' THEN 1 ELSE 0 END, p.posted_at DESC, p.id DESC"
	case "title":
		order = "p.title COLLATE NOCASE ASC, p.id ASC"
	}
	query := `SELECT ` + postingColumns + `
		FROM postings p
		JOIN sources s ON s.id = p.source_id
		LEFT JOIN recruiters r ON r.id = p.recruiter_id`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY " + order + " LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Posting
	for rows.Next() {
		posting, err := scanPosting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, posting)
	}
	return out, rows.Err()
}

// ApplicationFilter narrows the applications list for search.
type ApplicationFilter struct {
	Tokens    []string
	Stage     string
	Outcome   string
	CompanyID int64
	PostingID int64
	Sort      string // board (default), updated, applied, next_meeting, created
}

// SearchApplications returns filtered applications with their postings.
func (s *Store) SearchApplications(ctx context.Context, filter ApplicationFilter, limit, offset int) ([]domain.Application, error) {
	if limit <= 0 {
		limit = 50
	}
	var where []string
	var args []any
	if filter.Stage != "" {
		where = append(where, "a.stage = ?")
		args = append(args, filter.Stage)
	}
	if filter.Outcome != "" {
		where = append(where, "a.outcome = ?")
		args = append(args, filter.Outcome)
	}
	if filter.CompanyID > 0 {
		where = append(where, "p.company_id = ?")
		args = append(args, filter.CompanyID)
	}
	if filter.PostingID > 0 {
		where = append(where, "a.posting_id = ?")
		args = append(args, filter.PostingID)
	}
	for _, token := range filter.Tokens {
		token = strings.ToLower(strings.TrimSpace(token))
		if token == "" {
			continue
		}
		where = append(where, `instr(lower(
			COALESCE(p.title, '') || ' ' || COALESCE(p.company, '') || ' ' ||
			COALESCE(p.role, '') || ' ' || COALESCE(p.location, '') || ' ' ||
			COALESCE(p.ats_title, '') || ' ' || COALESCE(p.ats_company, '')
		), ?) > 0`)
		args = append(args, token)
	}
	order := `CASE a.stage
		WHEN 'to_apply' THEN 0 WHEN 'applied' THEN 1 WHEN 'interviewing' THEN 2
		WHEN 'offer' THEN 3 ELSE 4 END,
		CASE WHEN p.score IS NULL THEN 1 ELSE 0 END, p.score DESC, p.posted_at DESC, a.id DESC`
	switch filter.Sort {
	case "updated":
		order = "a.updated_at DESC, a.id DESC"
	case "applied":
		order = "CASE WHEN a.applied_at = '' THEN 1 ELSE 0 END, a.applied_at DESC, a.id DESC"
	case "created":
		order = "a.created_at DESC, a.id DESC"
	case "next_meeting":
		next := `COALESCE((
			SELECT m.starts_at FROM application_meetings m
			WHERE m.application_id = a.id AND m.status = 'scheduled'
			  AND m.starts_at >= strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
			ORDER BY m.starts_at LIMIT 1
		), '')`
		order = "CASE WHEN " + next + " = '' THEN 1 ELSE 0 END, " + next + " ASC, a.id"
	}
	query := `SELECT ` + applicationColumns + `, ` + postingColumns + `
		FROM applications a
		JOIN postings p ON p.id = a.posting_id
		JOIN sources s ON s.id = p.source_id
		LEFT JOIN recruiters r ON r.id = p.recruiter_id`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY " + order + " LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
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

// ApplicationsForPosting returns every application for one posting, newest
// first, including the posting.
func (s *Store) ApplicationsForPosting(ctx context.Context, postingID int64) ([]domain.Application, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+applicationColumns+`, `+postingColumns+`
		 FROM applications a
		 JOIN postings p ON p.id = a.posting_id
		 JOIN sources s ON s.id = p.source_id
		 LEFT JOIN recruiters r ON r.id = p.recruiter_id
		 WHERE a.posting_id = ?
		 ORDER BY a.id DESC`, postingID)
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

// OpenApplicationsByPostingIDs returns the open application for each posting.
func (s *Store) OpenApplicationsByPostingIDs(ctx context.Context, ids []int64) (map[int64]domain.Application, error) {
	out := map[int64]domain.Application{}
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+1)
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, domain.StageClosed)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+applicationColumns+`, `+postingColumns+`
		 FROM applications a
		 JOIN postings p ON p.id = a.posting_id
		 JOIN sources s ON s.id = p.source_id
		 LEFT JOIN recruiters r ON r.id = p.recruiter_id
		 WHERE a.posting_id IN (`+placeholders+`) AND a.stage <> ?
		 ORDER BY a.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		app, err := scanApplication(rows)
		if err != nil {
			return nil, err
		}
		if _, exists := out[app.PostingID]; !exists {
			out[app.PostingID] = app
		}
	}
	return out, rows.Err()
}

// ScheduledMeetings returns upcoming scheduled meetings across applications.
func (s *Store) ScheduledMeetings(ctx context.Context, from time.Time, limit int) ([]domain.ScheduledMeeting, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT m.id, m.application_id, m.kind, m.starts_at, m.duration_minutes,
		        m.attendees, m.location, m.link, m.notes, m.status,
		        m.created_at, m.updated_at,
		        p.id, p.title,
		        COALESCE(NULLIF(p.ats_company, ''), p.company),
		        COALESCE(NULLIF(p.ats_title, ''), p.role),
		        a.stage
		 FROM application_meetings m
		 JOIN applications a ON a.id = m.application_id
		 JOIN postings p ON p.id = a.posting_id
		 WHERE m.status = ? AND m.starts_at >= ? AND a.stage <> ?
		 ORDER BY m.starts_at, m.id
		 LIMIT ?`, domain.MeetingScheduled, dbTime(from), domain.StageClosed, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ScheduledMeeting
	for rows.Next() {
		var sm domain.ScheduledMeeting
		var starts, created, updated string
		if err := rows.Scan(
			&sm.ID, &sm.ApplicationID, &sm.Kind, &starts, &sm.DurationMinutes,
			&sm.Attendees, &sm.Location, &sm.Link, &sm.Notes, &sm.Status,
			&created, &updated,
			&sm.PostingID, &sm.PostingTitle, &sm.Company, &sm.Role, &sm.Stage,
		); err != nil {
			return nil, err
		}
		sm.StartsAt = parseTime(starts)
		sm.CreatedAt = parseTime(created)
		sm.UpdatedAt = parseTime(updated)
		out = append(out, sm)
	}
	return out, rows.Err()
}

package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

// RerateFilter selects postings for a filtered re-rate. Dates are compared
// against the posting date, falling back to the row creation date.
type RerateFilter struct {
	SourcePlugin    string
	PostedFrom      time.Time // inclusive
	PostedTo        time.Time // exclusive
	OnlyJobPostings bool
	IncludeHidden   bool
}

// RerateCounts summarizes the postings that match a re-rate filter.
type RerateCounts struct {
	Total     int
	WillQueue int
	Pending   int
	Running   int
}

// RerateSample is a compact preview of a posting that will be queued.
type RerateSample struct {
	ID           int64
	Title        string
	Company      string
	Role         string
	Source       string
	PostedAt     time.Time
	RatingStatus string
}

func rerateWhere(filter RerateFilter) (string, []any) {
	var where []string
	var args []any
	if source := strings.TrimSpace(filter.SourcePlugin); source != "" {
		where = append(where, "s.plugin = ?")
		args = append(args, source)
	}
	if !filter.PostedFrom.IsZero() {
		where = append(where, "COALESCE(NULLIF(p.posted_at, ''), p.created_at) >= ?")
		args = append(args, dbTime(filter.PostedFrom))
	}
	if !filter.PostedTo.IsZero() {
		where = append(where, "COALESCE(NULLIF(p.posted_at, ''), p.created_at) < ?")
		args = append(args, dbTime(filter.PostedTo))
	}
	if filter.OnlyJobPostings {
		where = append(where, "p.is_job_posting = 1")
	}
	if !filter.IncludeHidden {
		where = append(where, "p.hidden = 0")
	}
	if len(where) == 0 {
		return "1 = 1", nil
	}
	return strings.Join(where, " AND "), args
}

// CountRerate counts matching postings and splits them by what a re-rate would
// do. Pending and running postings are already in the worker and are left alone.
func (s *Store) CountRerate(ctx context.Context, filter RerateFilter) (RerateCounts, error) {
	where, args := rerateWhere(filter)
	query := `SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN p.rating_status IN (?, ?, ?) THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN p.rating_status = ? THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN p.rating_status = ? THEN 1 ELSE 0 END), 0)
		FROM postings p JOIN sources s ON s.id = p.source_id
		WHERE ` + where
	queryArgs := append([]any{
		domain.RatingDone, domain.RatingError, domain.RatingSkipped,
		domain.RatingPending, domain.RatingRunning,
	}, args...)
	var counts RerateCounts
	err := s.db.QueryRowContext(ctx, query, queryArgs...).Scan(
		&counts.Total, &counts.WillQueue, &counts.Pending, &counts.Running,
	)
	return counts, err
}

// SampleRerate returns examples of postings that QueueRerate would queue.
func (s *Store) SampleRerate(ctx context.Context, filter RerateFilter, limit int) ([]RerateSample, error) {
	if limit <= 0 {
		limit = 5
	}
	where, args := rerateWhere(filter)
	query := `SELECT p.id, p.title,
		COALESCE(NULLIF(p.ats_company, ''), p.company),
		COALESCE(NULLIF(p.ats_title, ''), p.role),
		COALESCE(NULLIF(s.label, ''), s.plugin),
		p.posted_at, p.rating_status
		FROM postings p JOIN sources s ON s.id = p.source_id
		WHERE ` + where + fmt.Sprintf(` AND p.rating_status IN (?, ?, ?)
		ORDER BY COALESCE(NULLIF(p.posted_at, ''), p.created_at) DESC, p.id DESC
		LIMIT %d`, limit)
	queryArgs := append([]any{}, args...)
	queryArgs = append(queryArgs, domain.RatingDone, domain.RatingError, domain.RatingSkipped)
	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RerateSample
	for rows.Next() {
		var sample RerateSample
		var posted string
		if err := rows.Scan(
			&sample.ID, &sample.Title, &sample.Company, &sample.Role,
			&sample.Source, &posted, &sample.RatingStatus,
		); err != nil {
			return nil, err
		}
		sample.PostedAt = parseTime(posted)
		out = append(out, sample)
	}
	return out, rows.Err()
}

// QueueRerate marks matching done, failed, or skipped postings as pending. It
// never touches postings that are already pending or running.
func (s *Store) QueueRerate(ctx context.Context, filter RerateFilter) (int, error) {
	where, args := rerateWhere(filter)
	query := `UPDATE postings SET rating_status = ?, rating_attempts = 0,
		rating_error = '', updated_at = ?
		WHERE id IN (
			SELECT p.id FROM postings p JOIN sources s ON s.id = p.source_id
			WHERE ` + where + ` AND p.rating_status IN (?, ?, ?)
		)`
	queryArgs := []any{domain.RatingPending, dbTime(time.Now())}
	queryArgs = append(queryArgs, args...)
	queryArgs = append(queryArgs, domain.RatingDone, domain.RatingError, domain.RatingSkipped)
	res, err := s.db.ExecContext(ctx, query, queryArgs...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

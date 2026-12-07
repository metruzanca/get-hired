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

const postingColumns = `
	l.id, l.source_id, l.company_id, l.recruiter_id,
	COALESCE(r.name, ''), COALESCE(r.agency, ''),
	s.plugin, s.label, l.external_id, l.url, l.title,
	l.company, l.role, l.location, l.workplace, l.salary, l.body, l.author,
	l.posted_at, l.links, l.stage, l.priority, l.priority_locked,
	l.rating_status, l.rating_attempts, l.rating_error, l.score,
	l.rating_summary, l.is_job_posting, l.rating_json, l.rating_raw,
	l.rating_model, l.rated_at, l.prompt_tokens, l.completion_tokens,
	l.cost_usd, l.tech_stack,
	l.ats_provider, l.ats_job_id, l.ats_url, l.ats_apply_url, l.ats_status,
	l.ats_title, l.ats_company, l.ats_location, l.ats_workplace, l.ats_salary,
	l.ats_description, l.ats_error, l.ats_checked_at, l.ats_details_json,
	l.created_at, l.updated_at`

type UpsertResult struct {
	NewIDs       []int64
	NewCount     int
	UpdatedCount int
}

// UpsertPostings inserts new postings and refreshes the source-owned fields of
// existing ones. It never resets stage, priority, or a rating.
func (s *Store) UpsertPostings(ctx context.Context, sourceID int64, postings []domain.PostingInput) (UpsertResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return UpsertResult{}, err
	}
	defer tx.Rollback()

	var result UpsertResult
	seen := map[string]bool{}
	now := dbTime(time.Now())
	for _, posting := range postings {
		posting.ExternalID = strings.TrimSpace(posting.ExternalID)
		if posting.ExternalID == "" || seen[posting.ExternalID] {
			continue
		}
		seen[posting.ExternalID] = true
		posting.Title = strings.TrimSpace(posting.Title)
		if posting.Title == "" {
			posting.Title = "Untitled posting"
		}
		posting.URL = strings.TrimSpace(posting.URL)
		posting.Body = strings.TrimSpace(posting.Body)
		posting.Author = strings.TrimSpace(posting.Author)
		posting.Company = strings.TrimSpace(posting.Company)
		posting.Role = strings.TrimSpace(posting.Role)
		links := marshalStrings(posting.Links)

		var existingID int64
		var existingLinks, existingURL string
		err := tx.QueryRowContext(ctx,
			`SELECT id, links, url FROM postings WHERE source_id = ? AND external_id = ?`,
			sourceID, posting.ExternalID,
		).Scan(&existingID, &existingLinks, &existingURL)
		switch {
		case err == nil:
			resetATS := existingLinks != links || existingURL != posting.URL
			if resetATS {
				if _, err := tx.ExecContext(ctx,
					`UPDATE postings SET url = ?, title = ?, body = ?, author = ?,
						posted_at = ?, links = ?, updated_at = ?,
						ats_provider = '', ats_job_id = '', ats_url = '', ats_apply_url = '',
						ats_status = '', ats_title = '', ats_company = '', ats_location = '',
						ats_workplace = '', ats_salary = '', ats_description = '',
						ats_error = '', ats_checked_at = '', ats_details_json = ''
					 WHERE id = ?`,
					posting.URL, posting.Title, posting.Body, posting.Author,
					dbTime(posting.PostedAt), links, now, existingID,
				); err != nil {
					return UpsertResult{}, err
				}
			} else {
				if _, err := tx.ExecContext(ctx,
					`UPDATE postings SET url = ?, title = ?, body = ?, author = ?,
						posted_at = ?, links = ?, updated_at = ?
					 WHERE id = ?`,
					posting.URL, posting.Title, posting.Body, posting.Author,
					dbTime(posting.PostedAt), links, now, existingID,
				); err != nil {
					return UpsertResult{}, err
				}
			}
			result.UpdatedCount++
		case errors.Is(err, sql.ErrNoRows):
			res, err := tx.ExecContext(ctx,
				`INSERT INTO postings(
					source_id, external_id, url, title, company, role, body, author,
					posted_at, links, stage, priority, rating_status, created_at, updated_at
				 ) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				sourceID, posting.ExternalID, posting.URL, posting.Title, posting.Company, posting.Role,
				posting.Body, posting.Author, dbTime(posting.PostedAt), links,
				domain.StageNew, domain.PriorityBacklog, domain.RatingPending, now, now,
			)
			if err != nil {
				return UpsertResult{}, err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return UpsertResult{}, err
			}
			result.NewIDs = append(result.NewIDs, id)
			result.NewCount++
		default:
			return UpsertResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return UpsertResult{}, err
	}
	return result, nil
}

// ListBoard returns active postings, best match first.
func (s *Store) ListBoard(ctx context.Context) ([]domain.Posting, error) {
	return s.listPostings(ctx,
		`WHERE l.priority = ?
		 ORDER BY CASE WHEN l.score IS NULL THEN 1 ELSE 0 END,
		          l.score DESC, l.posted_at DESC`,
		domain.PriorityActive,
	)
}

// ListBacklog returns low-priority and unrated postings, best match first.
func (s *Store) ListBacklog(ctx context.Context, limit int) ([]domain.Posting, error) {
	if limit <= 0 {
		limit = 2000
	}
	return s.listPostings(ctx,
		`WHERE l.priority = ?
		 ORDER BY CASE WHEN l.score IS NULL THEN 1 ELSE 0 END,
		          l.score DESC, l.posted_at DESC
		 LIMIT ?`,
		domain.PriorityBacklog, limit,
	)
}

func (s *Store) listPostings(ctx context.Context, tail string, args ...any) ([]domain.Posting, error) {
	query := `SELECT ` + postingColumns + `
		FROM postings l
		JOIN sources s ON s.id = l.source_id
		LEFT JOIN recruiters r ON r.id = l.recruiter_id
		` + tail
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

func (s *Store) GetPosting(ctx context.Context, id int64) (domain.Posting, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+postingColumns+`
		 FROM postings l
		 JOIN sources s ON s.id = l.source_id
		 LEFT JOIN recruiters r ON r.id = l.recruiter_id
		 WHERE l.id = ?`, id)
	return scanPosting(row)
}

func scanPosting(row scanner) (domain.Posting, error) {
	var l domain.Posting
	var posted, rated, checked, created, updated string
	var links, tech string
	var locked int
	var score, isJob, companyID, recruiterID sql.NullInt64
	err := row.Scan(
		&l.ID, &l.SourceID, &companyID, &recruiterID, &l.RecruiterName, &l.RecruiterAgency,
		&l.SourcePlugin, &l.SourceLabel, &l.ExternalID, &l.URL, &l.Title,
		&l.Company, &l.Role, &l.Location, &l.Workplace, &l.Salary, &l.Body, &l.Author,
		&posted, &links, &l.Stage, &l.Priority, &locked,
		&l.RatingStatus, &l.RatingAttempts, &l.RatingError, &score,
		&l.RatingSummary, &isJob, &l.RatingJSON, &l.RatingRaw,
		&l.RatingModel, &rated, &l.PromptTokens, &l.CompletionTokens,
		&l.CostUSD, &tech,
		&l.ATSProvider, &l.ATSJobID, &l.ATSURL, &l.ATSApplyURL, &l.ATSStatus,
		&l.ATSTitle, &l.ATSCompany, &l.ATSLocation, &l.ATSWorkplace, &l.ATSSalary,
		&l.ATSDescription, &l.ATSError, &checked, &l.ATSDetailsJSON,
		&created, &updated,
	)
	if err != nil {
		return domain.Posting{}, err
	}
	l.PostedAt = parseTime(posted)
	l.ATSCheckedAt = parseTime(checked)
	l.CompanyID = 0
	if companyID.Valid {
		l.CompanyID = companyID.Int64
	}
	l.RecruiterID = 0
	if recruiterID.Valid {
		l.RecruiterID = recruiterID.Int64
	}
	l.Links = unmarshalStrings(links)
	l.PriorityLocked = locked != 0
	l.Score = scanInt(score)
	l.IsJobPosting = scanBool(isJob)
	l.RatedAt = parseTime(rated)
	l.TechStack = unmarshalStrings(tech)
	l.CreatedAt = parseTime(created)
	l.UpdatedAt = parseTime(updated)
	return l, nil
}

// MovePosting changes a posting's stage. Moving it out of Postings means the user is
// pursuing it, so it becomes active and locked against automatic demotion.
func (s *Store) MovePosting(ctx context.Context, id int64, stage string) error {
	if !domain.ValidStage(stage) {
		return fmt.Errorf("unknown stage %q", stage)
	}
	now := dbTime(time.Now())
	var err error
	if stage == domain.StageNew {
		_, err = s.db.ExecContext(ctx,
			`UPDATE postings SET stage = ?, updated_at = ? WHERE id = ?`,
			stage, now, id,
		)
	} else {
		_, err = s.db.ExecContext(ctx,
			`UPDATE postings SET stage = ?, priority = ?, priority_locked = 1, updated_at = ? WHERE id = ?`,
			stage, domain.PriorityActive, now, id,
		)
	}
	return err
}

func (s *Store) SetPriority(ctx context.Context, id int64, priority string, locked bool) error {
	if priority != domain.PriorityActive && priority != domain.PriorityBacklog {
		return fmt.Errorf("unknown priority %q", priority)
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE postings SET priority = ?, priority_locked = ?, updated_at = ? WHERE id = ?`,
		priority, boolInt(locked), dbTime(time.Now()), id,
	)
	return err
}

func (s *Store) DeletePosting(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM postings WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) CountPostings(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM postings`).Scan(&n)
	return n, err
}

// ---- stats ----

func (s *Store) Stats(ctx context.Context) (domain.Stats, error) {
	var st domain.Stats
	rows, err := s.db.QueryContext(ctx,
		`SELECT priority, rating_status, COUNT(*),
		        COALESCE(SUM(prompt_tokens), 0),
		        COALESCE(SUM(completion_tokens), 0),
		        COALESCE(SUM(cost_usd), 0)
		 FROM postings GROUP BY priority, rating_status`)
	if err != nil {
		return domain.Stats{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var priority, status string
		var count, prompt, completion int
		var cost float64
		if err := rows.Scan(&priority, &status, &count, &prompt, &completion, &cost); err != nil {
			return domain.Stats{}, err
		}
		st.Total += count
		st.PromptTokens += prompt
		st.CompletionTokens += completion
		st.CostUSD += cost
		if priority == domain.PriorityActive {
			st.Active += count
		} else {
			st.Backlog += count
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
	if err := rows.Err(); err != nil {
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

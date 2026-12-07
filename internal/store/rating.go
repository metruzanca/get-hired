package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

// ClaimPendingPosting atomically marks one pending posting as running and returns it.
func (s *Store) ClaimPendingPosting(ctx context.Context) (domain.Posting, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Posting{}, false, err
	}
	defer tx.Rollback()

	var id int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM postings WHERE rating_status = ? ORDER BY id LIMIT 1`,
		domain.RatingPending,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return domain.Posting{}, false, err
		}
		return domain.Posting{}, false, nil
	}
	if err != nil {
		return domain.Posting{}, false, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE postings SET rating_status = ?, rating_attempts = rating_attempts + 1,
			rating_error = '', updated_at = ?
		 WHERE id = ?`,
		domain.RatingRunning, dbTime(time.Now()), id,
	); err != nil {
		return domain.Posting{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Posting{}, false, err
	}
	posting, err := s.GetPosting(ctx, id)
	if err != nil {
		return domain.Posting{}, false, err
	}
	return posting, true, nil
}

// CompleteRating stores a rating and, when autoPromote is on, moves a posting to
// the board or back to the backlog. User-locked postings and postings that have left
// the Postings stage are never moved automatically.
func (s *Store) CompleteRating(
	ctx context.Context,
	id int64,
	rating domain.Rating,
	raw string,
	model string,
	usage domain.Usage,
	autoPromote bool,
	threshold int,
) error {
	data, err := json.Marshal(rating)
	if err != nil {
		return err
	}
	tech := marshalStrings(rating.Extracted.TechStack)
	now := dbTime(time.Now())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`UPDATE postings SET
			rating_status = ?, rating_error = '', score = ?, rating_summary = ?,
			is_job_posting = ?, rating_json = ?, rating_raw = ?, rating_model = ?,
			rated_at = ?, prompt_tokens = ?, completion_tokens = ?, cost_usd = ?,
			company = CASE WHEN ? <> '' THEN ? ELSE company END,
			role = CASE WHEN ? <> '' THEN ? ELSE role END,
			location = CASE WHEN ? <> '' THEN ? ELSE location END,
			workplace = CASE WHEN ? <> '' THEN ? ELSE workplace END,
			salary = CASE WHEN ? <> '' THEN ? ELSE salary END,
			tech_stack = ?,
			updated_at = ?
		 WHERE id = ?`,
		domain.RatingDone, rating.Score, rating.Summary,
		boolInt(rating.IsJobPosting), string(data), raw, model,
		now, usage.PromptTokens, usage.CompletionTokens, usage.CostUSD,
		rating.Extracted.Company, rating.Extracted.Company,
		rating.Extracted.Role, rating.Extracted.Role,
		rating.Extracted.Location, rating.Extracted.Location,
		rating.Extracted.Workplace, rating.Extracted.Workplace,
		rating.Extracted.Salary, rating.Extracted.Salary,
		tech, now, id,
	); err != nil {
		return err
	}

	if rating.IsJobPosting {
		if company := strings.TrimSpace(rating.Extracted.Company); company != "" {
			companyID, err := ensureCompanyTx(ctx, tx, company)
			if err != nil {
				return err
			}
			if companyID > 0 {
				if _, err := tx.ExecContext(ctx,
					`UPDATE postings SET company_id = ? WHERE id = ?`, companyID, id,
				); err != nil {
					return err
				}
			}
		}
	} else {
		if _, err := tx.ExecContext(ctx,
			`UPDATE postings SET company_id = NULL WHERE id = ?`, id,
		); err != nil {
			return err
		}
	}

	if autoPromote {
		qualifies := rating.IsJobPosting && rating.Score >= threshold
		if qualifies {
			if _, err := tx.ExecContext(ctx,
				`UPDATE postings SET priority = ?
				 WHERE id = ? AND priority_locked = 0 AND stage = ?`,
				domain.PriorityActive, id, domain.StageNew,
			); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx,
				`UPDATE postings SET priority = ?
				 WHERE id = ? AND priority_locked = 0 AND stage = ?`,
				domain.PriorityBacklog, id, domain.StageNew,
			); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// FailRating records a rating failure on the posting. Raw is the model output
// when there was one, so the drawer can show what went wrong.
func (s *Store) FailRating(ctx context.Context, id int64, message, raw string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE postings SET rating_status = ?, rating_error = ?, rating_raw = ?, updated_at = ? WHERE id = ?`,
		domain.RatingError, message, raw, dbTime(time.Now()), id,
	)
	return err
}

// ResetRunningRatings returns rows left running by a crash to pending.
func (s *Store) ResetRunningRatings(ctx context.Context) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE postings SET rating_status = ?, rating_error = '', updated_at = ?
		 WHERE rating_status = ?`,
		domain.RatingPending, dbTime(time.Now()), domain.RatingRunning,
	)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ResetRatings re-queues every posting, or only the failed ones.
func (s *Store) ResetRatings(ctx context.Context, failedOnly bool) (int, error) {
	where := `1 = 1`
	if failedOnly {
		where = `rating_status = 'error'`
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE postings SET rating_status = ?, rating_attempts = 0, rating_error = '',
			updated_at = ?
		 WHERE `+where,
		domain.RatingPending, dbTime(time.Now()),
	)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// SetPostingRatingPending asks the worker to rate one posting again.
func (s *Store) SetPostingRatingPending(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE postings SET rating_status = ?, rating_attempts = 0, rating_error = '',
			updated_at = ?
		 WHERE id = ?`,
		domain.RatingPending, dbTime(time.Now()), id,
	)
	return err
}

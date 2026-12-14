package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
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

// CompleteRating stores a rating and, when auto-add is on, creates a To apply
// application for a qualifying posting. Hidden postings and postings that
// already have an open application are left alone.
func (s *Store) CompleteRating(
	ctx context.Context,
	id int64,
	rating domain.Rating,
	raw string,
	model string,
	usage domain.Usage,
	autoAdd bool,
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

	var title, company, role, location, workplace, salary, jobURL, manualRaw string
	var titlePlaceholder int
	if err := tx.QueryRowContext(ctx,
		`SELECT title, company, role, location, workplace, salary, url,
		        title_placeholder, manual_fields
		 FROM postings WHERE id = ?`, id,
	).Scan(&title, &company, &role, &location, &workplace, &salary, &jobURL,
		&titlePlaceholder, &manualRaw); err != nil {
		return err
	}
	manual := fieldSet(unmarshalStrings(manualRaw))

	if rating.IsJobPosting {
		extracted := rating.Extracted
		company = mergeExtractedField(company, extracted.Company, manual["company"])
		role = mergeExtractedField(role, extracted.Role, manual["role"])
		location = mergeExtractedField(location, extracted.Location, manual["location"])
		workplace = mergeExtractedField(workplace, cleanExtractedWorkplace(extracted.Workplace), manual["workplace"])
		salary = mergeExtractedField(salary, extracted.Salary, manual["salary"])
		jobURL = mergeExtractedField(jobURL, cleanExtractedURL(extracted.URL), manual["url"])
		if titlePlaceholder != 0 && strings.TrimSpace(role) != "" {
			if strings.TrimSpace(company) != "" {
				title = strings.TrimSpace(company) + " - " + strings.TrimSpace(role)
			} else {
				title = strings.TrimSpace(role)
			}
			titlePlaceholder = 0
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE postings SET
			rating_status = ?, rating_error = '', score = ?, rating_summary = ?,
			is_job_posting = ?, rating_json = ?, rating_raw = ?, rating_model = ?,
			rated_at = ?, prompt_tokens = ?, completion_tokens = ?, cost_usd = ?,
			title = ?, title_placeholder = ?, company = ?, role = ?, location = ?,
			workplace = ?, salary = ?, url = ?, tech_stack = ?, updated_at = ?
		 WHERE id = ?`,
		domain.RatingDone, rating.Score, rating.Summary,
		boolInt(rating.IsJobPosting), string(data), raw, model,
		now, usage.PromptTokens, usage.CompletionTokens, usage.CostUSD,
		title, titlePlaceholder, company, role, location, workplace, salary, jobURL,
		tech, now, id,
	); err != nil {
		return err
	}

	if rating.IsJobPosting {
		if company != "" {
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
	} else if !manual["company"] {
		if _, err := tx.ExecContext(ctx,
			`UPDATE postings SET company_id = NULL WHERE id = ?`, id,
		); err != nil {
			return err
		}
	}

	if autoAdd && rating.IsJobPosting && rating.Score >= threshold {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO applications(posting_id, stage, created_at, updated_at)
			 SELECT p.id, ?, ?, ? FROM postings p
			 WHERE p.id = ? AND p.hidden = 0
			   AND NOT EXISTS (
			     SELECT 1 FROM applications a
			     WHERE a.posting_id = p.id AND a.stage <> ?
			   )`,
			domain.StageToApply, now, now, id, domain.StageClosed,
		)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			appID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if err := insertEventTx(ctx, tx, appID, domain.EventCreated, "", "", "", now); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func mergeExtractedField(current, extracted string, manual bool) string {
	if manual {
		return current
	}
	if extracted = strings.TrimSpace(extracted); extracted != "" {
		return extracted
	}
	return current
}

func cleanExtractedWorkplace(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "unknown") {
		return ""
	}
	return strings.TrimSpace(raw)
}

func cleanExtractedURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.String()
	default:
		return ""
	}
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

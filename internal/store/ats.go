package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

// ClaimATSCheck picks one lead that needs a linked-job check and marks it as
// checking. Unchecked leads go first, then failed checks, then stale results.
// It returns false when nothing is due.
func (s *Store) ClaimATSCheck(ctx context.Context, recheck, retry, noneTTL time.Duration) (domain.Lead, bool, error) {
	if recheck <= 0 {
		recheck = 24 * time.Hour
	}
	if retry <= 0 {
		retry = time.Hour
	}
	if noneTTL <= 0 {
		noneTTL = 7 * 24 * time.Hour
	}
	now := time.Now()
	recheckBefore := dbTime(now.Add(-recheck))
	retryBefore := dbTime(now.Add(-retry))
	noneBefore := dbTime(now.Add(-noneTTL))

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Lead{}, false, err
	}
	defer tx.Rollback()

	var id int64
	var status string
	err = tx.QueryRowContext(ctx,
		`SELECT id, ats_status FROM leads
		 WHERE ats_status = ''
		    OR (ats_status = 'error' AND (ats_checked_at = '' OR ats_checked_at < ?))
		    OR (ats_status = 'none' AND (ats_checked_at = '' OR ats_checked_at < ?))
		    OR (ats_status IN ('open', 'closed') AND (ats_checked_at = '' OR ats_checked_at < ?))
		 ORDER BY CASE ats_status WHEN '' THEN 0 WHEN 'error' THEN 1 ELSE 2 END, id
		 LIMIT 1`,
		retryBefore, noneBefore, recheckBefore,
	).Scan(&id, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Lead{}, false, nil
	}
	if err != nil {
		return domain.Lead{}, false, err
	}
	updated := dbTime(now)
	res, err := tx.ExecContext(ctx,
		`UPDATE leads SET ats_status = ?, ats_error = '', updated_at = ?
		 WHERE id = ? AND ats_status = ?`,
		domain.ATSChecking, updated, id, status,
	)
	if err != nil {
		return domain.Lead{}, false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Lead{}, false, nil
	}
	if err := tx.Commit(); err != nil {
		return domain.Lead{}, false, err
	}
	lead, err := s.GetLead(ctx, id)
	if err != nil {
		return domain.Lead{}, false, err
	}
	return lead, true, nil
}

// CompleteATSCheck stores a successful check, including a confirmed closed
// posting. The ATS fields stay separate from the rating's extracted fields.
func (s *Store) CompleteATSCheck(ctx context.Context, id int64, p domain.ATSPosting) error {
	now := dbTime(time.Now())
	_, err := s.db.ExecContext(ctx,
		`UPDATE leads SET
			ats_provider = ?, ats_job_id = ?, ats_url = ?, ats_apply_url = ?,
			ats_status = ?, ats_title = ?, ats_company = ?, ats_location = ?,
			ats_workplace = ?, ats_salary = ?, ats_description = ?,
			ats_error = '', ats_checked_at = ?, ats_details_json = ?, updated_at = ?
		 WHERE id = ?`,
		p.Provider, p.JobID, p.URL, p.ApplyURL,
		p.Status, p.Title, p.Company, p.Location,
		p.Workplace, p.Salary, p.Description,
		now, p.DetailsJSON, now, id,
	)
	return err
}

// FailATSCheck stores the resolved ATS identity and the failure. The posting
// stays visible as unverified rather than being treated as closed.
func (s *Store) FailATSCheck(ctx context.Context, id int64, p domain.ATSPosting, message string) error {
	if len(message) > 1000 {
		message = message[:1000]
	}
	now := dbTime(time.Now())
	_, err := s.db.ExecContext(ctx,
		`UPDATE leads SET
			ats_provider = ?, ats_job_id = ?, ats_url = ?, ats_apply_url = ?,
			ats_status = ?, ats_error = ?, ats_checked_at = ?, updated_at = ?
		 WHERE id = ?`,
		p.Provider, p.JobID, p.URL, p.ApplyURL,
		domain.ATSError, message, now, now, id,
	)
	return err
}

// MarkATSNoLink records that the lead has no supported ATS link.
func (s *Store) MarkATSNoLink(ctx context.Context, id int64) error {
	now := dbTime(time.Now())
	_, err := s.db.ExecContext(ctx,
		`UPDATE leads SET ats_status = ?, ats_error = '', ats_checked_at = ?,
			ats_provider = '', ats_job_id = '', ats_url = '', ats_apply_url = '',
			ats_title = '', ats_company = '', ats_location = '', ats_workplace = '',
			ats_salary = '', ats_description = '', ats_details_json = '', updated_at = ?
		 WHERE id = ?`,
		domain.ATSNone, now, now, id,
	)
	return err
}

// ResetATSChecks recovers checks interrupted by a crash or restart. They are
// retried after the normal error backoff, not immediately in a tight loop.
func (s *Store) ResetATSChecks(ctx context.Context) (int64, error) {
	now := dbTime(time.Now())
	res, err := s.db.ExecContext(ctx,
		`UPDATE leads SET ats_status = ?, ats_error = ?, ats_checked_at = ?, updated_at = ?
		 WHERE ats_status = ?`,
		domain.ATSError, "check interrupted by restart", now, now, domain.ATSChecking,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetLeadATSPending queues one lead for a fresh check.
func (s *Store) SetLeadATSPending(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE leads SET ats_status = '', ats_error = '', ats_checked_at = '', updated_at = ?
		 WHERE id = ?`,
		dbTime(time.Now()), id,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("lead %d not found", id)
	}
	return nil
}

// QueueAllATSChecks marks every lead for a fresh check, except one already in
// flight. The caller wakes the worker afterwards.
func (s *Store) QueueAllATSChecks(ctx context.Context) (int64, error) {
	now := dbTime(time.Now())
	res, err := s.db.ExecContext(ctx,
		`UPDATE leads SET ats_status = '', ats_error = '', ats_checked_at = '', updated_at = ?
		 WHERE ats_status != ?`,
		now, domain.ATSChecking,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CountATSPending returns how many leads still need a first check.
func (s *Store) CountATSPending(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM leads WHERE ats_status = ''`).Scan(&n)
	return n, err
}

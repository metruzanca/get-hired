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

const interactionColumns = `
	i.id, i.recruiter_id, i.kind, i.direction, i.occurred_at,
	i.subject, i.content, i.notes, i.created_at, i.updated_at`

// ListRecruiterInteractions returns one recruiter's timeline, newest first.
func (s *Store) ListRecruiterInteractions(ctx context.Context, recruiterID int64) ([]domain.RecruiterInteraction, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+interactionColumns+`
		 FROM recruiter_interactions i
		 WHERE i.recruiter_id = ?
		 ORDER BY i.occurred_at DESC, i.id DESC`, recruiterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RecruiterInteraction
	for rows.Next() {
		item, err := scanInteraction(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) GetRecruiterInteraction(ctx context.Context, id int64) (domain.RecruiterInteraction, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+interactionColumns+`
		 FROM recruiter_interactions i WHERE i.id = ?`, id)
	return scanInteraction(row)
}

func scanInteraction(row scanner) (domain.RecruiterInteraction, error) {
	var item domain.RecruiterInteraction
	var occurred, created, updated string
	err := row.Scan(
		&item.ID, &item.RecruiterID, &item.Kind, &item.Direction, &occurred,
		&item.Subject, &item.Content, &item.Notes, &created, &updated,
	)
	if err != nil {
		return domain.RecruiterInteraction{}, err
	}
	item.OccurredAt = parseTime(occurred)
	item.CreatedAt = parseTime(created)
	item.UpdatedAt = parseTime(updated)
	return item, nil
}

// CreateRecruiterInteraction adds a timeline entry and marks any existing
// brief stale.
func (s *Store) CreateRecruiterInteraction(ctx context.Context, in domain.RecruiterInteractionInput) (domain.RecruiterInteraction, error) {
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RecruiterInteraction{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO recruiter_interactions(
			recruiter_id, kind, direction, occurred_at, subject, content, notes,
			created_at, updated_at
		 ) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.RecruiterID, in.Kind, in.Direction, dbTime(in.OccurredAt),
		strings.TrimSpace(in.Subject), strings.TrimSpace(in.Content),
		strings.TrimSpace(in.Notes), now, now,
	)
	if err != nil {
		return domain.RecruiterInteraction{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.RecruiterInteraction{}, err
	}
	if err := markBriefStaleTx(ctx, tx, in.RecruiterID, now); err != nil {
		return domain.RecruiterInteraction{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.RecruiterInteraction{}, err
	}
	return s.GetRecruiterInteraction(ctx, id)
}

// UpdateRecruiterInteraction edits one timeline entry and marks the brief stale.
func (s *Store) UpdateRecruiterInteraction(ctx context.Context, id int64, in domain.RecruiterInteractionInput) (domain.RecruiterInteraction, error) {
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RecruiterInteraction{}, err
	}
	defer tx.Rollback()
	var recruiterID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT recruiter_id FROM recruiter_interactions WHERE id = ?`, id,
	).Scan(&recruiterID); err != nil {
		return domain.RecruiterInteraction{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE recruiter_interactions SET
			kind = ?, direction = ?, occurred_at = ?, subject = ?, content = ?,
			notes = ?, updated_at = ?
		 WHERE id = ?`,
		in.Kind, in.Direction, dbTime(in.OccurredAt), strings.TrimSpace(in.Subject),
		strings.TrimSpace(in.Content), strings.TrimSpace(in.Notes), now, id,
	); err != nil {
		return domain.RecruiterInteraction{}, err
	}
	if err := markBriefStaleTx(ctx, tx, recruiterID, now); err != nil {
		return domain.RecruiterInteraction{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.RecruiterInteraction{}, err
	}
	return s.GetRecruiterInteraction(ctx, id)
}

// DeleteRecruiterInteraction removes one timeline entry and marks the brief
// stale. UI deletion requires explicit confirmation; MCP has no delete tool.
func (s *Store) DeleteRecruiterInteraction(ctx context.Context, id int64) error {
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var recruiterID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT recruiter_id FROM recruiter_interactions WHERE id = ?`, id,
	).Scan(&recruiterID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recruiter_interactions WHERE id = ?`, id); err != nil {
		return err
	}
	if err := markBriefStaleTx(ctx, tx, recruiterID, now); err != nil {
		return err
	}
	return tx.Commit()
}

func markBriefStaleTx(ctx context.Context, tx *sql.Tx, recruiterID int64, now string) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE recruiter_briefs SET stale = 1, updated_at = ? WHERE recruiter_id = ?`,
		now, recruiterID)
	return err
}

// GetRecruiterBrief returns the stored brief state. A missing row is an empty
// brief with no status.
func (s *Store) GetRecruiterBrief(ctx context.Context, recruiterID int64) (domain.RecruiterBrief, error) {
	var brief domain.RecruiterBrief
	var facts, status, errMsg, model, generated, updated string
	var stale int
	err := s.db.QueryRowContext(ctx,
		`SELECT facts_json, status, stale, error, model, generated_at, updated_at
		 FROM recruiter_briefs WHERE recruiter_id = ?`, recruiterID,
	).Scan(&facts, &status, &stale, &errMsg, &model, &generated, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RecruiterBrief{RecruiterID: recruiterID}, nil
	}
	if err != nil {
		return domain.RecruiterBrief{}, err
	}
	brief.RecruiterID = recruiterID
	brief.Status = status
	brief.Stale = stale != 0
	brief.Error = errMsg
	brief.Model = model
	brief.GeneratedAt = parseTime(generated)
	brief.UpdatedAt = parseTime(updated)
	if strings.TrimSpace(facts) != "" {
		_ = json.Unmarshal([]byte(facts), &brief.Data)
	}
	return brief, nil
}

// QueueRecruiterBriefRefresh marks a recruiter's brief pending while keeping
// the previous facts and generated timestamp.
func (s *Store) QueueRecruiterBriefRefresh(ctx context.Context, recruiterID int64) error {
	now := dbTime(time.Now())
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO recruiter_briefs(recruiter_id, status, stale, updated_at)
		 VALUES(?, ?, 1, ?)
		 ON CONFLICT(recruiter_id) DO UPDATE SET
		   status = excluded.status, error = '', stale = 1,
		   updated_at = excluded.updated_at`,
		recruiterID, domain.BriefPending, now)
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return fmt.Errorf("recruiter %d not found", recruiterID)
		}
		return err
	}
	return nil
}

// ClaimPendingRecruiterBrief atomically marks one pending brief as running.
func (s *Store) ClaimPendingRecruiterBrief(ctx context.Context) (domain.RecruiterBrief, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RecruiterBrief{}, false, err
	}
	defer tx.Rollback()
	var recruiterID int64
	err = tx.QueryRowContext(ctx,
		`SELECT recruiter_id FROM recruiter_briefs
		 WHERE status = ? ORDER BY updated_at, recruiter_id LIMIT 1`,
		domain.BriefPending,
	).Scan(&recruiterID)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return domain.RecruiterBrief{}, false, err
		}
		return domain.RecruiterBrief{}, false, nil
	}
	if err != nil {
		return domain.RecruiterBrief{}, false, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE recruiter_briefs SET status = ?, error = '', updated_at = ? WHERE recruiter_id = ?`,
		domain.BriefRunning, dbTime(time.Now()), recruiterID,
	); err != nil {
		return domain.RecruiterBrief{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return domain.RecruiterBrief{}, false, err
	}
	brief, err := s.GetRecruiterBrief(ctx, recruiterID)
	return brief, err == nil, err
}

// CompleteRecruiterBrief stores a successful refresh and clears stale.
func (s *Store) CompleteRecruiterBrief(ctx context.Context, recruiterID int64, data domain.RecruiterBriefData, model string) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	now := dbTime(time.Now())
	res, err := s.db.ExecContext(ctx,
		`UPDATE recruiter_briefs SET
			facts_json = ?, status = ?, stale = 0, error = ?, model = ?,
			generated_at = ?, updated_at = ?
		 WHERE recruiter_id = ?`,
		string(raw), domain.BriefDone, "", model, now, now, recruiterID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// FailRecruiterBrief records a refresh error without discarding the last good
// brief facts.
func (s *Store) FailRecruiterBrief(ctx context.Context, recruiterID int64, message string) error {
	if len(message) > 1000 {
		message = message[:1000]
	}
	now := dbTime(time.Now())
	_, err := s.db.ExecContext(ctx,
		`UPDATE recruiter_briefs SET status = ?, error = ?, updated_at = ? WHERE recruiter_id = ?`,
		domain.BriefError, message, now, recruiterID)
	return err
}

// ResetRunningRecruiterBriefs recovers refreshes interrupted by a restart.
func (s *Store) ResetRunningRecruiterBriefs(ctx context.Context) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE recruiter_briefs SET status = ?, error = '', updated_at = ? WHERE status = ?`,
		domain.BriefPending, dbTime(time.Now()), domain.BriefRunning)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// CountPendingRecruiterBriefs reports queued or running brief refreshes.
func (s *Store) CountPendingRecruiterBriefs(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM recruiter_briefs WHERE status IN (?, ?)`,
		domain.BriefPending, domain.BriefRunning).Scan(&n)
	return n, err
}

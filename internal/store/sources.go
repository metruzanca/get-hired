package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

const sourceColumns = `
	s.id, s.plugin, s.url, s.label, s.enabled, s.last_synced_at, s.last_title,
	s.last_error, s.created_at,
	(SELECT COUNT(*) FROM postings l WHERE l.source_id = s.id)`

func (s *Store) ListSources(ctx context.Context) ([]domain.Source, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+sourceColumns+` FROM sources s ORDER BY s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Source
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *Store) SourceByID(ctx context.Context, id int64) (domain.Source, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+sourceColumns+` FROM sources s WHERE s.id = ?`, id)
	return scanSource(row)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanSource(row scanner) (domain.Source, error) {
	var src domain.Source
	var enabled int
	var synced, created string
	err := row.Scan(
		&src.ID, &src.Plugin, &src.URL, &src.Label, &enabled, &synced,
		&src.LastTitle, &src.LastError, &created, &src.PostingCount,
	)
	if err != nil {
		return domain.Source{}, err
	}
	src.Enabled = enabled != 0
	src.LastSyncedAt = parseTime(synced)
	src.CreatedAt = parseTime(created)
	return src, nil
}

func (s *Store) AddSource(ctx context.Context, plugin, rawURL, label string) (domain.Source, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return domain.Source{}, fmt.Errorf("source URL is empty")
	}
	if label == "" {
		label = strings.TrimSpace(plugin)
	}
	now := dbTime(time.Now())
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO sources(plugin, url, label, enabled, created_at, updated_at)
		 VALUES(?, ?, ?, 1, ?, ?)`,
		plugin, rawURL, label, now, now,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return domain.Source{}, fmt.Errorf("that source URL is already configured for this plugin")
		}
		return domain.Source{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.Source{}, err
	}
	return s.SourceByID(ctx, id)
}

func (s *Store) SetSourceEnabled(ctx context.Context, id int64, enabled bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE sources SET enabled = ?, updated_at = ? WHERE id = ?`,
		boolInt(enabled), dbTime(time.Now()), id,
	)
	return err
}

func (s *Store) UpdateSourceLabel(ctx context.Context, id int64, label string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE sources SET label = ?, updated_at = ? WHERE id = ?`,
		strings.TrimSpace(label), dbTime(time.Now()), id,
	)
	return err
}

func (s *Store) DeleteSource(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sources WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// MarkSourceSync records a successful sync or the latest failure. A failure
// keeps the last successful sync time.
func (s *Store) MarkSourceSync(ctx context.Context, id int64, title, errMsg string, at time.Time) error {
	now := dbTime(time.Now())
	if errMsg != "" {
		_, err := s.db.ExecContext(ctx,
			`UPDATE sources SET last_error = ?, updated_at = ? WHERE id = ?`,
			errMsg, now, id,
		)
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE sources SET last_synced_at = ?, last_error = '',
			last_title = CASE WHEN ? <> '' THEN ? ELSE last_title END,
			updated_at = ?
		 WHERE id = ?`,
		dbTime(at), strings.TrimSpace(title), strings.TrimSpace(title), now, id,
	)
	return err
}

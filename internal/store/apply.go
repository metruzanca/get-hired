package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// File is one stored application artifact, such as the generated resume PDF.
type File struct {
	Kind      string
	Name      string
	MIME      string
	SHA256    string
	Data      []byte
	UpdatedAt time.Time
}

func (s *Store) SaveFile(ctx context.Context, kind, name, mime, sha string, data []byte) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO application_files(kind, name, mime, sha256, data, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?)
		 ON CONFLICT(kind) DO UPDATE SET
			name = excluded.name, mime = excluded.mime, sha256 = excluded.sha256,
			data = excluded.data, updated_at = excluded.updated_at`,
		kind, name, mime, sha, data, dbTime(time.Now()),
	)
	return err
}

func (s *Store) GetFile(ctx context.Context, kind string) (File, error) {
	var f File
	var updated string
	err := s.db.QueryRowContext(ctx,
		`SELECT kind, name, mime, sha256, data, updated_at
		 FROM application_files WHERE kind = ?`, kind,
	).Scan(&f.Kind, &f.Name, &f.MIME, &f.SHA256, &f.Data, &updated)
	if err != nil {
		return File{}, err
	}
	f.UpdatedAt = parseTime(updated)
	return f, nil
}

func (s *Store) DeleteFile(ctx context.Context, kind string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM application_files WHERE kind = ?`, kind)
	return err
}

// ApplicationAnswer is one remembered answer to an application question.
type ApplicationAnswer struct {
	Key       string
	Text      string
	FieldType string
	Answer    string
	UpdatedAt time.Time
}

func (s *Store) GetApplicationAnswer(ctx context.Context, key string) (string, bool, error) {
	var answer string
	err := s.db.QueryRowContext(ctx,
		`SELECT answer FROM application_answers WHERE question_key = ?`, key).Scan(&answer)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return answer, true, nil
}

func (s *Store) ListApplicationAnswers(ctx context.Context) ([]ApplicationAnswer, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT question_key, question_text, field_type, answer, updated_at
		 FROM application_answers ORDER BY question_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ApplicationAnswer
	for rows.Next() {
		var a ApplicationAnswer
		var updated string
		if err := rows.Scan(&a.Key, &a.Text, &a.FieldType, &a.Answer, &updated); err != nil {
			return nil, err
		}
		a.UpdatedAt = parseTime(updated)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) SaveApplicationAnswers(ctx context.Context, answers []ApplicationAnswer) error {
	if len(answers) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := dbTime(time.Now())
	for _, a := range answers {
		if a.Key == "" || a.Answer == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO application_answers(question_key, question_text, field_type, answer, updated_at)
			 VALUES(?, ?, ?, ?, ?)
			 ON CONFLICT(question_key) DO UPDATE SET
				question_text = excluded.question_text,
				field_type = excluded.field_type,
				answer = excluded.answer,
				updated_at = excluded.updated_at`,
			a.Key, a.Text, a.FieldType, a.Answer, now,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ApplicationRecord is one application attempt for a posting.
type ApplicationRecord struct {
	ID           int64
	PostingID    int64
	Provider     string
	Status       string
	URL          string
	Confirmation string
	Error        string
	AnswersJSON  string
	StartedAt    time.Time
	SubmittedAt  time.Time
}

func (s *Store) CreateApplication(ctx context.Context, postingID int64, provider, url string) (int64, error) {
	now := dbTime(time.Now())
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO applications(posting_id, provider, status, url, started_at)
		 VALUES(?, ?, 'started', ?, ?)`,
		postingID, provider, url, now,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) CompleteApplication(ctx context.Context, id int64, confirmation, answersJSON string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE applications SET status = 'submitted', confirmation = ?, answers_json = ?,
		 submitted_at = ? WHERE id = ?`,
		confirmation, answersJSON, dbTime(time.Now()), id,
	)
	return err
}

func (s *Store) FailApplication(ctx context.Context, id int64, message string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE applications SET status = 'failed', error = ? WHERE id = ?`,
		message, id,
	)
	return err
}

func (s *Store) LatestApplicationForPosting(ctx context.Context, postingID int64) (ApplicationRecord, bool, error) {
	var a ApplicationRecord
	var started, submitted string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, posting_id, provider, status, url, confirmation, error, answers_json,
			started_at, submitted_at
		 FROM applications WHERE posting_id = ? ORDER BY id DESC LIMIT 1`, postingID,
	).Scan(&a.ID, &a.PostingID, &a.Provider, &a.Status, &a.URL, &a.Confirmation,
		&a.Error, &a.AnswersJSON, &started, &submitted)
	if errors.Is(err, sql.ErrNoRows) {
		return ApplicationRecord{}, false, nil
	}
	if err != nil {
		return ApplicationRecord{}, false, err
	}
	a.StartedAt = parseTime(started)
	a.SubmittedAt = parseTime(submitted)
	return a, true, nil
}

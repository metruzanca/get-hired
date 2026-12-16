// Package store owns the SQLite schema and all persistence.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store is the application database.
type Store struct {
	db *sql.DB
}

// Settings is the typed view of the settings table.
type Settings struct {
	OpenRouterKey     string
	OpenRouterModel   string
	Threshold         int
	AutoAdd           bool
	ResumeJSON        string
	MatchingNotes     string
	Preferences       string
	RatingLastError   string
	RatingLastErrorAt string
}

const defaultModel = "deepseek/deepseek-v4.1-flash"

// Open opens path, applies pragmas, and migrates the schema.
func Open(path string) (*Store, error) {
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create database directory: %w", err)
			}
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, pragma := range []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA journal_mode = WAL",
	} {
		if _, err := db.Exec(pragma); err != nil {
			// journal_mode=WAL is not supported for in-memory databases.
			if strings.Contains(pragma, "journal_mode") {
				continue
			}
			db.Close()
			return nil, err
		}
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	st := &Store{db: db}
	if _, err := st.ensureManualSource(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := st.backfillCompanies(context.Background()); err != nil {
		log.Printf("store: company backfill: %v", err)
	}
	return st, nil
}

func (s *Store) Close() error { return s.db.Close() }

func migrate(db *sql.DB) error {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > 10 {
		return fmt.Errorf("database schema version %d is newer than this app supports", version)
	}
	if version < 1 {
		if err := migrateV1(db); err != nil {
			return err
		}
	}
	if version < 2 {
		if err := migrateV2(db); err != nil {
			return err
		}
	}
	if version < 3 {
		if err := migrateV3(db); err != nil {
			return err
		}
	}
	if version < 4 {
		if err := migrateV4(db); err != nil {
			return err
		}
	}
	if version < 5 {
		if err := migrateV5(db); err != nil {
			return err
		}
	}
	if version < 6 {
		if err := migrateV6(db); err != nil {
			return err
		}
	}
	if version < 7 {
		if err := migrateV7(db); err != nil {
			return err
		}
	}
	if version < 8 {
		if err := migrateV8(db); err != nil {
			return err
		}
	}
	if version < 9 {
		if err := migrateV9(db); err != nil {
			return err
		}
	}
	if version < 10 {
		if err := migrateV10(db); err != nil {
			return err
		}
	}
	return nil
}

func migrateV1(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sources (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			plugin TEXT NOT NULL,
			url TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			last_synced_at TEXT NOT NULL DEFAULT '',
			last_title TEXT NOT NULL DEFAULT '',
			last_error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(plugin, url)
		)`,
		`CREATE TABLE IF NOT EXISTS leads (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
			external_id TEXT NOT NULL,
			url TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL DEFAULT '',
			company TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL DEFAULT '',
			location TEXT NOT NULL DEFAULT '',
			workplace TEXT NOT NULL DEFAULT '',
			salary TEXT NOT NULL DEFAULT '',
			body TEXT NOT NULL DEFAULT '',
			author TEXT NOT NULL DEFAULT '',
			posted_at TEXT NOT NULL DEFAULT '',
			links TEXT NOT NULL DEFAULT '[]',
			stage TEXT NOT NULL DEFAULT 'lead',
			priority TEXT NOT NULL DEFAULT 'backlog',
			priority_locked INTEGER NOT NULL DEFAULT 0,
			rating_status TEXT NOT NULL DEFAULT 'pending',
			rating_attempts INTEGER NOT NULL DEFAULT 0,
			rating_error TEXT NOT NULL DEFAULT '',
			score INTEGER,
			rating_summary TEXT NOT NULL DEFAULT '',
			is_job_posting INTEGER,
			rating_json TEXT NOT NULL DEFAULT '',
			rating_raw TEXT NOT NULL DEFAULT '',
			rating_model TEXT NOT NULL DEFAULT '',
			rated_at TEXT NOT NULL DEFAULT '',
			prompt_tokens INTEGER NOT NULL DEFAULT 0,
			completion_tokens INTEGER NOT NULL DEFAULT 0,
			cost_usd REAL NOT NULL DEFAULT 0,
			tech_stack TEXT NOT NULL DEFAULT '[]',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(source_id, external_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_leads_stage ON leads(priority, stage)`,
		`CREATE INDEX IF NOT EXISTS idx_leads_rating ON leads(rating_status)`,
		`CREATE INDEX IF NOT EXISTS idx_leads_source ON leads(source_id)`,
	}
	for _, stmt := range statements {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v1: %w\n%s", err, stmt)
		}
	}

	defaults := map[string]string{
		"openrouter_key":       "",
		"openrouter_model":     defaultModel,
		"match_threshold":      "65",
		"auto_promote":         "1",
		"resume_json":          "",
		"preferences":          "",
		"rating_last_error":    "",
		"rating_last_error_at": "",
	}
	now := dbTime(time.Now())
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for key, value := range defaults {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO settings(key, value, updated_at) VALUES(?, ?, ?)`,
			key, value, now,
		); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 1"); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateV2(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS companies (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			normalized_name TEXT NOT NULL UNIQUE,
			website TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			applied_on TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS company_aliases (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			company_id INTEGER NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
			alias TEXT NOT NULL,
			normalized_alias TEXT NOT NULL UNIQUE,
			created_at TEXT NOT NULL
		)`,
		`ALTER TABLE leads ADD COLUMN company_id INTEGER REFERENCES companies(id)`,
		`CREATE INDEX IF NOT EXISTS idx_leads_company ON leads(company_id)`,
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v2: %w\n%s", err, stmt)
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 2"); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateV3(db *sql.DB) error {
	statements := []string{
		`ALTER TABLE leads ADD COLUMN ats_provider TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_job_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_apply_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_status TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_title TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_company TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_location TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_workplace TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_salary TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_description TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_error TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_checked_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE leads ADD COLUMN ats_details_json TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS idx_leads_ats_status ON leads(ats_status)`,
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v3: %w\n%s", err, stmt)
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 3"); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateV4(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS application_files (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			kind TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL DEFAULT '',
			mime TEXT NOT NULL DEFAULT '',
			sha256 TEXT NOT NULL DEFAULT '',
			data BLOB NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS application_answers (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			question_key TEXT NOT NULL UNIQUE,
			question_text TEXT NOT NULL DEFAULT '',
			field_type TEXT NOT NULL DEFAULT '',
			answer TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS applications (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			lead_id INTEGER NOT NULL REFERENCES leads(id) ON DELETE CASCADE,
			provider TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			confirmation TEXT NOT NULL DEFAULT '',
			error TEXT NOT NULL DEFAULT '',
			answers_json TEXT NOT NULL DEFAULT '',
			started_at TEXT NOT NULL,
			submitted_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_applications_lead ON applications(lead_id)`,
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v4: %w\n%s", err, stmt)
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 4"); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateV5(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS recruiters (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			normalized_name TEXT NOT NULL,
			normalized_agency TEXT NOT NULL DEFAULT '',
			agency TEXT NOT NULL DEFAULT '',
			email TEXT NOT NULL DEFAULT '',
			phone TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_recruiters_identity
		 ON recruiters(normalized_name, normalized_agency)`,
		`ALTER TABLE leads ADD COLUMN recruiter_id INTEGER REFERENCES recruiters(id) ON DELETE SET NULL`,
		`CREATE INDEX IF NOT EXISTS idx_leads_recruiter ON leads(recruiter_id)`,
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v5: %w\n%s", err, stmt)
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 5"); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateV6 renames leads to postings. The old browser attempt table keeps its
// name until applications exist; only its foreign key moves to the new table.
func migrateV6(db *sql.DB) error {
	statements := []string{
		`ALTER TABLE leads RENAME TO postings`,
		`ALTER TABLE applications RENAME COLUMN lead_id TO posting_id`,
		`UPDATE postings SET stage = 'new' WHERE stage = 'lead'`,
		`UPDATE sources SET url = 'manual://postings' WHERE plugin = 'manual' AND url = 'manual://leads'`,
		`DROP INDEX IF EXISTS idx_leads_stage`,
		`DROP INDEX IF EXISTS idx_leads_rating`,
		`DROP INDEX IF EXISTS idx_leads_source`,
		`DROP INDEX IF EXISTS idx_leads_company`,
		`DROP INDEX IF EXISTS idx_leads_ats_status`,
		`DROP INDEX IF EXISTS idx_leads_recruiter`,
		`CREATE INDEX IF NOT EXISTS idx_postings_stage ON postings(priority, stage)`,
		`CREATE INDEX IF NOT EXISTS idx_postings_rating ON postings(rating_status)`,
		`CREATE INDEX IF NOT EXISTS idx_postings_source ON postings(source_id)`,
		`CREATE INDEX IF NOT EXISTS idx_postings_company ON postings(company_id)`,
		`CREATE INDEX IF NOT EXISTS idx_postings_ats_status ON postings(ats_status)`,
		`CREATE INDEX IF NOT EXISTS idx_postings_recruiter ON postings(recruiter_id)`,
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v6: %w\n%s", err, stmt)
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 6"); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateV7 replaces the browser attempt applications table with tracked
// applications, their events, meetings, and submissions. Posting workflow
// columns and the manual company applied date are removed.
func migrateV7(db *sql.DB) error {
	statements := []string{
		`ALTER TABLE applications RENAME TO browser_attempts`,
		`CREATE TABLE applications (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			posting_id INTEGER NOT NULL REFERENCES postings(id) ON DELETE CASCADE,
			stage TEXT NOT NULL DEFAULT 'to_apply',
			outcome TEXT NOT NULL DEFAULT '',
			applied_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE UNIQUE INDEX idx_applications_active
		 ON applications(posting_id) WHERE stage <> 'closed'`,
		`CREATE TABLE application_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			application_id INTEGER NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
			kind TEXT NOT NULL,
			from_stage TEXT NOT NULL DEFAULT '',
			to_stage TEXT NOT NULL DEFAULT '',
			body TEXT NOT NULL DEFAULT '',
			occurred_at TEXT NOT NULL,
			edited_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX idx_application_events_app ON application_events(application_id, occurred_at)`,
		`CREATE TABLE application_meetings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			application_id INTEGER NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
			kind TEXT NOT NULL,
			starts_at TEXT NOT NULL,
			duration_minutes INTEGER NOT NULL DEFAULT 0,
			attendees TEXT NOT NULL DEFAULT '',
			location TEXT NOT NULL DEFAULT '',
			link TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'scheduled',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX idx_application_meetings_app ON application_meetings(application_id, starts_at)`,
		`CREATE TABLE submissions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			application_id INTEGER NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
			provider TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			confirmation TEXT NOT NULL DEFAULT '',
			error TEXT NOT NULL DEFAULT '',
			answers_json TEXT NOT NULL DEFAULT '',
			started_at TEXT NOT NULL,
			submitted_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX idx_submissions_application ON submissions(application_id)`,

		// One application per pursued posting, keeping the posting stage.
		`INSERT INTO applications(posting_id, stage, outcome, applied_at, created_at, updated_at)
		 SELECT p.id, p.stage, '',
		        CASE WHEN c.applied_on <> '' THEN c.applied_on || 'T00:00:00Z'
		             WHEN p.updated_at <> '' THEN p.updated_at
		             ELSE p.created_at END,
		        p.created_at, p.updated_at
		 FROM postings p
		 LEFT JOIN companies c ON c.id = p.company_id
		 WHERE p.stage IN ('applied', 'interviewing', 'offer', 'closed')`,

		// Browser attempts always came from a posting that moved to Applied, but
		// keep any orphan attempts by creating their application first.
		`INSERT INTO applications(posting_id, stage, outcome, applied_at, created_at, updated_at)
		 SELECT DISTINCT p.id, 'applied', '',
		        COALESCE(NULLIF(b.submitted_at, ''), NULLIF(p.updated_at, ''), p.created_at),
		        p.created_at, p.updated_at
		 FROM browser_attempts b
		 JOIN postings p ON p.id = b.posting_id
		 WHERE NOT EXISTS (
		   SELECT 1 FROM applications a
		   WHERE a.posting_id = p.id AND a.stage <> 'closed'
		 )`,

		`INSERT INTO application_events(application_id, kind, body, occurred_at)
		 SELECT id, 'created', '', created_at FROM applications`,

		`INSERT INTO application_events(application_id, kind, from_stage, to_stage, occurred_at)
		 SELECT id, 'stage_changed', 'to_apply', stage,
		        CASE WHEN applied_at <> '' THEN applied_at ELSE created_at END
		 FROM applications`,

		`INSERT INTO submissions(application_id, provider, status, url, confirmation, error,
		   answers_json, started_at, submitted_at)
		 SELECT a.id, b.provider, b.status, b.url, b.confirmation, b.error,
		        b.answers_json, b.started_at, b.submitted_at
		 FROM browser_attempts b
		 JOIN applications a ON a.posting_id = b.posting_id`,

		`DROP TABLE browser_attempts`,

		`ALTER TABLE postings ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0`,
		`DROP INDEX IF EXISTS idx_postings_stage`,
		`ALTER TABLE postings DROP COLUMN stage`,
		`ALTER TABLE postings DROP COLUMN priority`,
		`ALTER TABLE postings DROP COLUMN priority_locked`,

		`ALTER TABLE companies DROP COLUMN applied_on`,

		`INSERT INTO settings(key, value, updated_at)
		 SELECT 'auto_add_applications', value, updated_at FROM settings WHERE key = 'auto_promote'
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		`DELETE FROM settings WHERE key = 'auto_promote'`,
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v7: %w\n%s", err, stmt)
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 7"); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateV8(db *sql.DB) error {
	statements := []string{
		`ALTER TABLE postings ADD COLUMN title_placeholder INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE postings ADD COLUMN manual_fields TEXT NOT NULL DEFAULT '[]'`,
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v8: %w\n%s", err, stmt)
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 8"); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateV9(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE recruiter_interactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			recruiter_id INTEGER NOT NULL REFERENCES recruiters(id) ON DELETE CASCADE,
			kind TEXT NOT NULL,
			direction TEXT NOT NULL,
			occurred_at TEXT NOT NULL,
			subject TEXT NOT NULL DEFAULT '',
			content TEXT NOT NULL,
			notes TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX idx_recruiter_interactions_recruiter
		 ON recruiter_interactions(recruiter_id, occurred_at)`,
		`CREATE TABLE recruiter_briefs (
			recruiter_id INTEGER PRIMARY KEY REFERENCES recruiters(id) ON DELETE CASCADE,
			facts_json TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			stale INTEGER NOT NULL DEFAULT 0,
			error TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			generated_at TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v9: %w\n%s", err, stmt)
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 9"); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateV10(db *sql.DB) error {
	statements := []string{
		`ALTER TABLE applications ADD COLUMN question_context_version INTEGER NOT NULL DEFAULT 0`,
		`CREATE TABLE interview_question_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			application_id INTEGER NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
			trigger_kind TEXT NOT NULL,
			status TEXT NOT NULL,
			error TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			context_version INTEGER NOT NULL DEFAULT 0,
			prompt_tokens INTEGER NOT NULL DEFAULT 0,
			completion_tokens INTEGER NOT NULL DEFAULT 0,
			cost_usd REAL NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			started_at TEXT NOT NULL DEFAULT '',
			finished_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX idx_interview_question_runs_application
		 ON interview_question_runs(application_id, id)`,
		`CREATE TABLE interview_questions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			application_id INTEGER NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
			run_id INTEGER REFERENCES interview_question_runs(id) ON DELETE SET NULL,
			text TEXT NOT NULL,
			why TEXT NOT NULL,
			audience TEXT NOT NULL,
			meeting_kinds TEXT NOT NULL DEFAULT '[]',
			origin TEXT NOT NULL,
			status TEXT NOT NULL,
			answer TEXT NOT NULL DEFAULT '',
			supersede_reason TEXT NOT NULL DEFAULT '',
			asked_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX idx_interview_questions_application
		 ON interview_questions(application_id, id)`,
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrate v10: %w\n%s", err, stmt)
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 10"); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- settings ----

func (s *Store) LoadSettings(ctx context.Context) (Settings, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return Settings{}, err
	}
	defer rows.Close()
	values := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return Settings{}, err
		}
		values[k] = v
	}
	if err := rows.Err(); err != nil {
		return Settings{}, err
	}
	threshold := 65
	if n, err := strconv.Atoi(values["match_threshold"]); err == nil {
		threshold = n
	}
	return Settings{
		OpenRouterKey:     values["openrouter_key"],
		OpenRouterModel:   firstNonEmpty(values["openrouter_model"], defaultModel),
		Threshold:         threshold,
		AutoAdd:           values["auto_add_applications"] != "0",
		ResumeJSON:        values["resume_json"],
		MatchingNotes:     values["matching_notes"],
		Preferences:       values["preferences"],
		RatingLastError:   values["rating_last_error"],
		RatingLastErrorAt: values["rating_last_error_at"],
	}, nil
}

func (s *Store) SaveSettings(ctx context.Context, cfg Settings) error {
	if cfg.OpenRouterModel == "" {
		cfg.OpenRouterModel = defaultModel
	}
	values := map[string]string{
		"openrouter_key":        cfg.OpenRouterKey,
		"openrouter_model":      cfg.OpenRouterModel,
		"match_threshold":       strconv.Itoa(cfg.Threshold),
		"auto_add_applications": boolString(cfg.AutoAdd),
		"resume_json":           cfg.ResumeJSON,
		"matching_notes":        cfg.MatchingNotes,
		"preferences":           cfg.Preferences,
	}
	now := dbTime(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range values {
		if _, err := tx.Exec(
			`INSERT INTO settings(key, value, updated_at) VALUES(?, ?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			k, v, now,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PluginSetting returns a configuration value stored for one plugin. Unknown
// plugins and keys return an empty string.
func (s *Store) PluginSetting(ctx context.Context, plugin, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx,
		`SELECT value FROM settings WHERE key = ?`, pluginSettingKey(plugin, key)).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

// SetPluginSetting stores a configuration value for one plugin. The settings
// table is a key/value store, so this needs no schema change.
func (s *Store) SetPluginSetting(ctx context.Context, plugin, key, value string) error {
	now := dbTime(time.Now())
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO settings(key, value, updated_at) VALUES(?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		pluginSettingKey(plugin, key), value, now,
	)
	return err
}

func pluginSettingKey(plugin, key string) string {
	return "plugin:" + plugin + ":" + key
}

func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO settings(key, value, updated_at) VALUES(?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, dbTime(time.Now()),
	)
	return err
}

func (s *Store) SetRatingError(ctx context.Context, message string) error {
	if err := s.SetSetting(ctx, "rating_last_error", message); err != nil {
		return err
	}
	at := ""
	if message != "" {
		at = dbTime(time.Now())
	}
	return s.SetSetting(ctx, "rating_last_error_at", at)
}

// ---- helpers ----

func dbTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func boolString(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func intBool(v int) bool { return v != 0 }

func nullableBool(v *bool) any {
	if v == nil {
		return nil
	}
	return boolInt(*v)
}

func nullableInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func scanBool(v sql.NullInt64) *bool {
	if !v.Valid {
		return nil
	}
	b := v.Int64 != 0
	return &b
}

func scanInt(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

func marshalStrings(values []string) string {
	if values == nil {
		return "[]"
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func unmarshalStrings(raw string) []string {
	if raw == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/metruzanca/get-hired/internal/domain"
)

var companySuffixes = map[string]bool{
	"inc": true, "incorporated": true, "llc": true, "ltd": true,
	"limited": true, "corp": true, "corporation": true, "co": true,
	"company": true, "gmbh": true, "ag": true, "sa": true, "sas": true,
	"srl": true, "bv": true, "nv": true, "plc": true, "pte": true,
	"pty": true, "oy": true, "ab": true, "as": true,
}

// normalizeCompanyName produces the matching key for a company. It removes
// punctuation, turns & into "and", and strips trailing legal suffixes, but it
// keeps meaningful words such as Labs, AI, and Technologies.
func normalizeCompanyName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, "&", " and ")
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			continue
		}
		b.WriteByte(' ')
	}
	parts := strings.Fields(b.String())
	for len(parts) > 1 && companySuffixes[parts[len(parts)-1]] {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, " ")
}

// EnsureCompany finds or creates a company by normalized name or alias.
func (s *Store) EnsureCompany(ctx context.Context, name string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := ensureCompanyTx(ctx, tx, name)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func ensureCompanyTx(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	display := strings.TrimSpace(name)
	normalized := normalizeCompanyName(display)
	if normalized == "" {
		return 0, nil
	}
	var id int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM companies WHERE normalized_name = ?`, normalized,
	).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = tx.QueryRowContext(ctx,
		`SELECT company_id FROM company_aliases WHERE normalized_alias = ?`, normalized,
	).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	now := dbTime(time.Now())
	res, err := tx.ExecContext(ctx,
		`INSERT INTO companies(name, normalized_name, created_at, updated_at)
		 VALUES(?, ?, ?, ?)`,
		display, normalized, now, now,
	)
	if err != nil {
		// A concurrent rating may have created the same company.
		if strings.Contains(err.Error(), "UNIQUE") {
			if scanErr := tx.QueryRowContext(ctx,
				`SELECT id FROM companies WHERE normalized_name = ?`, normalized,
			).Scan(&id); scanErr == nil {
				return id, nil
			}
		}
		return 0, err
	}
	return res.LastInsertId()
}

const companySelect = `
	SELECT c.id, c.name, c.website, c.notes,
	       COALESCE(substr(MIN(NULLIF(a.applied_at, '')), 1, 10), ''),
	       c.created_at, c.updated_at,
	       COUNT(DISTINCT l.id), COUNT(DISTINCT l.source_id),
	       COALESCE(SUM(CASE WHEN a.stage IN ('applied','interviewing','offer') THEN 1 ELSE 0 END), 0),
	       MIN(NULLIF(l.posted_at, '')), MAX(NULLIF(l.posted_at, ''))
	FROM companies c
	LEFT JOIN postings l ON l.company_id = c.id
	LEFT JOIN applications a ON a.posting_id = l.id`

// ListCompanies returns companies with their posting and source counts. Applied
// companies sort first, then the most recently seen, then name.
func (s *Store) ListCompanies(ctx context.Context) ([]domain.Company, error) {
	rows, err := s.db.QueryContext(ctx, companySelect+`
		GROUP BY c.id
		ORDER BY CASE WHEN MIN(NULLIF(a.applied_at, '')) IS NULL THEN 1 ELSE 0 END,
		         CASE WHEN MAX(NULLIF(l.posted_at, '')) IS NULL THEN 1 ELSE 0 END,
		         MAX(NULLIF(l.posted_at, '')) DESC,
		         c.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Company
	for rows.Next() {
		company, err := scanCompany(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, company)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	aliases, err := s.companyAliases(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Aliases = aliases[out[i].ID]
	}
	return out, nil
}

func (s *Store) GetCompany(ctx context.Context, id int64) (domain.CompanyDetail, error) {
	row := s.db.QueryRowContext(ctx, companySelect+`
		WHERE c.id = ?
		GROUP BY c.id`, id)
	company, err := scanCompany(row)
	if err != nil {
		return domain.CompanyDetail{}, err
	}
	aliasRows, err := s.db.QueryContext(ctx,
		`SELECT alias FROM company_aliases WHERE company_id = ? ORDER BY alias`, id)
	if err != nil {
		return domain.CompanyDetail{}, err
	}
	defer aliasRows.Close()
	for aliasRows.Next() {
		var alias string
		if err := aliasRows.Scan(&alias); err != nil {
			return domain.CompanyDetail{}, err
		}
		company.Aliases = append(company.Aliases, alias)
	}
	if err := aliasRows.Err(); err != nil {
		return domain.CompanyDetail{}, err
	}

	postingRows, err := s.db.QueryContext(ctx, `
		SELECT l.id, COALESCE(a.id, 0), l.title, l.company, l.role,
		       COALESCE(a.stage, ''), COALESCE(a.outcome, ''),
		       s.plugin, s.label, l.posted_at, l.score, l.rating_status, l.url
		FROM postings l
		JOIN sources s ON s.id = l.source_id
		LEFT JOIN applications a ON a.id = (
		  SELECT id FROM applications WHERE posting_id = l.id
		  ORDER BY CASE WHEN stage <> 'closed' THEN 0 ELSE 1 END, id DESC LIMIT 1
		)
		WHERE l.company_id = ?
		ORDER BY l.posted_at DESC, l.id DESC`, id)
	if err != nil {
		return domain.CompanyDetail{}, err
	}
	defer postingRows.Close()
	var postings []domain.CompanyPosting
	for postingRows.Next() {
		var posting domain.CompanyPosting
		var posted string
		var score sql.NullInt64
		if err := postingRows.Scan(
			&posting.PostingID, &posting.ApplicationID, &posting.Title, &posting.Company, &posting.Role,
			&posting.ApplicationStage, &posting.Outcome,
			&posting.SourcePlugin, &posting.SourceLabel, &posted, &score,
			&posting.RatingStatus, &posting.URL,
		); err != nil {
			return domain.CompanyDetail{}, err
		}
		posting.PostedAt = parseTime(posted)
		posting.Score = scanInt(score)
		postings = append(postings, posting)
	}
	if err := postingRows.Err(); err != nil {
		return domain.CompanyDetail{}, err
	}
	return domain.CompanyDetail{Company: company, Postings: postings}, nil
}

func scanCompany(row scanner) (domain.Company, error) {
	var c domain.Company
	var created, updated string
	var firstSeen, lastSeen sql.NullString
	err := row.Scan(
		&c.ID, &c.Name, &c.Website, &c.Notes, &c.AppliedOn, &created, &updated,
		&c.PostingCount, &c.SourceCount, &c.OpenCount, &firstSeen, &lastSeen,
	)
	if err != nil {
		return domain.Company{}, err
	}
	c.CreatedAt = parseTime(created)
	c.UpdatedAt = parseTime(updated)
	if firstSeen.Valid {
		c.FirstSeen = parseTime(firstSeen.String)
	}
	if lastSeen.Valid {
		c.LastSeen = parseTime(lastSeen.String)
	}
	return c, nil
}

func (s *Store) companyAliases(ctx context.Context) (map[int64][]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT company_id, alias FROM company_aliases ORDER BY alias`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var id int64
		var alias string
		if err := rows.Scan(&id, &alias); err != nil {
			return nil, err
		}
		out[id] = append(out[id], alias)
	}
	return out, rows.Err()
}

// CompanyInput is the manual create form.
type CompanyInput struct {
	Name    string
	Website string
	Notes   string
}

// CreateCompanyResult reports whether the company was new.
type CreateCompanyResult struct {
	ID      int64
	Created bool
}

// CreateCompany creates a company or returns the existing one that matches
// its normalized name or an alias.
func (s *Store) CreateCompany(ctx context.Context, in CompanyInput) (CreateCompanyResult, error) {
	name := strings.TrimSpace(in.Name)
	normalized := normalizeCompanyName(name)
	if normalized == "" {
		return CreateCompanyResult{}, fmt.Errorf("company name is empty")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CreateCompanyResult{}, err
	}
	defer tx.Rollback()

	var id int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM companies WHERE normalized_name = ?`, normalized,
	).Scan(&id)
	if err == nil {
		return CreateCompanyResult{ID: id, Created: false}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CreateCompanyResult{}, err
	}
	err = tx.QueryRowContext(ctx,
		`SELECT company_id FROM company_aliases WHERE normalized_alias = ?`, normalized,
	).Scan(&id)
	if err == nil {
		return CreateCompanyResult{ID: id, Created: false}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CreateCompanyResult{}, err
	}

	now := dbTime(time.Now())
	res, err := tx.ExecContext(ctx,
		`INSERT INTO companies(name, normalized_name, website, notes, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?)`,
		name, normalized, strings.TrimSpace(in.Website), strings.TrimSpace(in.Notes),
		now, now,
	)
	if err != nil {
		return CreateCompanyResult{}, err
	}
	id, err = res.LastInsertId()
	if err != nil {
		return CreateCompanyResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return CreateCompanyResult{}, err
	}
	return CreateCompanyResult{ID: id, Created: true}, nil
}

// SaveCompany updates the editable company metadata.
func (s *Store) SaveCompany(ctx context.Context, id int64, website, notes string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE companies SET website = ?, notes = ?, updated_at = ?
		 WHERE id = ?`,
		strings.TrimSpace(website), strings.TrimSpace(notes),
		dbTime(time.Now()), id,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// RenameCompany renames a company, or merges it into an existing company when
// the new name matches. It returns the surviving company id.
func (s *Store) RenameCompany(ctx context.Context, id int64, newName string) (int64, error) {
	name := strings.TrimSpace(newName)
	normalized := normalizeCompanyName(name)
	if normalized == "" {
		return 0, fmt.Errorf("company name is empty")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var oldName, oldNormalized string
	if err := tx.QueryRowContext(ctx,
		`SELECT name, normalized_name FROM companies WHERE id = ?`, id,
	).Scan(&oldName, &oldNormalized); err != nil {
		return 0, err
	}

	var target int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM companies WHERE normalized_name = ? AND id <> ?`, normalized, id,
	).Scan(&target)
	if err == nil {
		if err := mergeCompanyTx(ctx, tx, id, target); err != nil {
			return 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		return target, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = tx.QueryRowContext(ctx,
		`SELECT company_id FROM company_aliases WHERE normalized_alias = ? AND company_id <> ?`,
		normalized, id,
	).Scan(&target)
	if err == nil {
		if err := mergeCompanyTx(ctx, tx, id, target); err != nil {
			return 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		return target, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	now := dbTime(time.Now())
	if _, err := tx.ExecContext(ctx,
		`UPDATE companies SET name = ?, normalized_name = ?, updated_at = ? WHERE id = ?`,
		name, normalized, now, id,
	); err != nil {
		return 0, err
	}
	if oldNormalized != normalized {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO company_aliases(company_id, alias, normalized_alias, created_at)
			 VALUES(?, ?, ?, ?)`,
			id, oldName, oldNormalized, now,
		); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// MergeCompany merges from into to.
func (s *Store) MergeCompany(ctx context.Context, from, to int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := mergeCompanyTx(ctx, tx, from, to); err != nil {
		return err
	}
	return tx.Commit()
}

func mergeCompanyTx(ctx context.Context, tx *sql.Tx, from, to int64) error {
	if from == to {
		return nil
	}
	var fromName, fromNormalized, fromWebsite, fromNotes string
	if err := tx.QueryRowContext(ctx,
		`SELECT name, normalized_name, website, notes FROM companies WHERE id = ?`, from,
	).Scan(&fromName, &fromNormalized, &fromWebsite, &fromNotes); err != nil {
		return err
	}
	var toWebsite, toNotes string
	if err := tx.QueryRowContext(ctx,
		`SELECT website, notes FROM companies WHERE id = ?`, to,
	).Scan(&toWebsite, &toNotes); err != nil {
		return err
	}

	notes := toNotes
	if strings.TrimSpace(fromNotes) != "" {
		if strings.TrimSpace(notes) != "" {
			notes += "\n\n"
		}
		notes += fromNotes
	}
	website := toWebsite
	if strings.TrimSpace(website) == "" {
		website = fromWebsite
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE postings SET company_id = ? WHERE company_id = ?`, to, from,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO company_aliases(company_id, alias, normalized_alias, created_at)
		 SELECT ?, alias, normalized_alias, created_at FROM company_aliases WHERE company_id = ?`,
		to, from,
	); err != nil {
		return err
	}
	now := dbTime(time.Now())
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO company_aliases(company_id, alias, normalized_alias, created_at)
		 VALUES(?, ?, ?, ?)`,
		to, fromName, fromNormalized, now,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE companies SET website = ?, notes = ?, updated_at = ? WHERE id = ?`,
		website, notes, now, to,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM companies WHERE id = ?`, from); err != nil {
		return err
	}
	return nil
}

// backfillCompanies links already-rated job postings to companies once after the
// version 2 migration.
func (s *Store) backfillCompanies(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, company FROM postings
		WHERE company_id IS NULL AND rating_status = 'done'
		  AND is_job_posting = 1 AND company <> ''`)
	if err != nil {
		return err
	}
	type pending struct {
		id      int64
		company string
	}
	var items []pending
	for rows.Next() {
		var item pending
		if err := rows.Scan(&item.id, &item.company); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range items {
		companyID, err := s.EnsureCompany(ctx, item.company)
		if err != nil {
			return err
		}
		if companyID == 0 {
			continue
		}
		if _, err := s.db.ExecContext(ctx,
			`UPDATE postings SET company_id = ? WHERE id = ?`, companyID, item.id,
		); err != nil {
			return err
		}
	}
	return nil
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

const postingColumns = `
	p.id, p.source_id, p.company_id, p.recruiter_id,
	COALESCE(r.name, ''), COALESCE(r.agency, ''),
	s.plugin, s.label, p.external_id, p.url, p.title,
	p.title_placeholder, p.manual_fields,
	p.company, p.role, p.location, p.workplace, p.salary, p.body, p.author,
	p.posted_at, p.links, p.hidden,
	p.rating_status, p.rating_attempts, p.rating_error, p.score,
	p.rating_summary, p.is_job_posting, p.rating_json, p.rating_raw,
	p.rating_model, p.rated_at, p.prompt_tokens, p.completion_tokens,
	p.cost_usd, p.tech_stack,
	p.ats_provider, p.ats_job_id, p.ats_url, p.ats_apply_url, p.ats_status,
	p.ats_title, p.ats_company, p.ats_location, p.ats_workplace, p.ats_salary,
	p.ats_description, p.ats_error, p.ats_checked_at, p.ats_details_json,
	p.created_at, p.updated_at`

type UpsertResult struct {
	NewIDs       []int64
	NewCount     int
	UpdatedCount int
}

// UpsertPostings inserts new postings and refreshes the source-owned fields of
// existing ones. It never resets a rating or a hidden posting.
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
					posted_at, links, rating_status, created_at, updated_at
				 ) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				sourceID, posting.ExternalID, posting.URL, posting.Title, posting.Company, posting.Role,
				posting.Body, posting.Author, dbTime(posting.PostedAt), links,
				domain.RatingPending, now, now,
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

// ListPostings returns the postings library, best match first.
func (s *Store) ListPostings(ctx context.Context, limit int) ([]domain.Posting, error) {
	if limit <= 0 {
		limit = 2000
	}
	return s.listPostings(ctx,
		`ORDER BY CASE WHEN p.score IS NULL THEN 1 ELSE 0 END,
		          p.score DESC, p.posted_at DESC
		 LIMIT ?`, limit)
}

func (s *Store) listPostings(ctx context.Context, tail string, args ...any) ([]domain.Posting, error) {
	query := `SELECT ` + postingColumns + `
		FROM postings p
		JOIN sources s ON s.id = p.source_id
		LEFT JOIN recruiters r ON r.id = p.recruiter_id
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
		 FROM postings p
		 JOIN sources s ON s.id = p.source_id
		 LEFT JOIN recruiters r ON r.id = p.recruiter_id
		 WHERE p.id = ?`, id)
	return scanPosting(row)
}

func scanPosting(row scanner) (domain.Posting, error) {
	var l domain.Posting
	ps := newPostingScan(&l)
	if err := row.Scan(ps.dest()...); err != nil {
		return domain.Posting{}, err
	}
	ps.finish()
	return l, nil
}

// postingScan holds the temporary scan targets for one posting row.
type postingScan struct {
	l                      *domain.Posting
	posted, rated, checked string
	created, updated       string
	links, tech            string
	hidden                 int
	titlePlaceholder       int
	manualFields           string
	score, isJob           sql.NullInt64
	companyID, recruiterID sql.NullInt64
}

func newPostingScan(l *domain.Posting) *postingScan { return &postingScan{l: l} }

func (ps *postingScan) dest() []any {
	l := ps.l
	return []any{
		&l.ID, &l.SourceID, &ps.companyID, &ps.recruiterID, &l.RecruiterName, &l.RecruiterAgency,
		&l.SourcePlugin, &l.SourceLabel, &l.ExternalID, &l.URL, &l.Title,
		&ps.titlePlaceholder, &ps.manualFields,
		&l.Company, &l.Role, &l.Location, &l.Workplace, &l.Salary, &l.Body, &l.Author,
		&ps.posted, &ps.links, &ps.hidden,
		&l.RatingStatus, &l.RatingAttempts, &l.RatingError, &ps.score,
		&l.RatingSummary, &ps.isJob, &l.RatingJSON, &l.RatingRaw,
		&l.RatingModel, &ps.rated, &l.PromptTokens, &l.CompletionTokens,
		&l.CostUSD, &ps.tech,
		&l.ATSProvider, &l.ATSJobID, &l.ATSURL, &l.ATSApplyURL, &l.ATSStatus,
		&l.ATSTitle, &l.ATSCompany, &l.ATSLocation, &l.ATSWorkplace, &l.ATSSalary,
		&l.ATSDescription, &l.ATSError, &ps.checked, &l.ATSDetailsJSON,
		&ps.created, &ps.updated,
	}
}

func (ps *postingScan) finish() {
	l := ps.l
	l.PostedAt = parseTime(ps.posted)
	l.ATSCheckedAt = parseTime(ps.checked)
	l.CompanyID = 0
	if ps.companyID.Valid {
		l.CompanyID = ps.companyID.Int64
	}
	l.RecruiterID = 0
	if ps.recruiterID.Valid {
		l.RecruiterID = ps.recruiterID.Int64
	}
	l.Links = unmarshalStrings(ps.links)
	l.TitlePlaceholder = ps.titlePlaceholder != 0
	l.ManualFields = unmarshalStrings(ps.manualFields)
	l.Hidden = ps.hidden != 0
	l.Score = scanInt(ps.score)
	l.IsJobPosting = scanBool(ps.isJob)
	l.RatedAt = parseTime(ps.rated)
	l.TechStack = unmarshalStrings(ps.tech)
	l.CreatedAt = parseTime(ps.created)
	l.UpdatedAt = parseTime(ps.updated)
}

// UpdatePosting saves the editable content of a posting. A blank company clears
// the company link. A changed URL discards the verified linked-job data, and a
// content change queues a fresh rating.
func (s *Store) UpdatePosting(ctx context.Context, id int64, in domain.PostingUpdate) (bool, error) {
	url := strings.TrimSpace(in.URL)
	title := strings.TrimSpace(in.Title)
	company := strings.TrimSpace(in.Company)
	role := strings.TrimSpace(in.Role)
	location := strings.TrimSpace(in.Location)
	workplace := strings.TrimSpace(in.Workplace)
	salary := strings.TrimSpace(in.Salary)
	body := strings.TrimSpace(in.Body)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var oldURL, oldTitle, oldCompany, oldRole, oldLocation, oldWorkplace, oldSalary, oldBody string
	var manualRaw string
	var titlePlaceholder int
	err = tx.QueryRowContext(ctx,
		`SELECT url, title, company, role, location, workplace, salary, body,
		        title_placeholder, manual_fields
		 FROM postings WHERE id = ?`, id,
	).Scan(&oldURL, &oldTitle, &oldCompany, &oldRole, &oldLocation, &oldWorkplace, &oldSalary, &oldBody,
		&titlePlaceholder, &manualRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("posting %d not found", id)
	}
	if err != nil {
		return false, err
	}

	manual := fieldSet(unmarshalStrings(manualRaw))
	for field, changed := range map[string]bool{
		"title":     title != oldTitle,
		"company":   company != oldCompany,
		"role":      role != oldRole,
		"location":  location != oldLocation,
		"workplace": workplace != oldWorkplace,
		"salary":    salary != oldSalary,
		"url":       url != oldURL,
	} {
		if changed {
			manual[field] = true
		}
	}
	if title != oldTitle {
		titlePlaceholder = 0
	}
	manualFields := marshalStrings(sortedFields(manual))

	companyID, err := ensureCompanyTx(ctx, tx, company)
	if err != nil {
		return false, err
	}
	var companyValue any
	if companyID > 0 {
		companyValue = companyID
	}

	now := dbTime(time.Now())
	if _, err := tx.ExecContext(ctx,
		`UPDATE postings SET url = ?, title = ?, title_placeholder = ?,
			company = ?, company_id = ?, role = ?, location = ?, workplace = ?,
			salary = ?, body = ?, manual_fields = ?, updated_at = ?
		 WHERE id = ?`,
		url, title, titlePlaceholder, company, companyValue, role, location, workplace,
		salary, body, manualFields, now, id,
	); err != nil {
		return false, err
	}

	urlChanged := url != oldURL
	if urlChanged {
		if _, err := tx.ExecContext(ctx,
			`UPDATE postings SET
				ats_provider = '', ats_job_id = '', ats_url = '', ats_apply_url = '',
				ats_status = '', ats_title = '', ats_company = '', ats_location = '',
				ats_workplace = '', ats_salary = '', ats_description = '',
				ats_error = '', ats_checked_at = '', ats_details_json = ''
			 WHERE id = ?`, id); err != nil {
			return false, err
		}
	}

	contentChanged := url != oldURL || title != oldTitle || company != oldCompany ||
		role != oldRole || location != oldLocation || workplace != oldWorkplace ||
		salary != oldSalary || body != oldBody
	if contentChanged {
		if _, err := tx.ExecContext(ctx,
			`UPDATE postings SET rating_status = ?, rating_attempts = 0,
				rating_error = '', updated_at = ?
			 WHERE id = ?`,
			domain.RatingPending, now, id,
		); err != nil {
			return false, err
		}
		if err := markPostingQuestionContextTx(ctx, tx, id, true, now); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return urlChanged, nil
}

func fieldSet(fields []string) map[string]bool {
	out := make(map[string]bool, len(fields))
	for _, field := range fields {
		if field = strings.TrimSpace(field); field != "" {
			out[field] = true
		}
	}
	return out
}

func sortedFields(fields map[string]bool) []string {
	out := make([]string, 0, len(fields))
	for field, ok := range fields {
		if ok {
			out = append(out, field)
		}
	}
	sort.Strings(out)
	return out
}

// SetPostingHidden hides or restores a posting in the library.
func (s *Store) SetPostingHidden(ctx context.Context, id int64, hidden bool) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE postings SET hidden = ?, updated_at = ? WHERE id = ?`,
		boolInt(hidden), dbTime(time.Now()), id,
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

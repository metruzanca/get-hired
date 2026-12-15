package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

func normalizeRecruiterName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func normalizeRecruiterAgency(agency string) string {
	return normalizeCompanyName(agency)
}

const recruiterSelect = `
	SELECT r.id, r.name, r.agency, r.email, r.phone, r.url, r.notes,
	       r.created_at, r.updated_at,
	       COUNT(DISTINCT l.id),
	       COALESCE(SUM(CASE WHEN a.stage IN ('applied','interviewing','offer') THEN 1 ELSE 0 END), 0),
	       COALESCE(MIN(NULLIF(l.posted_at, '')), ''),
	       COALESCE(MAX(NULLIF(l.posted_at, '')), ''),
	       (SELECT COUNT(*) FROM recruiter_interactions i WHERE i.recruiter_id = r.id),
	       COALESCE((SELECT MAX(i.occurred_at) FROM recruiter_interactions i WHERE i.recruiter_id = r.id), '')
	FROM recruiters r
	LEFT JOIN postings l ON l.recruiter_id = r.id
	LEFT JOIN applications a ON a.posting_id = l.id`

// CreateRecruiter adds a recruiter or returns the existing one with the same
// name and agency.
func (s *Store) CreateRecruiter(ctx context.Context, in domain.RecruiterInput) (domain.CreateRecruiterResult, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.CreateRecruiterResult{}, fmt.Errorf("recruiter name is empty")
	}
	agency := strings.TrimSpace(in.Agency)
	normalizedName := normalizeRecruiterName(name)
	normalizedAgency := normalizeRecruiterAgency(agency)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.CreateRecruiterResult{}, err
	}
	defer tx.Rollback()

	var id int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM recruiters WHERE normalized_name = ? AND normalized_agency = ?`,
		normalizedName, normalizedAgency,
	).Scan(&id)
	if err == nil {
		return domain.CreateRecruiterResult{ID: id, Created: false}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.CreateRecruiterResult{}, err
	}

	now := dbTime(time.Now())
	res, err := tx.ExecContext(ctx,
		`INSERT INTO recruiters(
			name, normalized_name, normalized_agency, agency, email, phone, url, notes,
			created_at, updated_at
		 ) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		name, normalizedName, normalizedAgency, agency,
		strings.TrimSpace(in.Email), strings.TrimSpace(in.Phone),
		strings.TrimSpace(in.URL), strings.TrimSpace(in.Notes), now, now,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			if scanErr := tx.QueryRowContext(ctx,
				`SELECT id FROM recruiters WHERE normalized_name = ? AND normalized_agency = ?`,
				normalizedName, normalizedAgency,
			).Scan(&id); scanErr == nil {
				return domain.CreateRecruiterResult{ID: id, Created: false}, nil
			}
		}
		return domain.CreateRecruiterResult{}, err
	}
	id, err = res.LastInsertId()
	if err != nil {
		return domain.CreateRecruiterResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.CreateRecruiterResult{}, err
	}
	return domain.CreateRecruiterResult{ID: id, Created: true}, nil
}

// SaveRecruiter updates a recruiter's profile. Renaming into an existing
// name and agency pair is rejected rather than merged.
func (s *Store) SaveRecruiter(ctx context.Context, id int64, in domain.RecruiterInput) error {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return fmt.Errorf("recruiter name is empty")
	}
	agency := strings.TrimSpace(in.Agency)
	res, err := s.db.ExecContext(ctx,
		`UPDATE recruiters SET
			name = ?, normalized_name = ?, normalized_agency = ?, agency = ?,
			email = ?, phone = ?, url = ?, notes = ?, updated_at = ?
		 WHERE id = ?`,
		name, normalizeRecruiterName(name), normalizeRecruiterAgency(agency), agency,
		strings.TrimSpace(in.Email), strings.TrimSpace(in.Phone),
		strings.TrimSpace(in.URL), strings.TrimSpace(in.Notes),
		dbTime(time.Now()), id,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return fmt.Errorf("another recruiter already has that name and agency")
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("recruiter %d not found", id)
	}
	return nil
}

func (s *Store) DeleteRecruiter(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM recruiters WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("recruiter %d not found", id)
	}
	return nil
}

func (s *Store) ListRecruiters(ctx context.Context) ([]domain.Recruiter, error) {
	rows, err := s.db.QueryContext(ctx, recruiterSelect+`
		GROUP BY r.id
		ORDER BY r.name COLLATE NOCASE, r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Recruiter
	for rows.Next() {
		recruiter, err := scanRecruiter(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, recruiter)
	}
	return out, rows.Err()
}

func (s *Store) GetRecruiter(ctx context.Context, id int64) (domain.RecruiterDetail, error) {
	row := s.db.QueryRowContext(ctx, recruiterSelect+`
		WHERE r.id = ?
		GROUP BY r.id`, id)
	recruiter, err := scanRecruiter(row)
	if err != nil {
		return domain.RecruiterDetail{}, err
	}
	postings, err := s.recruiterPostings(ctx, id)
	if err != nil {
		return domain.RecruiterDetail{}, err
	}
	interactions, err := s.ListRecruiterInteractions(ctx, id)
	if err != nil {
		return domain.RecruiterDetail{}, err
	}
	brief, err := s.GetRecruiterBrief(ctx, id)
	if err != nil {
		return domain.RecruiterDetail{}, err
	}
	return domain.RecruiterDetail{
		Recruiter: recruiter, Postings: postings,
		Interactions: interactions, Brief: brief,
	}, nil
}

func (s *Store) recruiterPostings(ctx context.Context, id int64) ([]domain.RecruiterPosting, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT l.id, COALESCE(a.id, 0), l.title, l.company, l.role,
		        COALESCE(a.stage, ''), COALESCE(a.outcome, ''),
		        s.plugin, s.label, l.posted_at, l.score, l.rating_status, l.url
		 FROM postings l JOIN sources s ON s.id = l.source_id
		 LEFT JOIN applications a ON a.id = (
		   SELECT id FROM applications WHERE posting_id = l.id
		   ORDER BY CASE WHEN stage <> 'closed' THEN 0 ELSE 1 END, id DESC LIMIT 1
		 )
		 WHERE l.recruiter_id = ?
		 ORDER BY l.posted_at DESC, l.id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RecruiterPosting
	for rows.Next() {
		var posting domain.RecruiterPosting
		var posted string
		var score sql.NullInt64
		if err := rows.Scan(
			&posting.PostingID, &posting.ApplicationID, &posting.Title, &posting.Company, &posting.Role,
			&posting.ApplicationStage, &posting.Outcome,
			&posting.SourcePlugin, &posting.SourceLabel, &posted, &score,
			&posting.RatingStatus, &posting.URL,
		); err != nil {
			return nil, err
		}
		posting.PostedAt = parseTime(posted)
		posting.Score = scanInt(score)
		out = append(out, posting)
	}
	return out, rows.Err()
}

func scanRecruiter(row scanner) (domain.Recruiter, error) {
	var r domain.Recruiter
	var created, updated, firstSeen, lastSeen, lastInteraction string
	err := row.Scan(
		&r.ID, &r.Name, &r.Agency, &r.Email, &r.Phone, &r.URL, &r.Notes,
		&created, &updated, &r.PostingCount, &r.OpenCount, &firstSeen, &lastSeen,
		&r.InteractionCount, &lastInteraction,
	)
	if err != nil {
		return domain.Recruiter{}, err
	}
	r.CreatedAt = parseTime(created)
	r.UpdatedAt = parseTime(updated)
	r.FirstSeen = parseTime(firstSeen)
	r.LastSeen = parseTime(lastSeen)
	r.LastInteractionAt = parseTime(lastInteraction)
	return r, nil
}

// SetPostingRecruiter assigns or clears the recruiter on a posting.
func (s *Store) SetPostingRecruiter(ctx context.Context, postingID, recruiterID int64) error {
	if recruiterID > 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx,
			`SELECT 1 FROM recruiters WHERE id = ?`, recruiterID,
		).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("recruiter %d not found", recruiterID)
		} else if err != nil {
			return err
		}
	}
	var value any
	if recruiterID > 0 {
		value = recruiterID
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE postings SET recruiter_id = ?, updated_at = ? WHERE id = ?`,
		value, dbTime(time.Now()), postingID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("posting %d not found", postingID)
	}
	return nil
}

// ensureManualSource returns the source row that owns hand-entered postings.
// It is disabled, so sync never tries to run it as a plugin source.
func (s *Store) ensureManualSource(ctx context.Context) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM sources WHERE plugin = ?`, domain.ManualPlugin,
	).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	now := dbTime(time.Now())
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO sources(plugin, url, label, enabled, created_at, updated_at)
		 VALUES(?, ?, ?, 0, ?, ?)`,
		domain.ManualPlugin, domain.ManualSourceURL, domain.ManualSourceLabel, now, now,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			if scanErr := s.db.QueryRowContext(ctx,
				`SELECT id FROM sources WHERE plugin = ?`, domain.ManualPlugin,
			).Scan(&id); scanErr == nil {
				return id, nil
			}
		}
		return 0, err
	}
	return res.LastInsertId()
}

// CreateManualPosting inserts a hand-entered posting.
func (s *Store) CreateManualPosting(ctx context.Context, in domain.ManualPostingInput) (int64, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return 0, fmt.Errorf("posting title is empty")
	}
	if in.RecruiterID > 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx,
			`SELECT 1 FROM recruiters WHERE id = ?`, in.RecruiterID,
		).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("recruiter %d not found", in.RecruiterID)
		} else if err != nil {
			return 0, err
		}
	}
	sourceID, err := s.ensureManualSource(ctx)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	postedAt := in.PostedAt
	if postedAt.IsZero() {
		postedAt = now
	}
	company := strings.TrimSpace(in.Company)
	externalID := strings.TrimSpace(in.ExternalID)
	if externalID == "" {
		externalID = manualExternalID()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	ratingStatus := strings.TrimSpace(in.RatingStatus)
	if ratingStatus == "" {
		ratingStatus = domain.RatingPending
	}
	companyID, err := ensureCompanyTx(ctx, tx, company)
	if err != nil {
		return 0, err
	}
	var companyValue any
	if companyID > 0 {
		companyValue = companyID
	}
	var recruiterValue any
	if in.RecruiterID > 0 {
		recruiterValue = in.RecruiterID
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO postings(
			source_id, external_id, url, title, title_placeholder, company, company_id, role,
			location, workplace, salary, body, author, posted_at, links,
			rating_status, recruiter_id, created_at, updated_at
		 ) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', ?, ?, ?, ?)`,
		sourceID, externalID, strings.TrimSpace(in.URL), title, boolInt(in.TitlePlaceholder), company, companyValue,
		strings.TrimSpace(in.Role), strings.TrimSpace(in.Location),
		strings.TrimSpace(in.Workplace), strings.TrimSpace(in.Salary),
		strings.TrimSpace(in.Body), strings.TrimSpace(in.Author), dbTime(postedAt),
		ratingStatus, recruiterValue,
		dbTime(now), dbTime(now),
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			var existingID int64
			if scanErr := tx.QueryRowContext(ctx,
				`SELECT id FROM postings WHERE source_id = ? AND external_id = ?`,
				sourceID, externalID,
			).Scan(&existingID); scanErr == nil {
				return existingID, nil
			}
		}
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// FindManualPostingByExternalID returns the hand-entered posting with this
// external ID. It lets repeated pastes reuse the existing posting.
func (s *Store) FindManualPostingByExternalID(ctx context.Context, externalID string) (int64, bool, error) {
	externalID = strings.TrimSpace(externalID)
	if externalID == "" {
		return 0, false, nil
	}
	var id int64
	err := s.db.QueryRowContext(ctx,
		`SELECT p.id FROM postings p
		 JOIN sources s ON s.id = p.source_id
		 WHERE s.plugin = ? AND p.external_id = ?`,
		domain.ManualPlugin, externalID,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

func manualExternalID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return "manual-" + hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("manual-%d", time.Now().UnixNano())
}

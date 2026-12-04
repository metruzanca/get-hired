package ats

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/metruzanca/get-hired/internal/domain"
	"golang.org/x/net/html"
)

type greenhouseJob struct {
	ID                  int64  `json:"id"`
	Title               string `json:"title"`
	AbsoluteURL         string `json:"absolute_url"`
	UpdatedAt           string `json:"updated_at"`
	RequisitionID       string `json:"requisition_id"`
	CompanyName         string `json:"company_name"`
	ApplicationDeadline string `json:"application_deadline"`
	Content             string `json:"content"`
	Location            struct {
		Name string `json:"name"`
	} `json:"location"`
	Metadata []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"metadata"`
	PayInputRanges []struct {
		MinCents     int64  `json:"min_cents"`
		MaxCents     int64  `json:"max_cents"`
		CurrencyType string `json:"currency_type"`
		Title        string `json:"title"`
		Blurb        string `json:"blurb"`
	} `json:"pay_input_ranges"`
	Departments []struct {
		Name string `json:"name"`
	} `json:"departments"`
	Offices []struct {
		Name string `json:"name"`
	} `json:"offices"`
}

var (
	ghEmbedTokenPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(?:boards|job-boards)\.greenhouse\.io/embed/job_app\?for=([a-z0-9_-]+)`),
		regexp.MustCompile(`(?i)(?:boards|job-boards)\.greenhouse\.io/embed/job_board\?for=([a-z0-9_-]+)`),
		regexp.MustCompile(`(?i)greenhouse\.io/embed/job_app\?for=([a-z0-9_-]+)`),
		regexp.MustCompile(`(?i)data-board-token=["']([a-z0-9_-]+)["']`),
		regexp.MustCompile(`(?i)"boardToken"\s*:\s*"([a-z0-9_-]+)"`),
	}
	ghAPIJobPattern = regexp.MustCompile(`(?i)boards-api\.greenhouse\.io/v1/boards/([a-z0-9_-]+)/jobs/(\d+)`)
	ghJIDPattern    = regexp.MustCompile(`(?i)(?:gh_jid|token)=(\d+)`)
)

func (c *Checker) checkGreenhouse(ctx context.Context, ref Ref) (domain.ATSPosting, error) {
	base := postingBase(ref)
	if ref.Board == "" {
		resolved, err := c.resolveGreenhouseBoard(ctx, ref)
		if err != nil {
			return base, err
		}
		ref = resolved
		base = postingBase(ref)
	}
	endpoint := fmt.Sprintf("https://boards-api.greenhouse.io/v1/boards/%s/jobs/%s?pay_transparency=true",
		url.PathEscape(ref.Board), url.PathEscape(ref.JobID))
	body, status, err := c.fetcher.Get(ctx, endpoint)
	if err != nil {
		return base, err
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		base.Status = domain.ATSClosed
		return base, nil
	}
	if status != http.StatusOK {
		return base, fmt.Errorf("greenhouse job %s/%s returned status %d", ref.Board, ref.JobID, status)
	}
	var job greenhouseJob
	if err := json.Unmarshal(body, &job); err != nil {
		return base, fmt.Errorf("decode greenhouse job %s/%s: %w", ref.Board, ref.JobID, err)
	}
	return greenhousePosting(ref, job), nil
}

func (c *Checker) resolveGreenhouseBoard(ctx context.Context, ref Ref) (Ref, error) {
	body, status, err := c.fetcher.Get(ctx, ref.URL)
	if err != nil {
		return ref, err
	}
	if status != http.StatusOK {
		return ref, fmt.Errorf("greenhouse embed page returned status %d", status)
	}
	text := string(body)
	for _, pattern := range ghEmbedTokenPatterns {
		if m := pattern.FindStringSubmatch(text); m != nil {
			ref.Board = m[1]
			break
		}
	}
	if m := ghAPIJobPattern.FindStringSubmatch(text); m != nil {
		if ref.Board == "" {
			ref.Board = m[1]
		}
		if ref.JobID == "" {
			ref.JobID = m[2]
		}
	}
	if ref.Board == "" {
		return ref, fmt.Errorf("could not find a greenhouse board token on %s", ref.URL)
	}
	if ref.JobID == "" {
		if m := ghJIDPattern.FindStringSubmatch(text); m != nil {
			ref.JobID = m[1]
		}
	}
	if ref.JobID == "" {
		return ref, fmt.Errorf("could not find a greenhouse job id on %s", ref.URL)
	}
	ref.URL = fmt.Sprintf("https://job-boards.greenhouse.io/%s/jobs/%s", ref.Board, ref.JobID)
	ref.ApplyURL = ref.URL
	return ref, nil
}

func greenhousePosting(ref Ref, job greenhouseJob) domain.ATSPosting {
	page := strings.TrimSpace(job.AbsoluteURL)
	if page == "" {
		page = fmt.Sprintf("https://job-boards.greenhouse.io/%s/jobs/%s", ref.Board, ref.JobID)
	}
	workplace := ""
	for _, meta := range job.Metadata {
		if strings.EqualFold(strings.TrimSpace(meta.Name), "location type") {
			workplace = normalizeWorkplace(meta.Value)
			break
		}
	}
	if workplace == "" {
		workplace = firstNonEmpty(normalizeWorkplace(job.Location.Name), workplaceFromText(job.Location.Name))
	}
	departments := make([]string, 0, len(job.Departments))
	for _, d := range job.Departments {
		departments = append(departments, d.Name)
	}
	offices := make([]string, 0, len(job.Offices))
	for _, o := range job.Offices {
		offices = append(offices, o.Name)
	}
	details := map[string]any{
		"id":                   job.ID,
		"updated_at":           job.UpdatedAt,
		"requisition_id":       job.RequisitionID,
		"application_deadline": job.ApplicationDeadline,
		"metadata":             job.Metadata,
		"pay_ranges":           job.PayInputRanges,
		"departments":          departments,
		"offices":              offices,
	}
	detailsJSON, _ := json.Marshal(details)
	status := domain.ATSOpen
	if deadlinePassed(job.ApplicationDeadline) {
		status = domain.ATSClosed
	}
	return domain.ATSPosting{
		Provider:    domain.ATSGreenhouse,
		JobID:       firstNonEmpty(fmt.Sprintf("%d", job.ID), ref.JobID),
		URL:         page,
		ApplyURL:    page,
		Status:      status,
		Title:       strings.TrimSpace(job.Title),
		Company:     strings.TrimSpace(job.CompanyName),
		Location:    strings.TrimSpace(job.Location.Name),
		Workplace:   workplace,
		Salary:      greenhouseSalary(job.PayInputRanges),
		Description: htmlToText(html.UnescapeString(job.Content)),
		DetailsJSON: string(detailsJSON),
	}
}

func greenhouseSalary(ranges []struct {
	MinCents     int64  `json:"min_cents"`
	MaxCents     int64  `json:"max_cents"`
	CurrencyType string `json:"currency_type"`
	Title        string `json:"title"`
	Blurb        string `json:"blurb"`
}) string {
	out := make([]string, 0, len(ranges))
	for _, r := range ranges {
		if r.MinCents == 0 && r.MaxCents == 0 {
			continue
		}
		symbol := currencySymbol(r.CurrencyType)
		switch {
		case r.MinCents > 0 && r.MaxCents > 0:
			out = append(out, fmt.Sprintf("%s%s - %s%s", symbol, money(r.MinCents), symbol, money(r.MaxCents)))
		case r.MaxCents > 0:
			out = append(out, fmt.Sprintf("up to %s%s", symbol, money(r.MaxCents)))
		default:
			out = append(out, fmt.Sprintf("from %s%s", symbol, money(r.MinCents)))
		}
	}
	return strings.Join(out, "; ")
}

func currencySymbol(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "USD":
		return "$"
	case "EUR":
		return "€"
	case "GBP":
		return "£"
	case "CAD":
		return "CA$"
	case "AUD":
		return "A$"
	case "":
		return ""
	default:
		return code + " "
	}
}

func money(cents int64) string {
	return fmt.Sprintf("%d", cents/100)
}

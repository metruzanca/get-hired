package ats

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

const ashbyBoardCacheTTL = 10 * time.Minute

type ashbyBoardResponse struct {
	Jobs []ashbyJob `json:"jobs"`
}

type ashbyJob struct {
	ID                 string `json:"id"`
	Title              string `json:"title"`
	Department         string `json:"department"`
	Team               string `json:"team"`
	EmploymentType     string `json:"employmentType"`
	Location           string `json:"location"`
	SecondaryLocations []struct {
		Location string `json:"location"`
	} `json:"secondaryLocations"`
	IsListed            bool   `json:"isListed"`
	IsRemote            bool   `json:"isRemote"`
	WorkplaceType       string `json:"workplaceType"`
	DescriptionHTML     string `json:"descriptionHtml"`
	DescriptionPlain    string `json:"descriptionPlain"`
	PublishedAt         string `json:"publishedAt"`
	ApplicationDeadline string `json:"applicationDeadline"`
	JobURL              string `json:"jobUrl"`
	ApplyURL            string `json:"applyUrl"`
	Compensation        struct {
		CompensationTierSummary             string `json:"compensationTierSummary"`
		ScrapeableCompensationSalarySummary string `json:"scrapeableCompensationSalarySummary"`
	} `json:"compensation"`
}

type ashbyAppData struct {
	Organization struct {
		Name               string `json:"name"`
		HostedJobsPageSlug string `json:"hostedJobsPageSlug"`
	} `json:"organization"`
	Posting *struct {
		ID                                  string   `json:"id"`
		Title                               string   `json:"title"`
		DepartmentName                      string   `json:"departmentName"`
		LocationName                        string   `json:"locationName"`
		WorkplaceType                       string   `json:"workplaceType"`
		EmploymentType                      string   `json:"employmentType"`
		DescriptionHTML                     string   `json:"descriptionHtml"`
		IsListed                            bool     `json:"isListed"`
		ApplicationDeadline                 string   `json:"applicationDeadline"`
		CompensationTierSummary             string   `json:"compensationTierSummary"`
		ScrapeableCompensationSalarySummary string   `json:"scrapeableCompensationSalarySummary"`
		SecondaryLocationNames              []string `json:"secondaryLocationNames"`
	} `json:"posting"`
}

type ashbyCacheEntry struct {
	jobs    map[string]ashbyJob
	fetched time.Time
}

func (c *Checker) ashbyJobs(ctx context.Context, board string) (map[string]ashbyJob, error) {
	c.mu.Lock()
	entry, ok := c.ashbyBoards[board]
	c.mu.Unlock()
	if ok && time.Since(entry.fetched) < ashbyBoardCacheTTL {
		return entry.jobs, nil
	}
	endpoint := "https://api.ashbyhq.com/posting-api/job-board/" + url.PathEscape(board) + "?includeCompensation=true"
	body, status, err := c.fetcher.Get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		return nil, fmt.Errorf("ashby board %q was not found", board)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("ashby board %q returned status %d", board, status)
	}
	var parsed ashbyBoardResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode ashby board %q: %w", board, err)
	}
	jobs := make(map[string]ashbyJob, len(parsed.Jobs))
	for _, job := range parsed.Jobs {
		jobs[strings.ToLower(job.ID)] = job
	}
	c.mu.Lock()
	c.ashbyBoards[board] = ashbyCacheEntry{jobs: jobs, fetched: time.Now()}
	c.mu.Unlock()
	return jobs, nil
}

func (c *Checker) checkAshby(ctx context.Context, ref Ref) (domain.ATSPosting, error) {
	base := postingBase(ref)
	jobs, boardErr := c.ashbyJobs(ctx, ref.Board)
	if boardErr == nil {
		if job, ok := jobs[strings.ToLower(ref.JobID)]; ok {
			return ashbyBoardPosting(ref, job), nil
		}
	}
	body, status, pageErr := c.fetcher.Get(ctx, ref.URL)
	if pageErr != nil {
		if boardErr != nil {
			return base, boardErr
		}
		return base, pageErr
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		base.Status = domain.ATSClosed
		return base, nil
	}
	if status != http.StatusOK {
		if boardErr != nil {
			return base, boardErr
		}
		return base, fmt.Errorf("ashby job page returned status %d", status)
	}
	data, ok := parseAshbyAppData(body)
	if !ok || data.Posting == nil {
		if boardErr != nil {
			return base, boardErr
		}
		return base, fmt.Errorf("ashby job page did not contain posting data")
	}
	return ashbyPagePosting(ref, data), nil
}

func ashbyBoardPosting(ref Ref, job ashbyJob) domain.ATSPosting {
	apply := strings.TrimSpace(job.ApplyURL)
	if apply == "" {
		apply = "https://jobs.ashbyhq.com/" + url.PathEscape(ref.Board) + "/" + url.PathEscape(ref.JobID) + "/application"
	}
	page := strings.TrimSpace(job.JobURL)
	if page == "" {
		page = "https://jobs.ashbyhq.com/" + url.PathEscape(ref.Board) + "/" + url.PathEscape(ref.JobID)
	}
	status := domain.ATSOpen
	if deadlinePassed(job.ApplicationDeadline) {
		status = domain.ATSClosed
	}
	return domain.ATSPosting{
		Provider:    domain.ATSAshby,
		JobID:       ref.JobID,
		URL:         page,
		ApplyURL:    apply,
		Status:      status,
		Title:       strings.TrimSpace(job.Title),
		Location:    ashbyLocation(job.Location, job.SecondaryLocations),
		Workplace:   firstNonEmpty(normalizeWorkplace(job.WorkplaceType), workplaceFromText(job.Location)),
		Salary:      strings.TrimSpace(job.Compensation.CompensationTierSummary),
		Description: firstNonEmpty(strings.TrimSpace(job.DescriptionPlain), htmlToText(job.DescriptionHTML)),
		DetailsJSON: ashbyDetails(map[string]any{
			"id":                  job.ID,
			"department":          job.Department,
			"team":                job.Team,
			"employmentType":      job.EmploymentType,
			"publishedAt":         job.PublishedAt,
			"applicationDeadline": job.ApplicationDeadline,
			"isListed":            job.IsListed,
			"workplaceType":       job.WorkplaceType,
			"compensation":        job.Compensation,
		}),
	}
}

func ashbyPagePosting(ref Ref, data *ashbyAppData) domain.ATSPosting {
	p := data.Posting
	page := ref.URL
	if p.ID != "" {
		page = "https://jobs.ashbyhq.com/" + url.PathEscape(firstNonEmpty(data.Organization.HostedJobsPageSlug, ref.Board)) + "/" + url.PathEscape(p.ID)
	}
	apply := page + "/application"
	location := strings.TrimSpace(p.LocationName)
	if len(p.SecondaryLocationNames) > 0 {
		location = strings.TrimSpace(location + "; " + strings.Join(p.SecondaryLocationNames, "; "))
	}
	status := domain.ATSOpen
	if deadlinePassed(p.ApplicationDeadline) {
		status = domain.ATSClosed
	}
	return domain.ATSPosting{
		Provider:    domain.ATSAshby,
		JobID:       firstNonEmpty(p.ID, ref.JobID),
		URL:         page,
		ApplyURL:    apply,
		Status:      status,
		Title:       strings.TrimSpace(p.Title),
		Company:     strings.TrimSpace(data.Organization.Name),
		Location:    location,
		Workplace:   firstNonEmpty(normalizeWorkplace(p.WorkplaceType), workplaceFromText(location)),
		Salary:      strings.TrimSpace(p.CompensationTierSummary),
		Description: htmlToText(p.DescriptionHTML),
		DetailsJSON: ashbyDetails(map[string]any{
			"id":             p.ID,
			"department":     p.DepartmentName,
			"employmentType": p.EmploymentType,
			"isListed":       p.IsListed,
			"workplaceType":  p.WorkplaceType,
			"compensation":   p.CompensationTierSummary,
		}),
	}
}

func ashbyLocation(primary string, secondary []struct {
	Location string `json:"location"`
}) string {
	parts := []string{strings.TrimSpace(primary)}
	for _, place := range secondary {
		if place.Location != "" {
			parts = append(parts, place.Location)
		}
	}
	return strings.TrimSpace(strings.Join(nonEmpty(parts...), "; "))
}

func ashbyDetails(value map[string]any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(data)
}

func parseAshbyAppData(body []byte) (*ashbyAppData, bool) {
	raw, ok := jsonObjectAfter(string(body), "__appData")
	if !ok {
		return nil, false
	}
	var data ashbyAppData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, false
	}
	return &data, true
}

// jsonObjectAfter finds the first balanced JSON object after marker. It
// respects strings and escapes, so embedded scripts in strings do not end the
// object early.
func jsonObjectAfter(text, marker string) ([]byte, bool) {
	i := strings.Index(text, marker)
	if i < 0 {
		return nil, false
	}
	start := strings.Index(text[i:], "{")
	if start < 0 {
		return nil, false
	}
	start += i
	depth := 0
	inString := false
	escaped := false
	for j := start; j < len(text); j++ {
		ch := text[j]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			switch ch {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return []byte(text[start : j+1]), true
			}
		}
	}
	return nil, false
}

func postingBase(ref Ref) domain.ATSPosting {
	return domain.ATSPosting{
		Provider: ref.Provider,
		JobID:    ref.JobID,
		URL:      ref.URL,
		ApplyURL: ref.ApplyURL,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}

func normalizeWorkplace(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "remote":
		return "remote"
	case "hybrid", "flex":
		return "hybrid"
	case "onsite", "on-site", "on site", "office":
		return "onsite"
	default:
		return ""
	}
}

func workplaceFromText(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "remote"):
		return "remote"
	case strings.Contains(lower, "hybrid"):
		return "hybrid"
	case strings.Contains(lower, "on-site"), strings.Contains(lower, "onsite"), strings.Contains(lower, "in office"):
		return "onsite"
	default:
		return ""
	}
}

package ats

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/metruzanca/get-hired/internal/domain"
)

// Checker verifies posted jobs through public ATS APIs.
type Checker struct {
	fetcher *Fetcher

	mu          sync.Mutex
	ashbyBoards map[string]ashbyCacheEntry
}

func NewChecker(client *http.Client) *Checker {
	return &Checker{
		fetcher:     NewFetcher(client),
		ashbyBoards: map[string]ashbyCacheEntry{},
	}
}

// CheckPosting finds the first supported ATS link on a posting and checks it.
func (c *Checker) CheckPosting(ctx context.Context, posting domain.Posting) (domain.ATSPosting, error) {
	ref, ok := c.ResolvePosting(ctx, posting)
	if !ok {
		return domain.ATSPosting{}, ErrNoLink
	}
	return c.CheckRef(ctx, ref)
}

// CheckRef checks a known ATS job reference.
func (c *Checker) CheckRef(ctx context.Context, ref Ref) (domain.ATSPosting, error) {
	switch ref.Provider {
	case domain.ATSGreenhouse:
		return c.checkGreenhouse(ctx, ref)
	case domain.ATSAshby:
		return c.checkAshby(ctx, ref)
	case domain.ATSWorkday:
		return c.checkWorkday(ctx, ref)
	default:
		return postingBase(ref), fmt.Errorf("unsupported ATS %q", ref.Provider)
	}
}

// ResolvePosting scans a posting's links before its own URL. The post URL is often
// the discussion page, while the job is in one of the links.
func (c *Checker) ResolvePosting(ctx context.Context, posting domain.Posting) (Ref, bool) {
	candidates := make([]string, 0, len(posting.Links)+4)
	candidates = append(candidates, posting.Links...)
	candidates = append(candidates, posting.URL)
	candidates = append(candidates, urlsFromText(posting.Body)...)
	seen := map[string]bool{}
	embedded := make([]string, 0, 3)
	for _, raw := range candidates {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		if ref, ok := Detect(raw); ok && ref.JobID != "" {
			return ref, true
		}
		if looksJobLike(raw) {
			embedded = append(embedded, raw)
			if len(embedded) >= 3 {
				break
			}
		}
	}
	for _, raw := range embedded {
		if ref, ok := c.resolveEmbedded(ctx, raw); ok {
			return ref, true
		}
	}
	return Ref{}, false
}

var (
	ghEmbedTokenPattern = regexp.MustCompile(`(?i)(?:boards|job-boards)\.greenhouse\.io/embed/job_app\?for=([a-z0-9_-]+)`)
	ghEmbedBoardPattern = regexp.MustCompile(`(?i)(?:boards|job-boards)\.greenhouse\.io/embed/job_board\?for=([a-z0-9_-]+)`)
	ghBoardTokenPattern = regexp.MustCompile(`(?i)data-board-token=["']([a-z0-9_-]+)["']`)
	ghCanonicalPattern  = regexp.MustCompile(`(?i)https?://(?:job-boards|boards)\.greenhouse\.io/([a-z0-9_-]+)/jobs/(\d+)`)
	ghJIDAnyPattern     = regexp.MustCompile(`(?i)(?:gh_jid|token)=(\d+)`)
	ashbyAnyURLPattern  = regexp.MustCompile(`(?i)https?://jobs\.ashbyhq\.com/[a-z0-9_.-]+/[0-9a-f-]{20,}`)
	workdayAnyPattern   = regexp.MustCompile(`(?i)https?://[a-z0-9-]+\.(?:wd\d+\.myworkdayjobs\.com|myworkdaysite\.com)/[^"'\s<>\\]+`)
	bodyURLPattern      = regexp.MustCompile(`https?://[^\s<>"']+`)
)

func urlsFromText(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	matches := bodyURLPattern.FindAllString(text, 10)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, strings.TrimRight(match, ").,;"))
	}
	return out
}

func (c *Checker) resolveEmbedded(ctx context.Context, raw string) (Ref, bool) {
	body, status, err := c.fetcher.Get(ctx, raw)
	if err != nil || status != http.StatusOK {
		return Ref{}, false
	}
	text := string(body)

	if m := ghCanonicalPattern.FindStringSubmatch(text); m != nil {
		page := "https://job-boards.greenhouse.io/" + m[1] + "/jobs/" + m[2]
		return Ref{Provider: domain.ATSGreenhouse, Board: m[1], JobID: m[2], URL: page, ApplyURL: page}, true
	}

	for _, pattern := range []*regexp.Regexp{ghEmbedTokenPattern, ghEmbedBoardPattern, ghBoardTokenPattern} {
		if m := pattern.FindStringSubmatch(text); m != nil {
			board := m[1]
			id := ""
			if parsed, ok := Detect(raw); ok && parsed.Provider == domain.ATSGreenhouse {
				id = parsed.JobID
			}
			if id == "" {
				if m := ghJIDAnyPattern.FindStringSubmatch(text); m != nil {
					id = m[1]
				}
			}
			if id != "" {
				page := fmt.Sprintf("https://job-boards.greenhouse.io/%s/jobs/%s", board, id)
				return Ref{Provider: domain.ATSGreenhouse, Board: board, JobID: id, URL: page, ApplyURL: page}, true
			}
		}
	}

	if data, ok := parseAshbyAppData(body); ok && data.Posting != nil && data.Posting.ID != "" {
		board := firstNonEmpty(data.Organization.HostedJobsPageSlug, "")
		if board != "" {
			return Ref{
				Provider: domain.ATSAshby,
				Board:    board,
				JobID:    data.Posting.ID,
				URL:      "https://jobs.ashbyhq.com/" + board + "/" + data.Posting.ID,
				ApplyURL: "https://jobs.ashbyhq.com/" + board + "/" + data.Posting.ID + "/application",
			}, true
		}
	}

	if m := ashbyAnyURLPattern.FindString(text); m != "" {
		if ref, ok := Detect(m); ok {
			return ref, true
		}
	}
	if m := workdayAnyPattern.FindString(text); m != "" {
		decoded := strings.ReplaceAll(m, `\/`, `/`)
		if ref, ok := Detect(decoded); ok {
			return ref, true
		}
	}
	return Ref{}, false
}

func looksJobLike(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	skip := []string{
		"news.ycombinator.com", "reddit.com", "old.reddit.com", "linkedin.com",
		"www.linkedin.com", "twitter.com", "x.com", "youtube.com", "youtu.be",
		"github.com", "medium.com", "wikipedia.org", "google.com",
	}
	for _, s := range skip {
		if host == s || strings.HasSuffix(host, "."+s) {
			return false
		}
	}
	probe := strings.ToLower(u.Hostname() + u.Path + "?" + u.RawQuery)
	for _, token := range []string{"job", "career", "apply", "position", "opening", "gh_jid", "vacanc"} {
		if strings.Contains(probe, token) {
			return true
		}
	}
	return false
}

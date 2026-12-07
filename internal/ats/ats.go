// Package ats verifies and enriches jobs linked from postings. It knows the
// public read APIs of Ashby, Greenhouse, and Workday. Applying lives in a
// separate package because it needs a browser session.
package ats

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

// ErrNoLink means no supported ATS link was found on the posting.
var ErrNoLink = errors.New("no supported ATS link on this posting")

// Ref identifies one job on one ATS.
type Ref struct {
	Provider     string
	JobID        string
	Board        string // Greenhouse board token, Ashby job board slug, Workday site
	Tenant       string // Workday tenant
	Host         string // Workday host
	ExternalPath string // Workday path used by the CXS detail endpoint
	URL          string // human job URL
	ApplyURL     string // human application URL when known
}

var (
	greenhouseJobPath = regexp.MustCompile(`^/(?:v1/boards/)?([^/]+)/jobs/(\d+)(?:/.*)?$`)
	greenhouseToken   = regexp.MustCompile(`(?i)(?:for|board)[=/]([a-z0-9_-]+)`)
	localeSegment     = regexp.MustCompile(`^[a-z]{2}(?:-[A-Z]{2})?$`)
)

// Detect recognizes a direct ATS URL. It also recognizes a Greenhouse
// embedded job (?gh_jid=) on a company domain; the board token is resolved
// later from the page.
func Detect(raw string) (Ref, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Ref{}, false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return Ref{}, false
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case isGreenhouseHost(host):
		return detectGreenhouse(u)
	case host == "jobs.ashbyhq.com" || strings.HasSuffix(host, ".ashbyhq.com"):
		return detectAshby(u)
	case strings.HasSuffix(host, ".myworkdayjobs.com"), strings.HasSuffix(host, ".myworkdaysite.com"):
		return detectWorkday(u)
	}
	if id := strings.TrimSpace(u.Query().Get("gh_jid")); id != "" {
		ref := Ref{
			Provider: domain.ATSGreenhouse,
			JobID:    id,
			URL:      raw,
			ApplyURL: raw,
		}
		if board := strings.TrimSpace(u.Query().Get("for")); board != "" {
			ref.Board = board
		}
		return ref, true
	}
	return Ref{}, false
}

func isGreenhouseHost(host string) bool {
	switch host {
	case "boards.greenhouse.io", "job-boards.greenhouse.io", "boards-api.greenhouse.io", "app.greenhouse.io":
		return true
	}
	return false
}

func detectGreenhouse(u *url.URL) (Ref, bool) {
	path := strings.TrimSuffix(u.Path, "/")
	if m := greenhouseJobPath.FindStringSubmatch(path); m != nil {
		return Ref{
			Provider: domain.ATSGreenhouse,
			Board:    m[1],
			JobID:    m[2],
			URL:      u.String(),
			ApplyURL: u.String(),
		}, true
	}
	// Embedded application URL: /embed/job_app?for=token&token=123
	if strings.Contains(path, "/embed/") {
		values := u.Query()
		board := strings.TrimSpace(values.Get("for"))
		id := strings.TrimSpace(values.Get("token"))
		if id == "" {
			id = strings.TrimSpace(values.Get("gh_jid"))
		}
		if board != "" && id != "" {
			return Ref{
				Provider: domain.ATSGreenhouse,
				Board:    board,
				JobID:    id,
				URL:      u.String(),
				ApplyURL: u.String(),
			}, true
		}
	}
	// A board URL without a job is not a posting.
	return Ref{}, false
}

func detectAshby(u *url.URL) (Ref, bool) {
	parts := splitPath(u.Path)
	if len(parts) < 2 {
		return Ref{}, false
	}
	board := parts[0]
	id := parts[1]
	if board == "" || id == "" || strings.EqualFold(id, "application") {
		return Ref{}, false
	}
	base := *u
	base.RawQuery = ""
	base.Fragment = ""
	base.Path = "/" + board + "/" + id
	apply := base.String() + "/application"
	return Ref{
		Provider: domain.ATSAshby,
		Board:    board,
		JobID:    id,
		URL:      base.String(),
		ApplyURL: apply,
	}, true
}

func detectWorkday(u *url.URL) (Ref, bool) {
	host := strings.ToLower(u.Hostname())
	parts := splitPath(u.Path)
	if len(parts) == 0 {
		return Ref{}, false
	}

	var tenant, site string
	if strings.HasSuffix(host, ".myworkdaysite.com") {
		// /{locale}/recruiting/{tenant}/{site}/job/...
		i := 0
		for i < len(parts) && localeSegment.MatchString(parts[i]) {
			i++
		}
		if i >= len(parts) || !strings.EqualFold(parts[i], "recruiting") {
			return Ref{}, false
		}
		if i+2 >= len(parts) {
			return Ref{}, false
		}
		tenant = parts[i+1]
		site = parts[i+2]
		parts = parts[i+3:]
	} else {
		labels := strings.Split(host, ".")
		if len(labels) < 3 || !strings.HasPrefix(labels[1], "wd") {
			return Ref{}, false
		}
		tenant = labels[0]
		i := 0
		for i < len(parts) && localeSegment.MatchString(parts[i]) {
			i++
		}
		if i >= len(parts) {
			return Ref{}, false
		}
		site = parts[i]
		parts = parts[i+1:]
	}
	if tenant == "" || site == "" {
		return Ref{}, false
	}

	jobIndex := -1
	for i, part := range parts {
		if strings.EqualFold(part, "job") || strings.EqualFold(part, "details") {
			jobIndex = i
			break
		}
	}
	if jobIndex < 0 || jobIndex+1 >= len(parts) {
		return Ref{}, false
	}
	external := "/" + strings.Join(parts[jobIndex:], "/")
	external = strings.TrimSuffix(external, "/apply")
	external = strings.TrimSuffix(external, "/")
	// The CXS detail endpoint uses the /job/ form, not /details/.
	if strings.HasPrefix(external, "/details/") {
		external = "/job/" + strings.TrimPrefix(external, "/details/")
	}
	jobID := external
	if i := strings.LastIndex(jobID, "/"); i >= 0 {
		jobID = jobID[i+1:]
	}
	if i := strings.LastIndex(jobID, "_"); i >= 0 && i+1 < len(jobID) {
		jobID = jobID[i+1:]
	}
	base := *u
	base.RawQuery = ""
	base.Fragment = ""
	page := strings.TrimSuffix(base.String(), "/")
	apply := page
	if !strings.HasSuffix(apply, "/apply") {
		apply += "/apply"
	}
	return Ref{
		Provider:     domain.ATSWorkday,
		JobID:        jobID,
		Board:        site,
		Tenant:       tenant,
		Host:         host,
		ExternalPath: external,
		URL:          page,
		ApplyURL:     apply,
	}, true
}

func splitPath(path string) []string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func deadlinePassed(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006-01-02T15:04:05.000Z07:00"} {
		if when, err := time.Parse(layout, raw); err == nil {
			return when.Before(time.Now())
		}
	}
	return false
}

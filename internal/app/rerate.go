package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/store"
)

// RerateQuery is the UI and MCP filter for a filtered re-rate. Dates are
// inclusive YYYY-MM-DD strings; an empty date is unbounded.
type RerateQuery struct {
	Source          string
	PostedFrom      string
	PostedTo        string
	OnlyJobPostings bool
	IncludeHidden   bool
}

// RerateSample is one posting shown in a re-rate preview.
type RerateSample struct {
	ID           int64
	Title        string
	Company      string
	Role         string
	Source       string
	PostedAt     time.Time
	RatingStatus string
}

// ReratePreview describes what a filtered re-rate would do.
type ReratePreview struct {
	Total     int
	WillQueue int
	Pending   int
	Running   int
	Sample    []RerateSample
}

// SourceChoice is one option in the source filter.
type SourceChoice struct {
	ID    string
	Label string
}

// DefaultRerateQuery selects Hacker News job postings from the start of the
// current month.
func DefaultRerateQuery(now time.Time) RerateQuery {
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return RerateQuery{
		Source:          "hn-whoishiring",
		PostedFrom:      first.Format("2006-01-02"),
		OnlyJobPostings: true,
	}
}

// ParsePostedDateRange validates inclusive date strings and returns a half-open
// UTC range [from, toExclusive). Empty strings are unbounded.
func ParsePostedDateRange(from, to string) (time.Time, time.Time, error) {
	var start, end time.Time
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from != "" {
		t, err := time.ParseInLocation("2006-01-02", from, time.Local)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("posted_from must be a date in YYYY-MM-DD format")
		}
		start = t
	}
	if to != "" {
		t, err := time.ParseInLocation("2006-01-02", to, time.Local)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("posted_to must be a date in YYYY-MM-DD format")
		}
		end = t.AddDate(0, 0, 1)
	}
	if !start.IsZero() && !end.IsZero() && !start.Before(end) {
		return time.Time{}, time.Time{}, fmt.Errorf("posted_to must be on or after posted_from")
	}
	if !start.IsZero() {
		start = start.UTC()
	}
	if !end.IsZero() {
		end = end.UTC()
	}
	return start, end, nil
}

func rerateFilterFromQuery(q RerateQuery) (store.RerateFilter, error) {
	from, to, err := ParsePostedDateRange(q.PostedFrom, q.PostedTo)
	if err != nil {
		return store.RerateFilter{}, err
	}
	return store.RerateFilter{
		SourcePlugin:    strings.TrimSpace(q.Source),
		PostedFrom:      from,
		PostedTo:        to,
		OnlyJobPostings: q.OnlyJobPostings,
		IncludeHidden:   q.IncludeHidden,
	}, nil
}

// PreviewRerate counts the postings that match and shows a small sample of
// the ones that would be queued.
func (a *App) PreviewRerate(ctx context.Context, q RerateQuery) (ReratePreview, error) {
	filter, err := rerateFilterFromQuery(q)
	if err != nil {
		return ReratePreview{}, err
	}
	counts, err := a.Store.CountRerate(ctx, filter)
	if err != nil {
		return ReratePreview{}, err
	}
	samples, err := a.Store.SampleRerate(ctx, filter, 5)
	if err != nil {
		return ReratePreview{}, err
	}
	out := ReratePreview{
		Total: counts.Total, WillQueue: counts.WillQueue,
		Pending: counts.Pending, Running: counts.Running,
		Sample: make([]RerateSample, 0, len(samples)),
	}
	for _, sample := range samples {
		out.Sample = append(out.Sample, RerateSample{
			ID: sample.ID, Title: sample.Title, Company: sample.Company,
			Role: sample.Role, Source: sample.Source, PostedAt: sample.PostedAt,
			RatingStatus: sample.RatingStatus,
		})
	}
	return out, nil
}

// RerateMatching queues matching done, failed, or skipped postings for rating.
func (a *App) RerateMatching(ctx context.Context, q RerateQuery) (int, error) {
	filter, err := rerateFilterFromQuery(q)
	if err != nil {
		return 0, err
	}
	n, err := a.Store.QueueRerate(ctx, filter)
	if err != nil {
		return 0, err
	}
	if n > 0 && a.Worker != nil {
		a.Worker.Wake()
	}
	return n, nil
}

// RerateSourceChoices builds a deduplicated source filter list from the
// configured sources.
func RerateSourceChoices(sources []SourceRow) []SourceChoice {
	out := []SourceChoice{{ID: "", Label: "All sources"}}
	seen := map[string]bool{}
	for _, source := range sources {
		plugin := strings.TrimSpace(source.Plugin)
		if plugin == "" || seen[plugin] {
			continue
		}
		seen[plugin] = true
		label := source.Label
		switch plugin {
		case "hn-whoishiring":
			label = "Hacker News"
		case "reddit":
			label = "Reddit"
		case "manual":
			label = "Manual"
		}
		if strings.TrimSpace(label) == "" {
			label = plugin
		}
		out = append(out, SourceChoice{ID: plugin, Label: label})
	}
	return out
}

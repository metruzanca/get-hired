package app

import (
	"testing"
	"time"
)

func TestDefaultRerateQuery(t *testing.T) {
	now := time.Date(2026, time.December, 14, 15, 30, 0, 0, time.Local)
	q := DefaultRerateQuery(now)
	if q.Source != "hn-whoishiring" || q.PostedFrom != "2026-12-01" || q.PostedTo != "" || !q.OnlyJobPostings || q.IncludeHidden {
		t.Fatalf("default query = %+v", q)
	}
}

func TestParsePostedDateRange(t *testing.T) {
	from, to, err := ParsePostedDateRange("2026-12-01", "2026-12-14")
	if err != nil {
		t.Fatal(err)
	}
	wantFrom := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.Local).UTC()
	wantTo := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.Local).UTC()
	if !from.Equal(wantFrom) || !to.Equal(wantTo) {
		t.Fatalf("range = %s to %s, want %s to %s", from, to, wantFrom, wantTo)
	}
	from, to, err = ParsePostedDateRange("", "")
	if err != nil || !from.IsZero() || !to.IsZero() {
		t.Fatalf("unbounded range = %s %s %v", from, to, err)
	}
	for _, tc := range [][2]string{
		{"nope", ""}, {"", "2026-13-01"}, {"2026-12-15", "2026-12-14"},
	} {
		if _, _, err := ParsePostedDateRange(tc[0], tc[1]); err == nil {
			t.Errorf("range %v should fail", tc)
		}
	}
}

func TestRerateSourceChoices(t *testing.T) {
	choices := RerateSourceChoices([]SourceRow{
		{Plugin: "manual", Label: "Manual"},
		{Plugin: "hn-whoishiring", Label: "HN"},
		{Plugin: "reddit", Label: "r/RemoteJobs"},
		{Plugin: "reddit", Label: "r/forhire"},
		{Plugin: "custom", Label: "Custom"},
	})
	want := []SourceChoice{
		{ID: "", Label: "All sources"},
		{ID: "manual", Label: "Manual"},
		{ID: "hn-whoishiring", Label: "Hacker News"},
		{ID: "reddit", Label: "Reddit"},
		{ID: "custom", Label: "Custom"},
	}
	if len(choices) != len(want) {
		t.Fatalf("choices = %+v", choices)
	}
	for i := range want {
		if choices[i] != want[i] {
			t.Fatalf("choice %d = %+v, want %+v", i, choices[i], want[i])
		}
	}
}

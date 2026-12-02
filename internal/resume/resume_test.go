package resume

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	raw := `{
		"basics": {"name": "Ada Example", "label": "Engineer", "location": {"city": "Austin", "region": "TX", "countryCode": "US"}},
		"work": [{"name": "Acme"}, {"name": "Globex"}],
		"skills": [{"name": "Go"}],
		"speaking": [{"name": "A conference"}]
	}`
	summary, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Name != "Ada Example" || summary.Label != "Engineer" {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.Location != "Austin, TX, US" {
		t.Fatalf("location = %q", summary.Location)
	}
	if summary.WorkCount != 2 || summary.SkillCount != 1 {
		t.Fatalf("counts = %+v", summary)
	}
	if summary.Bytes != len(raw) {
		t.Fatalf("bytes = %d", summary.Bytes)
	}
}

func TestParseRejectsInvalid(t *testing.T) {
	cases := []string{
		"",
		"{",
		`{"basics":{}}`,
		`{"work":[]}`,
	}
	for _, raw := range cases {
		if _, err := Parse(raw); err == nil {
			t.Errorf("expected an error for %q", raw)
		}
	}
}

func TestParseRejectsOversize(t *testing.T) {
	raw := `{"basics":{"name":"Ada"},"padding":"` + strings.Repeat("x", maxBytes) + `"}`
	if _, err := Parse(raw); err == nil {
		t.Fatal("expected an oversize error")
	}
}

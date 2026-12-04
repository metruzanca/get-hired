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

func TestProfileFromJSON(t *testing.T) {
	raw := `{"basics":{"name":"Ada Lovelace","email":"ada@example.com","phone":"555-0100",
		"url":"https://ada.example","location":{"city":"London","countryCode":"GB"},
		"profiles":[{"network":"LinkedIn","url":"https://linkedin.com/in/ada"},{"network":"GitHub","url":"https://github.com/ada"}]},
		"work":[{"name":"Analytical Engines","position":"Engineer","endDate":""}]}`
	p := ProfileFromJSON(raw)
	if p.FirstName != "Ada" || p.LastName != "Lovelace" {
		t.Fatalf("name = %+v", p)
	}
	if p.Country != "United Kingdom" || p.CountryCode != "GB" {
		t.Fatalf("country = %q code = %q", p.Country, p.CountryCode)
	}
	if p.LinkedIn != "https://linkedin.com/in/ada" || p.GitHub != "https://github.com/ada" {
		t.Fatalf("profiles = %+v", p)
	}
	if p.CurrentCompany != "Analytical Engines" || p.CurrentTitle != "Engineer" {
		t.Fatalf("current work = %+v", p)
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

// Package resume validates and summarizes a JSON Resume document.
package resume

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const maxBytes = 256 << 10

// Summary describes a parsed resume for the settings page.
type Summary struct {
	Name       string
	Label      string
	Location   string
	WorkCount  int
	SkillCount int
	Bytes      int
}

type document struct {
	Basics struct {
		Name     string `json:"name"`
		Label    string `json:"label"`
		Summary  string `json:"summary"`
		Location struct {
			City    string `json:"city"`
			Region  string `json:"region"`
			Country string `json:"countryCode"`
		} `json:"location"`
	} `json:"basics"`
	Work   []json.RawMessage `json:"work"`
	Skills []json.RawMessage `json:"skills"`
}

// Parse checks that raw is a usable JSON Resume document and returns a short
// summary. Additional non-standard fields are allowed.
func Parse(raw string) (Summary, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Summary{}, errors.New("paste your master resume as JSON")
	}
	if len(raw) > maxBytes {
		return Summary{}, fmt.Errorf("resume is larger than %d KB", maxBytes/1024)
	}
	if !json.Valid([]byte(raw)) {
		return Summary{}, errors.New("resume is not valid JSON")
	}
	var doc document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return Summary{}, fmt.Errorf("resume is not a JSON Resume document: %w", err)
	}
	if strings.TrimSpace(doc.Basics.Name) == "" && len(doc.Work) == 0 {
		return Summary{}, errors.New("resume needs a basics.name or at least one work entry")
	}
	location := strings.TrimSpace(strings.Join(nonEmpty(
		doc.Basics.Location.City,
		doc.Basics.Location.Region,
		doc.Basics.Location.Country,
	), ", "))
	return Summary{
		Name:       strings.TrimSpace(doc.Basics.Name),
		Label:      strings.TrimSpace(doc.Basics.Label),
		Location:   location,
		WorkCount:  len(doc.Work),
		SkillCount: len(doc.Skills),
		Bytes:      len(raw),
	}, nil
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

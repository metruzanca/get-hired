// Package resume validates and summarizes a JSON Resume document.
package resume

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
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

// Profile holds the fields application forms commonly ask for, derived from
// the master JSON Resume.
type Profile struct {
	FirstName      string
	LastName       string
	FullName       string
	Email          string
	Phone          string
	Website        string
	Location       string
	City           string
	Region         string
	Country        string
	CountryCode    string
	PostalCode     string
	Address        string
	LinkedIn       string
	GitHub         string
	CurrentCompany string
	CurrentTitle   string
}

type profileDocument struct {
	Basics struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Phone    string `json:"phone"`
		URL      string `json:"url"`
		Location struct {
			Address     string `json:"address"`
			PostalCode  string `json:"postalCode"`
			City        string `json:"city"`
			Region      string `json:"region"`
			CountryCode string `json:"countryCode"`
		} `json:"location"`
		Profiles []struct {
			Network  string `json:"network"`
			Username string `json:"username"`
			URL      string `json:"url"`
		} `json:"profiles"`
	} `json:"basics"`
	Work []struct {
		Name     string `json:"name"`
		Position string `json:"position"`
		EndDate  string `json:"endDate"`
	} `json:"work"`
}

// ProfileFromJSON derives application prefill values from a JSON Resume
// document. Invalid JSON returns an empty profile.
func ProfileFromJSON(raw string) Profile {
	var doc profileDocument
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &doc); err != nil {
		return Profile{}
	}
	name := strings.TrimSpace(doc.Basics.Name)
	first, last := splitName(name)
	countryCode := strings.TrimSpace(doc.Basics.Location.CountryCode)
	country := countryName(countryCode)
	if country == "" {
		country = countryCode
	}
	location := strings.TrimSpace(strings.Join(nonEmpty(
		doc.Basics.Location.City,
		doc.Basics.Location.Region,
		country,
	), ", "))
	p := Profile{
		FirstName:   first,
		LastName:    last,
		FullName:    name,
		Email:       strings.TrimSpace(doc.Basics.Email),
		Phone:       strings.TrimSpace(doc.Basics.Phone),
		Website:     strings.TrimSpace(doc.Basics.URL),
		Location:    location,
		City:        strings.TrimSpace(doc.Basics.Location.City),
		Region:      strings.TrimSpace(doc.Basics.Location.Region),
		Country:     country,
		CountryCode: countryCode,
		PostalCode:  strings.TrimSpace(doc.Basics.Location.PostalCode),
		Address:     strings.TrimSpace(doc.Basics.Location.Address),
	}
	for _, profile := range doc.Basics.Profiles {
		switch strings.ToLower(strings.TrimSpace(profile.Network)) {
		case "linkedin":
			p.LinkedIn = strings.TrimSpace(profile.URL)
		case "github":
			p.GitHub = strings.TrimSpace(profile.URL)
		}
	}
	for _, job := range doc.Work {
		if strings.TrimSpace(job.EndDate) == "" {
			p.CurrentCompany = strings.TrimSpace(job.Name)
			p.CurrentTitle = strings.TrimSpace(job.Position)
			break
		}
	}
	return p
}

func countryName(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return ""
	}
	region, err := language.ParseRegion(code)
	if err != nil {
		return code
	}
	return display.English.Regions().Name(region)
}

func splitName(full string) (string, string) {
	parts := strings.Fields(full)
	switch len(parts) {
	case 0:
		return "", ""
	case 1:
		return parts[0], ""
	default:
		return parts[0], strings.Join(parts[1:], " ")
	}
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

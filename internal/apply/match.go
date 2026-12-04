package apply

import (
	"strings"

	"github.com/metruzanca/get-hired/internal/browser"
	"github.com/metruzanca/get-hired/internal/resume"
)

// Option is one selectable answer.
type Option struct {
	Label string
	Value string
}

// Field is one prompt shown in the in-app application form.
type Field struct {
	Index       int
	Key         string
	Label       string
	Type        string
	Value       string
	Placeholder string
	Section     string
	Required    bool
	Prefilled   bool
	NeedsInput  bool
	IsFile      bool
	Note        string
	Options     []Option
}

func questionKey(f browser.Field) string {
	label := normalize(f.Label)
	if label != "" {
		return label
	}
	if key := normalize(f.Key); key != "" {
		return key
	}
	return f.Key
}

func normalize(value string) string {
	value = strings.ToLower(value)
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func matchField(f browser.Field, profile resume.Profile, saved map[string]string) (string, bool) {
	if f.Type == "file" {
		return "", false
	}
	if value := saved[questionKey(f)]; strings.TrimSpace(value) != "" {
		return value, true
	}
	if value := saved[normalize(f.Key)]; strings.TrimSpace(value) != "" {
		return value, true
	}

	label := normalize(f.Label)
	probe := label
	if probe == "" {
		probe = normalize(f.Key)
	}
	has := func(parts ...string) bool {
		for _, part := range parts {
			if strings.Contains(probe, part) {
				return true
			}
		}
		return false
	}
	exact := func(parts ...string) bool {
		for _, part := range parts {
			if probe == part {
				return true
			}
		}
		return false
	}
	value := func(v string) (string, bool) {
		v = strings.TrimSpace(v)
		return v, v != ""
	}

	switch {
	case has("first name", "firstname", "given name", "givenname"):
		return value(profile.FirstName)
	case has("last name", "lastname", "family name", "surname"):
		return value(profile.LastName)
	case exact("name", "full name", "legal name", "your name", "name of applicant"):
		return value(profile.FullName)
	case has("email"):
		return value(profile.Email)
	case has("phone", "mobile", "telephone"):
		return value(profile.Phone)
	case has("linkedin"):
		return value(profile.LinkedIn)
	case has("github"):
		return value(profile.GitHub)
	case has("portfolio", "website", "personal site", "personal website") || exact("url", "web site"):
		return value(profile.Website)
	case has("country code"):
		return value(profile.CountryCode)
	case exact("country", "country of residence", "country region") || has("country of residence", "which country", "country you intend", "country of work"):
		return value(profile.Country)
	case exact("city", "town") || has("current city"):
		return value(profile.City)
	case exact("location", "current location", "where are you located", "your location") || has("location city"):
		return value(profile.Location)
	case has("postal code", "zip code", "postcode"):
		return value(profile.PostalCode)
	case has("address") && !has("email", "ip address"):
		return value(profile.Address)
	case has("current company", "current employer", "present employer"):
		return value(profile.CurrentCompany)
	case has("current title", "current position", "current role"):
		return value(profile.CurrentTitle)
	case has("authorized to work", "authorised to work", "work authorization", "work authorisation", "legally authorized", "legally authorised"):
		return savedValue(saved, "work authorization")
	case has("sponsorship", "require sponsor", "need sponsor", "visa sponsorship"):
		return savedValue(saved, "sponsorship")
	case has("salary", "compensation expectation", "expected pay", "pay expectation"):
		return savedValue(saved, "salary expectation")
	case has("notice period", "when can you start", "available start date", "earliest start"):
		return savedValue(saved, "notice period")
	case has("pronoun"):
		return savedValue(saved, "pronouns")
	case has("how did you hear", "referral source", "where did you hear"):
		return savedValue(saved, "referral source")
	}
	return "", false
}

func savedValue(saved map[string]string, key string) (string, bool) {
	value := strings.TrimSpace(saved[normalize(key)])
	return value, value != ""
}

package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/metruzanca/get-hired/internal/domain"
)

const maxMessageChars = 64000

// ExtractMessage reads one pasted recruiter message and returns the recruiter
// and role it describes. It never invents a company when the message withholds
// the employer.
func (c *Client) ExtractMessage(ctx context.Context, message string) (domain.MessageExtraction, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return domain.MessageExtraction{}, errors.New("OpenRouter API key is not set")
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return domain.MessageExtraction{}, errors.New("message is empty")
	}
	if len(message) > maxMessageChars {
		message = message[:maxMessageChars]
	}

	system, user := buildExtractPrompt(message)
	body := chatRequest{
		Model:       c.Model,
		Messages:    []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}},
		Temperature: 0.1,
		MaxTokens:   2048,
		ResponseFormat: &responseFormat{
			Type: "json_schema",
			JSONSchema: &jsonSchema{
				Name:   "recruiter_message",
				Strict: true,
				Schema: extractSchema(),
			},
		},
	}

	resp, err := c.callWithSchemaFallback(ctx, body)
	if err != nil {
		return domain.MessageExtraction{}, err
	}
	out, parseErr := parseExtractResponse(resp)
	if parseErr == nil {
		return out, nil
	}

	retry := body
	retry.MaxTokens = 4096
	retry.Reasoning = &reasoning{Enabled: false}
	resp, err = c.callWithSchemaFallback(ctx, retry)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.Status == 400 || apiErr.Status == 422) && reasoningRejected(apiErr.Message) {
			retry.Reasoning = nil
			resp, err = c.callWithSchemaFallback(ctx, retry)
		}
	}
	if err == nil {
		if retried, retryErr := parseExtractResponse(resp); retryErr == nil {
			return retried, nil
		}
	}
	return domain.MessageExtraction{}, parseErr
}

func parseExtractResponse(resp chatResponse) (domain.MessageExtraction, error) {
	if len(resp.Choices) == 0 {
		return domain.MessageExtraction{}, &ResponseError{Message: "OpenRouter returned no choices"}
	}
	choice := resp.Choices[0]
	raw := choice.Message.Content
	if strings.TrimSpace(raw) == "" {
		return domain.MessageExtraction{}, &ResponseError{
			Message: fmt.Sprintf("OpenRouter returned an empty response (finish=%s)",
				firstReason(choice.FinishReason)),
			Raw:             raw,
			FinishReason:    choice.FinishReason,
			ReasoningTokens: resp.Usage.CompletionTokensDetails.ReasoningTokens,
		}
	}
	out, err := parseExtraction(raw)
	if err != nil {
		return domain.MessageExtraction{}, &ResponseError{
			Message:         fmt.Sprintf("%v (finish=%s)", err, firstReason(choice.FinishReason)),
			Raw:             raw,
			FinishReason:    choice.FinishReason,
			ReasoningTokens: resp.Usage.CompletionTokensDetails.ReasoningTokens,
		}
	}
	return out, nil
}

func parseExtraction(raw string) (domain.MessageExtraction, error) {
	text := strings.TrimSpace(raw)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return domain.MessageExtraction{}, fmt.Errorf("model response did not contain a JSON object")
	}
	text = text[start : end+1]

	var out domain.MessageExtraction
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return domain.MessageExtraction{}, fmt.Errorf("model response is not valid JSON: %w", err)
	}
	out.Reason = strings.TrimSpace(out.Reason)
	out.Recruiter.Name = strings.TrimSpace(out.Recruiter.Name)
	out.Recruiter.Agency = strings.TrimSpace(out.Recruiter.Agency)
	out.Recruiter.Email = strings.TrimSpace(out.Recruiter.Email)
	out.Recruiter.Phone = strings.TrimSpace(out.Recruiter.Phone)
	out.Recruiter.URL = strings.TrimSpace(out.Recruiter.URL)
	out.Recruiter.Notes = strings.TrimSpace(out.Recruiter.Notes)
	out.Posting.Title = strings.TrimSpace(out.Posting.Title)
	out.Posting.Company = strings.TrimSpace(out.Posting.Company)
	out.Posting.Role = strings.TrimSpace(out.Posting.Role)
	out.Posting.Location = strings.TrimSpace(out.Posting.Location)
	out.Posting.Salary = strings.TrimSpace(out.Posting.Salary)
	out.Posting.URL = strings.TrimSpace(out.Posting.URL)
	out.Posting.Workplace = normalizeWorkplace(out.Posting.Workplace)
	return out, nil
}

func buildExtractPrompt(message string) (string, string) {
	system := `You read one recruiter outreach message, such as a LinkedIn message or email, and return strict JSON describing the recruiter and the role.

Rules:
- Use only evidence from the message. Do not invent names, contact details, companies, locations, or pay.
- The recruiter is the person who wrote the message, not the candidate and not the hiring manager.
- The agency is the company the recruiter works for, such as "Blackhawk Talent". It is never the hiring company.
- The hiring company goes in posting.company only when the message names it. If the employer is withheld or described only as "a startup", leave posting.company empty.
- Never put the agency, the job board, or a placeholder such as "Confidential" in posting.company.
- posting.title and posting.role are the job title, for example "Founding Engineer". They can be the same.
- posting.salary is the pay text exactly as stated, for example "$175K-$250K + Equity".
- posting.location and posting.workplace are only set when the message states them. Use remote, hybrid, onsite, or unknown for workplace.
- posting.url is only a link that goes to the job posting or application. Ignore LinkedIn profiles, company pages, Calendly, scheduling links, email links, and social profiles.
- is_job_post is true when the message describes a specific role or asks whether the candidate is open to one. It is false for networking, congratulations, generic marketing, or unrelated messages.
- reason explains briefly why the message is or is not a job post.
- recruiter.notes holds the sender's title or context from the signature, for example "CEO at Blackhawk Talent".
- Return JSON only, with no prose and no code fences.`

	var b strings.Builder
	b.WriteString("RECRUITER MESSAGE:\n")
	b.WriteString(message)
	b.WriteString("\n")
	return system, b.String()
}

func extractSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"is_job_post", "reason", "recruiter", "posting"},
		"properties": map[string]any{
			"is_job_post": map[string]any{"type": "boolean"},
			"reason":      map[string]any{"type": "string"},
			"recruiter": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"name", "agency", "email", "phone", "url", "notes"},
				"properties": map[string]any{
					"name":   map[string]any{"type": "string"},
					"agency": map[string]any{"type": "string"},
					"email":  map[string]any{"type": "string"},
					"phone":  map[string]any{"type": "string"},
					"url":    map[string]any{"type": "string"},
					"notes":  map[string]any{"type": "string"},
				},
			},
			"posting": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required": []string{
					"title", "company", "role", "location", "workplace",
					"salary", "url",
				},
				"properties": map[string]any{
					"title":     map[string]any{"type": "string"},
					"company":   map[string]any{"type": "string"},
					"role":      map[string]any{"type": "string"},
					"location":  map[string]any{"type": "string"},
					"workplace": map[string]any{"type": "string", "enum": []string{"remote", "hybrid", "onsite", "unknown"}},
					"salary":    map[string]any{"type": "string"},
					"url":       map[string]any{"type": "string"},
				},
			},
		},
	}
}

// Package openrouter calls OpenRouter's chat completions API.
package openrouter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

const defaultBaseURL = "https://openrouter.ai/api/v1"

// Client is a minimal OpenRouter chat client.
type Client struct {
	HTTP    *http.Client
	APIKey  string
	BaseURL string
	Model   string
}

func New(apiKey, model string) *Client {
	if model == "" {
		model = "deepseek/deepseek-v4.1-flash"
	}
	return &Client{
		HTTP:    &http.Client{Timeout: 90 * time.Second},
		APIKey:  strings.TrimSpace(apiKey),
		BaseURL: defaultBaseURL,
		Model:   model,
	}
}

// RateInput is one matching request.
type RateInput struct {
	ResumeJSON  string
	Preferences string
	Lead        domain.Lead
}

// RateResult is the parsed rating plus the raw model output for audit.
type RateResult struct {
	Rating domain.Rating
	Raw    string
	Usage  domain.Usage
}

// Rate matches one lead against the resume.
func (c *Client) Rate(ctx context.Context, in RateInput) (RateResult, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return RateResult{}, errors.New("OpenRouter API key is not set")
	}
	if strings.TrimSpace(in.ResumeJSON) == "" {
		return RateResult{}, errors.New("master resume is not set")
	}
	system, user := buildPrompt(in)
	body := chatRequest{
		Model:       c.Model,
		Messages:    []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}},
		Temperature: 0.1,
		MaxTokens:   900,
		ResponseFormat: &responseFormat{
			Type: "json_schema",
			JSONSchema: &jsonSchema{
				Name:   "job_match",
				Strict: true,
				Schema: ratingSchema(),
			},
		},
	}

	resp, err := c.call(ctx, body)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.Status == 400 || apiErr.Status == 422) && schemaRejected(apiErr.Message) {
			// Some providers do not support structured outputs. Ask for plain
			// JSON instead and parse defensively.
			body.ResponseFormat = nil
			resp, err = c.call(ctx, body)
		}
	}
	if err != nil {
		return RateResult{}, err
	}
	if len(resp.Choices) == 0 {
		return RateResult{}, errors.New("OpenRouter returned no choices")
	}
	raw := resp.Choices[0].Message.Content
	if strings.TrimSpace(raw) == "" {
		return RateResult{}, errors.New("OpenRouter returned an empty response")
	}
	rating, err := parseRating(raw)
	if err != nil {
		return RateResult{}, err
	}
	return RateResult{
		Rating: rating,
		Raw:    raw,
		Usage: domain.Usage{
			PromptTokens:     resp.Usage.PromptTokens,
			CompletionTokens: resp.Usage.CompletionTokens,
			CostUSD:          resp.Usage.Cost,
		},
	}, nil
}

// KeyInfo is the result of checking the configured key.
type KeyInfo struct {
	Label    string
	Usage    float64
	Limit    float64
	FreeTier bool
}

// CheckKey validates the API key and returns its usage summary.
func (c *Client) CheckKey(ctx context.Context) (KeyInfo, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return KeyInfo{}, errors.New("OpenRouter API key is not set")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/key", nil)
	if err != nil {
		return KeyInfo{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("HTTP-Referer", "https://github.com/metruzanca/get-hired")
	req.Header.Set("X-Title", "get-hired")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return KeyInfo{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return KeyInfo{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return KeyInfo{}, apiError(resp.StatusCode, data)
	}
	var payload struct {
		Data struct {
			Label    string  `json:"label"`
			Usage    float64 `json:"usage"`
			Limit    float64 `json:"limit"`
			FreeTier bool    `json:"is_free_tier"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return KeyInfo{}, fmt.Errorf("unexpected OpenRouter key response: %w", err)
	}
	return KeyInfo{
		Label:    payload.Data.Label,
		Usage:    payload.Data.Usage,
		Limit:    payload.Data.Limit,
		FreeTier: payload.Data.FreeTier,
	}, nil
}

func (c *Client) call(ctx context.Context, body chatRequest) (chatResponse, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return chatResponse{}, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		resp, err := c.post(ctx, body)
		if err != nil {
			return chatResponse{}, err
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			backoff := retryAfter(resp, time.Minute)
			resp.Body.Close()
			return chatResponse{}, &RateLimitError{RetryAfter: backoff, Message: "OpenRouter rate limited the request"}
		}
		if resp.StatusCode >= 500 && attempt < 2 {
			resp.Body.Close()
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			return chatResponse{}, err
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = apiError(resp.StatusCode, data)
			return chatResponse{}, lastErr
		}
		var out chatResponse
		if err := json.Unmarshal(data, &out); err != nil {
			return chatResponse{}, fmt.Errorf("decode OpenRouter response: %w", err)
		}
		if out.Error != nil && out.Error.Message != "" {
			return chatResponse{}, fmt.Errorf("OpenRouter: %s", out.Error.Message)
		}
		return out, nil
	}
	return chatResponse{}, lastErr
}

func (c *Client) post(ctx context.Context, body chatRequest) (*http.Response, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/chat/completions", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HTTP-Referer", "https://github.com/metruzanca/get-hired")
	req.Header.Set("X-Title", "get-hired")
	return c.HTTP.Do(req)
}

func (c *Client) base() string {
	base := strings.TrimSuffix(c.BaseURL, "/")
	if base == "" {
		base = defaultBaseURL
	}
	return base
}

// APIError is a non-200 OpenRouter response.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("OpenRouter returned status %d", e.Status)
	}
	return fmt.Sprintf("OpenRouter returned status %d: %s", e.Status, e.Message)
}

// RateLimitError asks the worker to pause before trying again.
type RateLimitError struct {
	RetryAfter time.Duration
	Message    string
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("%s, retry after %s", e.Message, e.RetryAfter.Round(time.Second))
	}
	return e.Message
}

func apiError(status int, data []byte) *APIError {
	msg := strings.TrimSpace(string(data))
	var payload struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &payload) == nil && payload.Error.Message != "" {
		msg = payload.Error.Message
	}
	if len(msg) > 400 {
		msg = msg[:400]
	}
	return &APIError{Status: status, Message: msg}
}

func retryAfter(resp *http.Response, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if raw == "" {
		return fallback
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second
	}
	if when, err := http.ParseTime(raw); err == nil && when.After(time.Now()) {
		return time.Until(when)
	}
	return fallback
}

func schemaRejected(message string) bool {
	m := strings.ToLower(message)
	for _, needle := range []string{"response_format", "structured", "json_schema", "json schema"} {
		if strings.Contains(m, needle) {
			return true
		}
	}
	return false
}

// ---- wire types ----

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Temperature    float64         `json:"temperature,omitempty"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type       string      `json:"type"`
	JSONSchema *jsonSchema `json:"json_schema,omitempty"`
}

type jsonSchema struct {
	Name   string `json:"name"`
	Strict bool   `json:"strict"`
	Schema any    `json:"schema"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int     `json:"prompt_tokens"`
		CompletionTokens int     `json:"completion_tokens"`
		Cost             float64 `json:"cost"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

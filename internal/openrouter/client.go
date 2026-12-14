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
	ResumeJSON    string
	MatchingNotes string
	Preferences   string
	Posting       domain.Posting
}

// RateResult is the parsed rating plus the raw model output for audit.
type RateResult struct {
	Rating domain.Rating
	Raw    string
	Usage  domain.Usage
}

// Rate matches one posting against the resume.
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
		MaxTokens:   4096,
		ResponseFormat: &responseFormat{
			Type: "json_schema",
			JSONSchema: &jsonSchema{
				Name:   "job_match",
				Strict: true,
				Schema: ratingSchema(),
			},
		},
	}

	resp, err := c.callWithSchemaFallback(ctx, body)
	if err != nil {
		return RateResult{}, err
	}
	result, parseErr := parseChatResponse(resp)
	if parseErr == nil {
		return result, nil
	}

	// Reasoning models can spend the entire output budget on hidden reasoning
	// and return no content. Retry once with more room and reasoning disabled.
	// The retry is also the safety net for a truncated JSON object.
	retry := body
	retry.MaxTokens = 8192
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
		if retried, retryErr := parseChatResponse(resp); retryErr == nil {
			return retried, nil
		}
	}
	return RateResult{}, parseErr
}

// callWithSchemaFallback retries without a response format when a provider
// rejects structured outputs.
func (c *Client) callWithSchemaFallback(ctx context.Context, body chatRequest) (chatResponse, error) {
	resp, err := c.call(ctx, body)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.Status == 400 || apiErr.Status == 422) && schemaRejected(apiErr.Message) {
			body.ResponseFormat = nil
			return c.call(ctx, body)
		}
	}
	return resp, err
}

func parseChatResponse(resp chatResponse) (RateResult, error) {
	if len(resp.Choices) == 0 {
		return RateResult{}, &ResponseError{Message: "OpenRouter returned no choices"}
	}
	choice := resp.Choices[0]
	raw := choice.Message.Content
	reasoningTokens := resp.Usage.CompletionTokensDetails.ReasoningTokens
	if strings.TrimSpace(raw) == "" {
		return RateResult{}, &ResponseError{
			Message: fmt.Sprintf("OpenRouter returned an empty response (finish=%s, reasoning tokens=%d)",
				firstReason(choice.FinishReason), reasoningTokens),
			Raw:             raw,
			FinishReason:    choice.FinishReason,
			ReasoningTokens: reasoningTokens,
		}
	}
	rating, err := parseRating(raw)
	if err != nil {
		return RateResult{}, &ResponseError{
			Message: fmt.Sprintf("%v (finish=%s, reasoning tokens=%d)",
				err, firstReason(choice.FinishReason), reasoningTokens),
			Raw:             raw,
			FinishReason:    choice.FinishReason,
			ReasoningTokens: reasoningTokens,
		}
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

func firstReason(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return "unknown"
	}
	return reason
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

// ResponseError means the model returned no usable JSON. Raw keeps the
// response so it can be stored for debugging.
type ResponseError struct {
	Message         string
	Raw             string
	FinishReason    string
	ReasoningTokens int
}

func (e *ResponseError) Error() string { return e.Message }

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

func reasoningRejected(message string) bool {
	m := strings.ToLower(message)
	for _, needle := range []string{"reasoning", "unsupported parameter"} {
		if strings.Contains(m, needle) {
			return true
		}
	}
	return false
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
	Reasoning      *reasoning      `json:"reasoning,omitempty"`
}

type reasoning struct {
	Enabled bool `json:"enabled"`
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
			Content   string `json:"content"`
			Reasoning string `json:"reasoning"`
		} `json:"message"`
		FinishReason       string `json:"finish_reason"`
		NativeFinishReason string `json:"native_finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens            int     `json:"prompt_tokens"`
		CompletionTokens        int     `json:"completion_tokens"`
		Cost                    float64 `json:"cost"`
		CompletionTokensDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

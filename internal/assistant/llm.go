// Package assistant turns a guest's free text ("birthday on the 5th with 9
// kids, afternoon") into bookable proposals. The language model only reads
// the text into a structured query; times, availability and prices always
// come from the booking engine, so nothing is ever invented.
package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// LLM completes a prompt (temperature 0, short answers).
type LLM interface {
	Complete(ctx context.Context, system, prompt string) (string, error)
}

// ErrLLM: the language model failed or is not set up.
var ErrLLM = errors.New("the assistant is not available right now")

func httpClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// Fal calls a model through fal.ai's OpenRouter endpoint (also in
// production: the prompt carries no personal data, see Redact and CLAUDE.md).
type Fal struct {
	Key    string
	Model  string // e.g. mistralai/mistral-small-3.2-24b-instruct
	URL    string // default https://fal.run/openrouter/router
	Client *http.Client
}

func (f *Fal) Complete(ctx context.Context, system, prompt string) (string, error) {
	url := f.URL
	if url == "" {
		url = "https://fal.run/openrouter/router"
	}
	body, _ := json.Marshal(map[string]any{"model": f.Model, "system_prompt": system, "prompt": prompt,
		"temperature": 0, "max_tokens": 400})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Key "+f.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(f.Client).Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrLLM, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	var out struct {
		Output string `json:"output"`
		Error  string `json:"error"`
	}
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode/100 != 2 || out.Error != "" || out.Output == "" {
		msg := out.Error
		if msg == "" {
			msg = strings.TrimSpace(string(raw[:min(len(raw), 300)]))
		}
		return "", fmt.Errorf("%w: fal HTTP %d: %s", ErrLLM, res.StatusCode, msg)
	}
	return out.Output, nil
}

// Scaleway calls Scaleway's Generative APIs (OpenAI-compatible, EU;
// production).
type Scaleway struct {
	Key    string
	Model  string // e.g. mistral-small-3.2-24b-instruct-2506
	URL    string // default https://api.scaleway.ai/v1/chat/completions
	Client *http.Client
}

func (s *Scaleway) Complete(ctx context.Context, system, prompt string) (string, error) {
	url := s.URL
	if url == "" {
		url = "https://api.scaleway.ai/v1/chat/completions"
	}
	body, _ := json.Marshal(map[string]any{"model": s.Model, "temperature": 0, "max_tokens": 400,
		"messages": []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": prompt}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+s.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(s.Client).Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrLLM, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if res.StatusCode/100 != 2 || json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("%w: scaleway HTTP %d: %s", ErrLLM, res.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 300)])))
	}
	return out.Choices[0].Message.Content, nil
}

// Func adapts a function (tests).
type Func func(ctx context.Context, system, prompt string) (string, error)

func (f Func) Complete(ctx context.Context, system, prompt string) (string, error) {
	return f(ctx, system, prompt)
}

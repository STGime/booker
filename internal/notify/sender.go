package notify

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Message is one email ready to send.
type Message struct {
	From, ReplyTo string
	To            []string
	Subject       string
	HTML, Text    string
	Attachments   []Attachment
	// IdempotencyKey: the provider sends a message with the same key only
	// once (retries after a timeout must not send twice).
	IdempotencyKey string
}

// Attachment of a message.
type Attachment struct {
	Filename    string
	ContentType string
	Content     []byte
	// ContentID makes it an inline image, shown where the HTML has
	// src="cid:<ContentID>".
	ContentID string
}

// Sender delivers messages and returns the provider's message id.
type Sender interface {
	Send(ctx context.Context, m Message) (string, error)
}

// PermanentError: retrying the same message cannot succeed (e.g. the
// address was rejected).
type PermanentError struct{ Err error }

func (e PermanentError) Error() string { return e.Err.Error() }
func (e PermanentError) Unwrap() error { return e.Err }

// Resend sends through the Resend HTTP API (EU data residency is a
// property of the Resend account and sending domain, not of this code).
type Resend struct {
	APIKey string
	URL    string // default https://api.resend.com/emails
	Client *http.Client
}

func (r *Resend) Send(ctx context.Context, m Message) (string, error) {
	type att struct {
		Filename    string `json:"filename"`
		Content     string `json:"content"`
		ContentType string `json:"content_type,omitempty"`
		ContentID   string `json:"content_id,omitempty"`
	}
	body := map[string]any{"from": m.From, "to": m.To, "subject": m.Subject, "html": m.HTML, "text": m.Text}
	if m.ReplyTo != "" {
		body["reply_to"] = m.ReplyTo
	}
	if len(m.Attachments) > 0 {
		as := make([]att, len(m.Attachments))
		for i, a := range m.Attachments {
			as[i] = att{a.Filename, base64.StdEncoding.EncodeToString(a.Content), a.ContentType, a.ContentID}
		}
		body["attachments"] = as
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", PermanentError{err}
	}
	url := r.URL
	if url == "" {
		url = "https://api.resend.com/emails"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return "", PermanentError{err}
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")
	if m.IdempotencyKey != "" {
		req.Header.Set("Idempotency-Key", m.IdempotencyKey)
	}
	c := r.Client
	if c == nil {
		c = &http.Client{Timeout: 15 * time.Second}
	}
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var out struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode/100 == 2 && out.ID != "" {
		return out.ID, nil
	}
	err = fmt.Errorf("resend: HTTP %d %s: %s", res.StatusCode, out.Name, Redact(out.Message))
	// 4xx other than rate limits and an idempotent request still in flight
	// won't succeed on retry (a reused key with another payload neither)
	if res.StatusCode/100 == 4 && res.StatusCode != 429 && res.StatusCode != 408 &&
		!(res.StatusCode == 409 && out.Name == "concurrent_idempotent_requests") {
		return "", PermanentError{err}
	}
	return "", err
}

var emailRe = regexp.MustCompile(`[^\s<>"',;:()]+@[^\s<>"',;:()]+`)

// Redact removes email addresses from provider error messages before
// they are logged or stored.
func Redact(s string) string {
	s = emailRe.ReplaceAllString(s, "<address>")
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// LogSender logs instead of sending (development without an API key).
type LogSender struct{}

func (LogSender) Send(_ context.Context, m Message) (string, error) {
	// no subject or addresses: they carry guests' names
	slog.Info("email (not sent: no RESEND_API_KEY)", "recipients", len(m.To), "attachments", len(m.Attachments))
	return "log", nil
}

// Capture keeps messages in memory (tests).
type Capture struct {
	mu   sync.Mutex
	Msgs []Message
	// Fail makes the next sends fail with this error.
	Fail error
}

func (c *Capture) Send(_ context.Context, m Message) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Fail != nil {
		return "", c.Fail
	}
	c.Msgs = append(c.Msgs, m)
	return fmt.Sprintf("cap-%d", len(c.Msgs)), nil
}

// Sent returns a copy of the captured messages.
func (c *Capture) Sent() []Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Message(nil), c.Msgs...)
}

// To returns the captured messages to one address.
func (c *Capture) To(addr string) []Message {
	var out []Message
	for _, m := range c.Sent() {
		for _, t := range m.To {
			if strings.EqualFold(t, addr) {
				out = append(out, m)
			}
		}
	}
	return out
}

var errNoSender = errors.New("no email sender")

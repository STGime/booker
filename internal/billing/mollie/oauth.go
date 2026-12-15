package mollie

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OAuth is Mollie Connect: a venue connects its own Mollie account, and
// payments are made with its access token (deposits go to its account).
type OAuth struct {
	ClientID, ClientSecret string
	// AuthorizeURL and TokenURL: Mollie's (tests set their own).
	AuthorizeURL, TokenURL string
	HTTPClient             *http.Client
}

// Scopes the app asks for: deposits, their refunds, and the account's name
// and website profiles.
const Scopes = "payments.read payments.write refunds.read refunds.write profiles.read organizations.read"

// Configured: client id and secret are set.
func (o *OAuth) Configured() bool { return o != nil && o.ClientID != "" && o.ClientSecret != "" }

// Authorize: where the venue's owner approves the connection.
func (o *OAuth) Authorize(state, redirectURI, locale string) string {
	base := o.AuthorizeURL
	if base == "" {
		base = "https://my.mollie.com/oauth2/authorize"
	}
	q := url.Values{"client_id": {o.ClientID}, "redirect_uri": {redirectURI}, "state": {state}, "scope": {Scopes},
		"response_type": {"code"}, "approval_prompt": {"auto"}}
	if locale != "" {
		q.Set("locale", locale)
	}
	return base + "?" + q.Encode()
}

// Token: an access token (about an hour) and the refresh token that
// doesn't expire.
type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresIn    int       `json:"expires_in"`
	Scope        string    `json:"scope"`
	Expires      time.Time `json:"-"`
}

// Exchange trades the code from the redirect for tokens.
func (o *OAuth) Exchange(ctx context.Context, code, redirectURI string) (Token, error) {
	return o.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI}})
}

// Refresh gets a new access token.
func (o *OAuth) Refresh(ctx context.Context, refresh string) (Token, error) {
	return o.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
}

func (o *OAuth) token(ctx context.Context, form url.Values) (Token, error) {
	u := o.TokenURL
	if u == "" {
		u = "https://api.mollie.com/oauth2/tokens"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.SetBasicAuth(o.ClientID, o.ClientSecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	hc := o.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return Token{}, fmt.Errorf("mollie oauth: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e APIError
		_ = json.Unmarshal(body, &e)
		e.Status, e.Body = resp.StatusCode, string(body)
		return Token{}, classify(&e)
	}
	var t Token
	if err := json.Unmarshal(body, &t); err != nil || t.AccessToken == "" {
		return Token{}, fmt.Errorf("mollie oauth: bad token response")
	}
	if t.ExpiresIn <= 0 {
		t.ExpiresIn = 3600
	}
	t.Expires = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
	return t, nil
}

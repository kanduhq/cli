package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const ClientName = "Kandu CLI"

type Metadata struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RegistrationEndpoint  string `json:"registration_endpoint"`
}

type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

func (t Tokens) ExpiresAt(now time.Time) time.Time {
	return now.Add(time.Duration(t.ExpiresIn) * time.Second)
}

type Flow struct {
	BaseURL  string
	HTTP     *http.Client
	ClientID string
	Resource string
	Open     func(url string) error
	Out      io.Writer
	Timeout  time.Duration
}

func (f *Flow) http() *http.Client {
	if f.HTTP != nil {
		return f.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func Discover(client *http.Client, baseURL string) (*Metadata, error) {
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/.well-known/oauth-authorization-server")
	if err != nil {
		return nil, fmt.Errorf("could not reach Kandu at %s: %w", baseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s does not look like Kandu: sign-in metadata answered HTTP %d", baseURL, resp.StatusCode)
	}
	var m Metadata
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil || m.TokenEndpoint == "" {
		return nil, fmt.Errorf("%s returned unreadable sign-in metadata", baseURL)
	}
	return &m, nil
}

func (f *Flow) Login(ctx context.Context) (clientID string, tokens *Tokens, err error) {
	meta, err := Discover(f.http(), f.BaseURL)
	if err != nil {
		return "", nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, fmt.Errorf("could not open a local port for the sign-in redirect: %w", err)
	}
	defer listener.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", listener.Addr().(*net.TCPAddr).Port)

	clientID = f.ClientID
	if clientID == "" {
		if clientID, err = register(f.http(), meta.RegistrationEndpoint); err != nil {
			return "", nil, err
		}
	}

	verifier, state := random(48), random(24)
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {"mcp:use"},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}
	if f.Resource != "" {
		query.Set("resource", f.Resource)
	}
	authorize := meta.AuthorizationEndpoint + "?" + query.Encode()

	type result struct {
		code string
		err  error
	}
	results := make(chan result, 1)
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		var res result
		switch {
		case q.Get("state") != state:
			res.err = errors.New("the sign-in redirect did not match this login; run `kandu auth login` again")
		case q.Get("error") != "":
			res.err = fmt.Errorf("sign-in was not approved: %s", firstNonEmpty(q.Get("error_description"), q.Get("error")))
		default:
			res.code = q.Get("code")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		message := "You are signed in to the Kandu CLI. You can close this tab and go back to your terminal."
		if res.err != nil {
			message = res.err.Error()
		}
		fmt.Fprintf(w, "<!doctype html><title>Kandu CLI</title><body style=\"font:16px system-ui;margin:4rem auto;max-width:32rem\"><p>%s</p>", html.EscapeString(message))
		select {
		case results <- res:
		default:
		}
	})}
	go server.Serve(listener)
	defer server.Close()

	fmt.Fprintf(f.Out, "Opening %s in your browser to sign in.\nIf it does not open, visit this URL:\n\n  %s\n\n", f.BaseURL, authorize)
	if f.Open != nil {
		_ = f.Open(authorize)
	}

	timeout := f.Timeout
	if timeout == 0 {
		timeout = 5 * time.Minute
	}
	var res result
	select {
	case res = <-results:
	case <-time.After(timeout):
		return "", nil, errors.New("timed out waiting for the browser sign-in")
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}
	if res.err != nil {
		return "", nil, res.err
	}
	tokens, err = exchange(f.http(), meta.TokenEndpoint, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"redirect_uri":  {redirect},
		"code":          {res.code},
		"code_verifier": {verifier},
	})
	return clientID, tokens, err
}

func Refresh(client *http.Client, baseURL, clientID, refreshToken string) (*Tokens, error) {
	meta, err := Discover(client, baseURL)
	if err != nil {
		return nil, err
	}
	return exchange(client, meta.TokenEndpoint, url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {clientID},
		"refresh_token": {refreshToken},
	})
}

func register(client *http.Client, endpoint string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"client_name":   ClientName,
		"redirect_uris": []string{"http://127.0.0.1/callback"},
	})
	req, _ := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		ClientID         string `json:"client_id"`
		ErrorDescription string `json:"error_description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != http.StatusCreated || out.ClientID == "" {
		return "", fmt.Errorf("Kandu refused to register the CLI (HTTP %d) %s", resp.StatusCode, out.ErrorDescription)
	}
	return out.ClientID, nil
}

func exchange(client *http.Client, endpoint string, form url.Values) (*Tokens, error) {
	req, _ := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Tokens
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != http.StatusOK || out.AccessToken == "" {
		return nil, fmt.Errorf("sign-in failed (HTTP %d): %s", resp.StatusCode, firstNonEmpty(out.Description, out.Error, "no token returned"))
	}
	return &out.Tokens, nil
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

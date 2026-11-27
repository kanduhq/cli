package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestLoginRegistersRunsPKCEAndExchangesTheCode(t *testing.T) {
	var challenge, registeredRedirect string
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(Metadata{server.URL + "/oauth/authorize", server.URL + "/oauth/token", server.URL + "/oauth/register"})
	})
	mux.HandleFunc("/oauth/register", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name      string   `json:"client_name"`
			Redirects []string `json:"redirect_uris"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.Name != "Kandu CLI" {
			t.Errorf("registered as %q", body.Name)
		}
		registeredRedirect = body.Redirects[0]
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"client_id":"client-1"}`)
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || r.PostForm.Get("code") != "the-code" || r.PostForm.Get("client_id") != "client-1" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
			return
		}
		fmt.Fprint(w, `{"access_token":"at","refresh_token":"rt","expires_in":3600}`)
	})

	var browserSaw string
	flow := &Flow{BaseURL: server.URL, Out: io.Discard, Resource: server.URL + "/mcp/acme", Open: func(consent string) error {
		u, _ := url.Parse(consent)
		q := u.Query()
		challenge = q.Get("code_challenge")
		browserSaw = q.Get("resource") + " " + q.Get("code_challenge_method")
		go func() {
			resp, err := http.Get(q.Get("redirect_uri") + "?code=the-code&state=" + url.QueryEscape(q.Get("state")))
			if err == nil {
				body, _ := io.ReadAll(resp.Body)
				browserSaw += " " + string(body)
			}
		}()
		return nil
	}}

	clientID, tokens, err := flow.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if clientID != "client-1" || tokens.AccessToken != "at" || tokens.RefreshToken != "rt" {
		t.Fatalf("got %s %+v", clientID, tokens)
	}
	if registeredRedirect != "http://127.0.0.1/callback" {
		t.Fatalf("must register the portless loopback redirect, got %s", registeredRedirect)
	}
	if want := server.URL + "/mcp/acme S256"; browserSaw[:len(want)] != want {
		t.Fatalf("consent URL carried %q", browserSaw)
	}
}

func TestLoginRefusesARedirectWithAnotherState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"authorization_endpoint":"x","token_endpoint":"y","registration_endpoint":"z"}`)
	}))
	defer server.Close()
	flow := &Flow{BaseURL: server.URL, ClientID: "known", Out: io.Discard, Open: func(consent string) error {
		u, _ := url.Parse(consent)
		go http.Get(u.Query().Get("redirect_uri") + "?code=stolen&state=forged")
		return nil
	}}
	if _, _, err := flow.Login(context.Background()); err == nil {
		t.Fatal("a forged state must not sign in")
	}
}

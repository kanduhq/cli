package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestListFollowsNextLinksAndStopsAtTheLimit(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page[number]")
		next := "null"
		if page == "" {
			next = fmt.Sprintf("%q", server.URL+"/api/v1/acme/boards?page[number]=2&page[size]=3")
		}
		id := map[string]string{"": "a", "2": "d"}[page]
		fmt.Fprintf(w, `{"data":[{"id":"%s1","type":"boards","attributes":{"name":"x"}},{"id":"%s2","type":"boards"},{"id":"%s3","type":"boards"}],"links":{"next":%s}}`, id, id, id, next)
	}))
	defer server.Close()
	c := &Client{BaseURL: server.URL}

	all, err := c.List("/acme/boards", nil, 0)
	if err != nil || len(all) != 6 || all[3]["id"] != "d1" {
		t.Fatalf("want 6 boards across two pages, got %v (%v)", all, err)
	}
	some, _ := c.List("/acme/boards", nil, 4)
	if len(some) != 4 {
		t.Fatalf("want the limit of 4, got %d", len(some))
	}
}

func TestA401RefreshesTheTokenOnceAndA429WaitsRetryAfter(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case r.Header.Get("Authorization") == "Bearer stale":
			w.WriteHeader(http.StatusUnauthorized)
		case calls == 2:
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			fmt.Fprint(w, `{"data":{"id":"1","type":"identities","attributes":{"email_address":"a@b.c"}}}`)
		}
	}))
	defer server.Close()
	var slept time.Duration
	c := &Client{BaseURL: server.URL, CanRefresh: true, Sleep: func(d time.Duration) { slept = d },
		Token: func(refresh bool) (string, error) {
			if refresh {
				return "fresh", nil
			}
			return "stale", nil
		}}

	got, err := c.Get("/identity", nil)
	if err != nil || got["email_address"] != "a@b.c" {
		t.Fatalf("got %v, %v", got, err)
	}
	if calls != 3 || slept != 7*time.Second {
		t.Fatalf("want 3 calls and a 7s wait, got %d calls and %v", calls, slept)
	}
}

func TestAnErrorDocumentNamesTheFieldAndStatus(t *testing.T) {
	err := parseError(422, []byte(`{"errors":[{"status":"422","title":"Unprocessable Content","detail":"The title field is required.","source":{"pointer":"/title"}}]}`))
	if err.Error() != "The title field is required. (title) [HTTP 422]" {
		t.Fatalf("got %q", err)
	}
}

func TestFlattenSummarisesIncludedRelationships(t *testing.T) {
	doc := &Document{Included: []Resource{{ID: "c1", Type: "columns", Attributes: map[string]any{"name": "Up next", "color": "sky"}}}}
	flat := doc.Flatten(Resource{ID: "x", Attributes: map[string]any{"title": "T"}, Relationships: map[string]Relationship{
		"column":    {Data: []byte(`{"id":"c1","type":"columns"}`)},
		"assignees": {Data: []byte(`[{"id":"u1","type":"users"}]`)},
		"board":     {Data: []byte(`null`)},
	}})
	column := flat["column"].(map[string]any)
	if column["name"] != "Up next" || column["color"] != nil {
		t.Fatalf("column summary should carry its label only, got %v", column)
	}
	if a := flat["assignees"].([]any); len(a) != 1 || a[0].(map[string]any)["id"] != "u1" {
		t.Fatalf("assignees not included should keep their ids, got %v", flat["assignees"])
	}
	if flat["board"] != nil || flat["title"] != "T" {
		t.Fatalf("got %v", flat)
	}
}

package cli

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCardRefAcceptsNumberHashKeyAndURL(t *testing.T) {
	for ref, want := range map[string]string{"42": "42", "#42": "42", "BREW-42": "42", "brew2-7": "7", "https://k.test/acme/cards/42?x=1": "42"} {
		if got, err := cardRef(ref); err != nil || got != want {
			t.Errorf("cardRef(%q) = %q, %v; want %q", ref, got, err, want)
		}
	}
	for _, ref := range []string{"BREW-", "forty", "42a", "https://k.test/acme/boards/42"} {
		if _, err := cardRef(ref); err == nil {
			t.Errorf("cardRef(%q) should fail", ref)
		}
	}
}

func TestPickByNamePrefersExactOverPartialAndRefusesAmbiguity(t *testing.T) {
	items := []map[string]any{{"id": "1", "name": "In progress"}, {"id": "2", "name": "Progress review"}, {"id": "3", "name": "Done"}}
	if got, _ := pickByName("column", "progress review", items, "name"); got["id"] != "2" {
		t.Fatalf("exact match should win, got %v", got)
	}
	if _, err := pickByName("column", "progress", items, "name"); err == nil || !strings.Contains(err.Error(), "matches 2 columns") {
		t.Fatalf("two partial matches should be refused, got %v", err)
	}
	if got, _ := pickByName("column", "3", items, "name"); got["name"] != "Done" {
		t.Fatalf("an id should match, got %v", got)
	}
}

func TestToHTMLEscapesAndKeepsParagraphs(t *testing.T) {
	got := toHTML("a <b> & c\nnext line\n\n\nsecond")
	if got != "<p>a &lt;b&gt; &amp; c<br>next line</p><p>second</p>" {
		t.Fatalf("got %q", got)
	}
	if plain(got) != "a <b> & c\nnext line\n\nsecond" {
		t.Fatalf("plain did not round-trip: %q", plain(got))
	}
}

func TestDeliverSignsLikeStandardWebhooks(t *testing.T) {
	key := []byte("0123456789abcdef")
	var headers http.Header
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers, body = r.Header, must(io.ReadAll(r.Body))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	status := deliver(http.DefaultClient, server.URL, key, "evt_1", []byte(`{"a":1}`), time.Unix(1700000000, 0))

	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(`evt_1.1700000000.{"a":1}`))
	if status != "204" || headers.Get("webhook-id") != "evt_1" || headers.Get("webhook-timestamp") != "1700000000" ||
		headers.Get("webhook-signature") != "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)) || string(body) != `{"a":1}` {
		t.Fatalf("got %s %v %s", status, headers, body)
	}
}

func fakeKandu(t *testing.T, routes map[string]string) (*httptest.Server, *[]string) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		body, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"errors":[{"status":"404","title":"Not Found"}]}`)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	return server, &seen
}

func run(t *testing.T, server *httptest.Server, stdin string, args ...string) (string, string, int) {
	t.Helper()
	t.Setenv("KANDU_CONFIG_DIR", t.TempDir())
	var out, errOut bytes.Buffer
	env := map[string]string{"KANDU_TOKEN": "kandu_test", "KANDU_URL": server.URL, "KANDU_WORKSPACE": "acme"}
	code := Run(&Env{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut, Getenv: func(k string) string { return env[k] },
		Now: time.Now, Version: "test"}, args)
	return out.String(), errOut.String(), code
}

const identity = `{"data":{"id":"i1","type":"identities","attributes":{}},"included":[
{"id":"u-me","type":"users","attributes":{"name":"Me"},"relationships":{"workspace":{"data":{"id":"w1","type":"workspaces"}}}},
{"id":"w1","type":"workspaces","attributes":{"slug":"acme","name":"Acme"}}]}`

func TestCardListTurnsNamesIntoFilters(t *testing.T) {
	server, seen := fakeKandu(t, map[string]string{
		"GET /api/v1/identity":               identity,
		"GET /api/v1/acme/boards":            `{"data":[{"id":"b1","type":"boards","attributes":{"name":"Roadmap"}},{"id":"b2","type":"boards","attributes":{"name":"Bugs"}}]}`,
		"GET /api/v1/acme/boards/b1/columns": `{"data":[{"id":"c1","type":"columns","attributes":{"name":"Up next"}}]}`,
		"GET /api/v1/acme/cards":             `{"data":[{"id":"x","type":"cards","attributes":{"key":"BREW-1","title":"One"}}]}`,
	})

	out, errOut, code := run(t, server, "", "card", "list", "--board", "roadmap", "--column", "up next", "--assignee", "me", "--closed", "lastweek", "--fields", "key")

	if code != 0 || strings.TrimSpace(out) != `[{"key":"BREW-1"}]` {
		t.Fatalf("exit %d, out %q, err %q", code, out, errOut)
	}
	last := (*seen)[len(*seen)-1]
	for _, want := range []string{"filter%5Bboards%5D%5B%5D=b1", "filter%5Bcolumns%5D%5B%5D=c1", "filter%5Bassignees%5D%5B%5D=u-me", "filter%5Bclosed%5D=lastweek"} {
		if !strings.Contains(last, want) {
			t.Errorf("card request %q lacks %s", last, want)
		}
	}
}

func TestCardCreateSendsOneRequestPerPartAndReportsTheCard(t *testing.T) {
	card := `{"data":{"id":"x","type":"cards","attributes":{"key":"BREW-9","number":9,"title":"Ship"}}}`
	server, seen := fakeKandu(t, map[string]string{
		"GET /api/v1/identity":                  identity,
		"GET /api/v1/acme/boards":               `{"data":[{"id":"b1","type":"boards","attributes":{"name":"Roadmap"}}]}`,
		"POST /api/v1/acme/boards/b1/cards":     card,
		"POST /api/v1/acme/cards/9/assignments": ``,
		"POST /api/v1/acme/cards/9/tags":        ``,
		"GET /api/v1/acme/cards/9":              card,
	})

	out, _, code := run(t, server, "Line one\n\nLine two\n", "card", "create", "-b", "Roadmap", "-T", "Ship", "--description-file", "-", "-a", "me", "-t", "release,urgent", "--fields", "key")

	if code != 0 || strings.TrimSpace(out) != `{"key":"BREW-9"}` {
		t.Fatalf("exit %d, out %q", code, out)
	}
	tags := 0
	for _, s := range *seen {
		if s == "POST /api/v1/acme/cards/9/tags" {
			tags++
		}
	}
	if tags != 2 {
		t.Fatalf("want two tag requests, saw %v", *seen)
	}
}

func TestExitCodesTellAgentsWhatWentWrong(t *testing.T) {
	server, _ := fakeKandu(t, map[string]string{
		"GET /api/v1/acme/boards":  `{"data":[]}`,
		"GET /api/v1/acme/cards/7": `{"data":{"id":"x","type":"cards","attributes":{"key":"BREW-7","title":"Seven"}}}`,
	})
	cases := []struct {
		args []string
		code int
	}{
		{[]string{"card", "show", "seven"}, ExitUsage},
		{[]string{"card", "list", "--nope"}, ExitUsage},
		{[]string{"card", "show", "8"}, ExitNotFound},
		{[]string{"board", "show", "Missing"}, ExitNotFound},
		{[]string{"card", "delete", "7"}, ExitUsage},
	}
	for _, tc := range cases {
		if _, errOut, code := run(t, server, "", tc.args...); code != tc.code || !strings.HasPrefix(errOut, "error: ") {
			t.Errorf("%v: exit %d, want %d (stderr %q)", tc.args, code, tc.code, errOut)
		}
	}
}

func must[T any](v T, _ error) T { return v }

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

var localCommands = map[string]bool{
	"kandu commands": true, "kandu version": true, "kandu skill show": true,
	"kandu auth status": true, "kandu auth switch": true, "kandu auth logout": true, "kandu auth token": true,
}

var everyCommand = [][]string{
	{"auth", "login", "--with-token"},
	{"doctor"},
	{"board", "list"}, {"board", "show", "X"}, {"board", "create", "--name", "X"},
	{"column", "list", "-b", "X"}, {"column", "create", "-b", "X", "--name", "X"},
	{"card", "list", "-b", "X", "-c", "X", "-a", "X", "-a", "me", "-t", "X", "--unassigned", "--state", "open", "--closed", "lastweek", "--sort", "created"},
	{"card", "show", "1", "--comments"},
	{"card", "create", "-b", "X", "-T", "X", "-d", "X", "-c", "X", "-a", "X", "-t", "X", "--due", "2030-01-01", "--draft"},
	{"card", "edit", "1", "-T", "X", "-d", "X", "--due", "none"},
	{"card", "move", "1", "-b", "X", "-c", "X"}, {"card", "move", "1", "-c", "triage"},
	{"card", "close", "1"}, {"card", "reopen", "1"}, {"card", "postpone", "1"}, {"card", "resume", "1"},
	{"card", "promote", "1"}, {"card", "demote", "1"}, {"card", "watch", "1"}, {"card", "unwatch", "1"},
	{"card", "pin", "1"}, {"card", "unpin", "1"},
	{"card", "assign", "1", "X"}, {"card", "unassign", "1", "X"}, {"card", "tag", "1", "X"}, {"card", "untag", "1", "X"},
	{"card", "delete", "1", "--yes"},
	{"comment", "list", "1"}, {"comment", "add", "1", "X"},
	{"step", "list", "1"}, {"step", "add", "1", "X"}, {"step", "check", "1", "1"}, {"step", "uncheck", "1", "1"},
	{"page", "list"}, {"page", "list", "-b", "X", "--archived"}, {"page", "show", "abc"},
	{"page", "create", "-b", "X", "-T", "X", "--body", "X"}, {"page", "rename", "abc", "X"}, {"page", "move", "abc", "-b", "X"},
	{"page", "pin", "abc"}, {"page", "unpin", "abc"}, {"page", "publish", "abc"}, {"page", "unpublish", "abc"},
	{"page", "archive", "abc"}, {"page", "restore", "abc"},
	{"search", "X"}, {"search", "--pages", "X"},
	{"notification", "list", "--all"}, {"notification", "read", "--all"}, {"notification", "read", "00000000-0000-4000-8000-000000000000"},
	{"listen", "-b", "X", "--max", "1", "--forward-to", "FORWARD"},
	{"api", "/{workspace}/tags"},
	{"skill", "install", "--dir", "SKILLS"},
}

func TestEveryCommandCallsOnlyEndpointsKanduDocuments(t *testing.T) {
	endpoints := loadEndpoints(t)
	server, seen := genericKandu(t)
	forward := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer forward.Close()

	ran := map[string]bool{}
	for _, args := range everyCommand {
		args = append([]string{}, args...)
		for i, a := range args {
			args[i] = strings.NewReplacer("FORWARD", forward.URL, "SKILLS", t.TempDir()).Replace(a)
		}
		stdin := ""
		if args[0] == "auth" {
			args = append(args, "--url", server.URL)
			stdin = "kandu_test"
		}
		if _, errOut, code := run(t, server, stdin, args...); code != 0 {
			t.Errorf("kandu %s: exit %d: %s", strings.Join(args, " "), code, errOut)
		}
		ran[commandOf(args)] = true
	}

	for _, entry := range catalog(Root()) {
		name := entry["command"].(string)
		if !ran[name] && !localCommands[name] {
			t.Errorf("%s is not exercised here; add it to everyCommand", name)
		}
	}

	var undocumented []string
	for _, request := range *seen {
		method, path, _ := strings.Cut(request, " ")
		path, _, _ = strings.Cut(path, "?")
		if !strings.HasPrefix(path, "/api/v1/") {
			continue
		}
		if !endpoints.has(strings.ToLower(method), strings.TrimPrefix(path, "/api/v1")) {
			undocumented = append(undocumented, method+" "+path)
		}
	}
	sort.Strings(undocumented)
	if len(undocumented) > 0 {
		t.Errorf("requests to endpoints Kandu's spec does not have:\n  %s", strings.Join(compact(undocumented), "\n  "))
	}
}

func commandOf(args []string) string {
	cmd := Root()
	for _, a := range args {
		next := cmd.find(a)
		if next == nil {
			break
		}
		cmd = next
	}
	return "kandu " + cmd.Path()
}

type endpointSet []struct {
	pattern *regexp.Regexp
	methods map[string]bool
}

func (s endpointSet) has(method, path string) bool {
	for _, e := range s {
		if e.methods[method] && e.pattern.MatchString(path) {
			return true
		}
	}
	return false
}

func loadEndpoints(t *testing.T) endpointSet {
	t.Helper()
	var data []byte
	var err error
	source := os.Getenv("KANDU_OPENAPI")
	switch {
	case strings.HasPrefix(source, "http://"), strings.HasPrefix(source, "https://"):
		var resp *http.Response
		if resp, err = http.Get(source); err == nil {
			data, err = io.ReadAll(resp.Body)
			resp.Body.Close()
		}
	case source != "":
		data, err = os.ReadFile(source)
	default:
		data, err = os.ReadFile("testdata/endpoints.json")
	}
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string][]string{}
	if source != "" {
		var spec struct {
			Paths map[string]map[string]json.RawMessage `json:"paths"`
		}
		if err := json.Unmarshal(data, &spec); err != nil {
			t.Fatal(err)
		}
		for p, ops := range spec.Paths {
			for m := range ops {
				paths[p] = append(paths[p], m)
			}
		}
	} else if err := json.Unmarshal(data, &paths); err != nil {
		t.Fatal(err)
	}
	var set endpointSet
	param := regexp.MustCompile(`\\\{[^}]+\\\}`)
	for p, methods := range paths {
		e := struct {
			pattern *regexp.Regexp
			methods map[string]bool
		}{regexp.MustCompile("^" + param.ReplaceAllString(regexp.QuoteMeta(p), "[^/]+") + "$"), map[string]bool{}}
		for _, m := range methods {
			e.methods[m] = true
		}
		set = append(set, e)
	}
	if len(set) == 0 {
		t.Fatal("no endpoints loaded")
	}
	return set
}

func genericKandu(t *testing.T) (*httptest.Server, *[]string) {
	var mu sync.Mutex
	var seen []string
	n := 0
	resource := func() string {
		n++
		return fmt.Sprintf(`{"id":"00000000-0000-4000-8000-%012d","type":"things","attributes":{"name":"X","title":"X","content":"X","number":1,"key":"K-1","position":1,"code":"abc","slug":"acme","email_address":"x@example.com","created_at":"%s"},"relationships":{"board":{"data":{"id":"00000000-0000-4000-9000-000000000000","type":"boards"}}}}`,
			n, time.Now().UTC().Format(time.RFC3339))
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		path := strings.TrimPrefix(r.URL.Path, "/api/v1")
		segments := strings.Split(strings.Trim(path, "/"), "/")
		var body bytes.Buffer
		switch {
		case r.URL.Path == "/.well-known/oauth-authorization-server":
			body.WriteString(`{"authorization_endpoint":"a","token_endpoint":"b","registration_endpoint":"c"}`)
		case path == "/identity":
			body.WriteString(identity)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Method == http.MethodGet && (len(segments)%2 == 0 || path == "/acme/search/pages"):
			fmt.Fprintf(&body, `{"data":[%s],"links":{"next":null}}`, resource())
		default:
			fmt.Fprintf(&body, `{"data":%s}`, resource())
		}
		w.Write(body.Bytes())
	}))
	t.Cleanup(server.Close)
	return server, &seen
}

func compact(list []string) []string {
	var out []string
	for i, s := range list {
		if i == 0 || s != list[i-1] {
			out = append(out, s)
		}
	}
	return out
}

package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/kanduhq/cli/internal/auth"
	"github.com/kanduhq/cli/internal/config"
	"github.com/kanduhq/cli/skills"
)

func apiCommand() *Command {
	return &Command{Name: "api", Args: "<path>", MinArgs: 1, Summary: "Call any Kandu API endpoint, signed in as you.",
		Long: `Call any Kandu API endpoint and print the JSON response.

The path is relative to /api/v1. {workspace} in it becomes your workspace's
slug. Use this for anything the other commands don't cover.`,
		Flags: []Flag{
			{Name: "method", Short: "X", Value: "method", Usage: "HTTP method (default GET, or POST when a body is given)."},
			{Name: "field", Short: "F", Value: "key=value", Usage: "Add a JSON body field. Values true, false, null and numbers are typed. Repeatable.", Repeats: true},
			{Name: "input", Value: "path", Usage: "Read the JSON body from a file, or - for stdin."},
			{Name: "query", Short: "q", Value: "key=value", Usage: "Add a query parameter. Repeatable.", Repeats: true},
		},
		Examples: []string{
			"kandu api /{workspace}/tags",
			"kandu api /{workspace}/boards -q sort=name -q include=columns",
			"kandu api -X PATCH /{workspace}/cards/42 -F due_on=2026-12-24",
			"kandu api /identity -q include=users.workspace",
		},
		Run: func(c *Ctx) error {
			client, err := c.Client()
			if err != nil {
				return err
			}
			path := c.Args[0]
			if strings.Contains(path, "{workspace}") {
				if client, err = c.WorkspaceClient(); err != nil {
					return err
				}
				path = strings.ReplaceAll(path, "{workspace}", url.PathEscape(client.Workspace))
			}
			path = "/" + strings.TrimPrefix(strings.TrimPrefix(path, "/api/v1"), "/")
			query := url.Values{}
			for _, pair := range c.Flags.strings["query"] {
				k, v, _ := strings.Cut(pair, "=")
				query.Add(k, v)
			}
			var body any
			if input := c.Flags.String("input"); input != "" {
				var data []byte
				if input == "-" {
					data, err = io.ReadAll(c.Stdin)
				} else {
					data, err = os.ReadFile(input)
				}
				if err != nil {
					return err
				}
				if err := json.Unmarshal(data, &body); err != nil {
					return usagef("--input is not JSON: %v", err)
				}
			}
			if fields := c.Flags.strings["field"]; len(fields) > 0 {
				m := map[string]any{}
				for _, pair := range fields {
					k, v, ok := strings.Cut(pair, "=")
					if !ok {
						return usagef("-F takes key=value, got %q", pair)
					}
					var typed any
					if json.Unmarshal([]byte(v), &typed) != nil || strings.HasPrefix(v, "\"") || strings.ContainsAny(v, "[{") {
						typed = v
					}
					m[k] = typed
				}
				body = m
			}
			method := strings.ToUpper(c.Flags.String("method"))
			if method == "" {
				method = http.MethodGet
				if body != nil {
					method = http.MethodPost
				}
			}
			raw, err := client.Raw(method, path, query, body)
			if err != nil {
				return err
			}
			if len(raw) == 0 {
				return c.Done(nil, fmt.Sprintf("%s %s: done.", method, path))
			}
			var doc any
			if err := json.Unmarshal(raw, &doc); err != nil {
				_, err = c.Stdout.Write(raw)
				return err
			}
			return c.printJSON(doc)
		}}
}

func skillCommand() *Command {
	return &Command{Name: "skill", Summary: "Teach your coding agent to use Kandu.", Sub: []*Command{
		{Name: "install", Summary: "Install the Kandu skill for Amp, Claude Code, Codex and other agents.",
			Long: `Install the Kandu agent skill, a SKILL.md that teaches coding agents how to
use this CLI: finding work, triaging, turning notes into cards, and more.

By default it goes to ~/.agents/skills/kandu, which Amp, Codex and other
agents read, and ~/.claude/skills/kandu for Claude Code. With --project it
goes under the current directory instead, so the whole team gets it.`,
			Flags: []Flag{
				{Name: "project", Bool: true, Usage: "Install into this project (.agents/skills and .claude/skills)."},
				{Name: "dir", Value: "path", Usage: "Install into this skills directory only."},
			},
			Examples: []string{"kandu skill install", "kandu skill install --project"},
			Run: func(c *Ctx) error {
				var roots []string
				switch {
				case c.Flags.String("dir") != "":
					roots = []string{c.Flags.String("dir")}
				case c.Flags.Bool("project"):
					roots = []string{filepath.Join(".agents", "skills"), filepath.Join(".claude", "skills")}
				default:
					home, err := os.UserHomeDir()
					if err != nil {
						return err
					}
					roots = []string{filepath.Join(home, ".agents", "skills"), filepath.Join(home, ".claude", "skills")}
				}
				var written []string
				for _, root := range roots {
					dir := filepath.Join(root, "kandu")
					if err := os.MkdirAll(dir, 0o755); err != nil {
						return err
					}
					file := filepath.Join(dir, "SKILL.md")
					if err := os.WriteFile(file, skills.Kandu, 0o644); err != nil {
						return err
					}
					written = append(written, file)
				}
				return c.Done(map[string]any{"installed": written}, "Installed the Kandu skill:\n  "+strings.Join(written, "\n  "))
			}},
		{Name: "show", Summary: "Print the skill, to read it or pipe it elsewhere.", Run: func(c *Ctx) error {
			_, err := c.Stdout.Write(skills.Kandu)
			return err
		}},
	}}
}

func doctorCommand() *Command {
	return &Command{Name: "doctor", Summary: "Check the install, sign-in and connection to Kandu.",
		Examples: []string{"kandu doctor"},
		Run: func(c *Ctx) error {
			type check struct {
				Check  string `json:"check"`
				OK     bool   `json:"ok"`
				Detail string `json:"detail"`
			}
			var checks []check
			add := func(name string, err error, detail string) bool {
				if err != nil {
					detail = err.Error()
				}
				checks = append(checks, check{name, err == nil, detail})
				return err == nil
			}
			add("Version", nil, c.Version)
			_, err := c.Config()
			add("Config", err, config.Path())
			client, err := c.Client()
			source := "saved sign-in"
			if c.Getenv("KANDU_TOKEN") != "" {
				source = "KANDU_TOKEN"
			}
			if add("Credentials", err, source) {
				_, err = auth.Discover(c.httpClient(), client.BaseURL)
				if add("Kandu reachable", err, client.BaseURL) {
					identity, err := client.Get("/identity", nil)
					if add("Signed in", err, str(identity["email_address"])) {
						client, err = c.WorkspaceClient()
						if err == nil {
							_, err = client.List(client.WS("/boards"), nil, 1)
						}
						ws := ""
						if client != nil {
							ws = client.Workspace
						}
						add("Workspace", err, ws)
					}
				}
			}
			failed := false
			for _, ch := range checks {
				failed = failed || !ch.OK
			}
			if c.JSON() {
				if err := c.printJSON(checks); err != nil {
					return err
				}
			} else {
				for _, ch := range checks {
					mark := "✓"
					if !ch.OK {
						mark = "✗"
					}
					fmt.Fprintf(c.Stdout, "%s %-16s %s\n", mark, ch.Check, ch.Detail)
				}
			}
			if failed {
				return fmt.Errorf("%w%s", errSilent, "")
			}
			return nil
		}}
}

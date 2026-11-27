package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/kanduhq/cli/internal/api"
	"github.com/kanduhq/cli/internal/auth"
	"github.com/kanduhq/cli/internal/config"
)

const (
	ExitOK         = 0
	ExitError      = 1
	ExitUsage      = 2
	ExitNotFound   = 3
	ExitAuth       = 4
	ExitValidation = 5
)

type Env struct {
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	Getenv      func(string) string
	IsTerminal  bool
	StdinIsTerm bool
	HTTP        *http.Client
	OpenBrowser func(string) error
	Now         func() time.Time
	Version     string
}

type Ctx struct {
	*Env
	Cmd    *Command
	Flags  Values
	Args   []string
	cfg    *config.Config
	client *api.Client
}

func (c *Ctx) JSON() bool {
	return c.Flags.Bool("json") || c.Flags.Has("fields") || !c.IsTerminal || c.Getenv("KANDU_AGENT") != ""
}

func (c *Ctx) Interactive() bool {
	return c.IsTerminal && c.StdinIsTerm && c.Getenv("KANDU_AGENT") == "" && c.Getenv("CI") == ""
}

func (c *Ctx) Config() (*config.Config, error) {
	if c.cfg == nil {
		cfg, err := config.Load()
		if err != nil {
			return nil, fmt.Errorf("could not read %s: %w", config.Path(), err)
		}
		c.cfg = cfg
	}
	return c.cfg, nil
}

func (c *Ctx) ProfileName() (string, error) {
	cfg, err := c.Config()
	if err != nil {
		return "", err
	}
	if name := firstNonEmpty(c.Flags.String("profile"), c.Getenv("KANDU_PROFILE")); name != "" {
		if _, ok := cfg.Profiles[name]; !ok {
			return "", usagef("no saved sign-in called %q; run `kandu auth status` to see them", name)
		}
		return name, nil
	}
	return cfg.Current, nil
}

func (c *Ctx) Profile() (*config.Profile, error) {
	name, err := c.ProfileName()
	if err != nil {
		return nil, err
	}
	cfg, _ := c.Config()
	return cfg.Profiles[name], nil
}

var errNotSignedIn = &api.Error{Status: http.StatusUnauthorized, Detail: "not signed in; run `kandu auth login`, or set KANDU_TOKEN"}

func (c *Ctx) Client() (*api.Client, error) {
	if c.client != nil {
		return c.client, nil
	}
	profile, err := c.Profile()
	if err != nil {
		return nil, err
	}
	client := &api.Client{HTTP: c.HTTP, UserAgent: "kandu-cli/" + c.Version}
	if token := c.Getenv("KANDU_TOKEN"); token != "" {
		client.BaseURL = firstNonEmpty(c.Getenv("KANDU_URL"), urlOf(profile))
		if client.BaseURL == "" {
			return nil, usagef("KANDU_TOKEN is set but not KANDU_URL; set KANDU_URL to your Kandu address")
		}
		client.Token = func(bool) (string, error) { return token, nil }
		if profile != nil && strings.TrimRight(profile.URL, "/") == strings.TrimRight(client.BaseURL, "/") {
			client.Workspace = profile.Workspace
		}
	} else {
		if profile == nil {
			return nil, errNotSignedIn
		}
		client.BaseURL = profile.URL
		client.Workspace = profile.Workspace
		client.CanRefresh = profile.RefreshToken != ""
		client.Token = func(refresh bool) (string, error) { return c.profileToken(profile, refresh) }
	}
	if ws := firstNonEmpty(c.Flags.String("workspace"), c.Getenv("KANDU_WORKSPACE")); ws != "" {
		client.Workspace = ws
	}
	c.client = client
	return client, nil
}

func (c *Ctx) WorkspaceClient() (*api.Client, error) {
	client, err := c.Client()
	if err != nil {
		return nil, err
	}
	if client.Workspace == "" {
		slug, err := c.onlyWorkspace(client)
		if err != nil {
			return nil, err
		}
		client.Workspace = slug
	}
	return client, nil
}

func (c *Ctx) onlyWorkspace(client *api.Client) (string, error) {
	memberships, err := memberships(client)
	if err != nil {
		return "", err
	}
	if len(memberships) == 1 {
		return memberships[0].Slug, nil
	}
	return "", usagef("this token reaches %d workspaces; pass --workspace <slug> or set KANDU_WORKSPACE (see `kandu auth status`)", len(memberships))
}

func (c *Ctx) profileToken(p *config.Profile, refresh bool) (string, error) {
	if p.RefreshToken == "" {
		if p.Token == "" {
			return "", errNotSignedIn
		}
		return p.Token, nil
	}
	if !refresh && p.AccessToken != "" && c.Now().Before(p.ExpiresAt.Add(-time.Minute)) {
		return p.AccessToken, nil
	}
	tokens, err := auth.Refresh(c.httpClient(), p.URL, p.ClientID, p.RefreshToken)
	if err != nil {
		return "", &api.Error{Status: http.StatusUnauthorized, Detail: "your sign-in has expired or was revoked; run `kandu auth login` again (" + err.Error() + ")"}
	}
	p.AccessToken, p.RefreshToken, p.ExpiresAt = tokens.AccessToken, firstNonEmpty(tokens.RefreshToken, p.RefreshToken), tokens.ExpiresAt(c.Now())
	cfg, _ := c.Config()
	if err := cfg.Save(); err != nil {
		return "", err
	}
	return p.AccessToken, nil
}

func (c *Ctx) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c *Ctx) Confirm(question string) error {
	if c.Flags.Bool("yes") {
		return nil
	}
	if !c.Interactive() {
		return usagef("%s needs --yes when not run in a terminal", "`kandu "+c.Cmd.Path()+"`")
	}
	fmt.Fprintf(c.Stderr, "%s [y/N] ", question)
	line, _ := bufio.NewReader(c.Stdin).ReadString('\n')
	if answer := strings.ToLower(strings.TrimSpace(line)); answer != "y" && answer != "yes" {
		return errors.Join(errSilent, errors.New("cancelled"))
	}
	return nil
}

func (c *Ctx) Prompt(question string) (string, error) {
	if !c.Interactive() {
		return "", usagef("%s", question)
	}
	fmt.Fprintf(c.Stderr, "%s ", question)
	line, err := bufio.NewReader(c.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (c *Ctx) Text(name string) (string, bool, error) {
	if c.Flags.Has(name) {
		return c.Flags.String(name), true, nil
	}
	path := c.Flags.String(name + "-file")
	if path == "" {
		return "", false, nil
	}
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(c.Stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return "", false, err
	}
	return strings.TrimRight(string(data), "\n"), true, nil
}

func urlOf(p *config.Profile) string {
	if p == nil {
		return ""
	}
	return p.URL
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func exitCode(err error) int {
	var usage *UsageError
	var apiErr *api.Error
	switch {
	case errors.As(err, &usage):
		return ExitUsage
	case errors.As(err, &apiErr):
		switch apiErr.Status {
		case http.StatusNotFound:
			return ExitNotFound
		case http.StatusUnauthorized, http.StatusForbidden:
			return ExitAuth
		case http.StatusUnprocessableEntity, http.StatusConflict:
			return ExitValidation
		}
	}
	return ExitError
}

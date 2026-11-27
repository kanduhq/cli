package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kanduhq/cli/internal/api"
	"github.com/kanduhq/cli/internal/auth"
	"github.com/kanduhq/cli/internal/config"
)

func authCommand() *Command {
	return &Command{Name: "auth", Summary: "Sign in, sign out and switch between saved sign-ins.", Sub: []*Command{
		{
			Name:    "login",
			Summary: "Sign in to Kandu in your browser, or with an access token.",
			Long: `Sign in to Kandu.

By default this opens Kandu in your browser, where you choose a workspace and
whether the CLI may only read or also make changes. Your actions then show in
Kandu as yours, marked "via Kandu CLI". The CLI renews the sign-in itself; you
sign in again only after 30 days without using it.

With --with-token, it reads an access token (kandu_…) from stdin instead.
Make one in Kandu under Settings → Access tokens.

Agents and CI can skip signing in: set KANDU_TOKEN and KANDU_URL instead.`,
			Flags: []Flag{
				{Name: "url", Value: "url", Usage: "Your Kandu address, such as https://kandu.example.com. Also read from KANDU_URL."},
				{Name: "with-token", Bool: true, Usage: "Read an access token from stdin instead of opening a browser."},
				{Name: "no-browser", Bool: true, Usage: "Print the sign-in link without trying to open a browser."},
			},
			Examples: []string{
				"kandu auth login --url https://kandu.example.com",
				"kandu auth login --workspace acme",
				"echo \"$KANDU_TOKEN\" | kandu auth login --url https://kandu.example.com --with-token",
			},
			Run: authLogin,
		},
		{Name: "status", Summary: "Show your saved sign-ins and which one is in use.", Run: authStatus},
		{Name: "switch", Args: "<profile>", MinArgs: 1, Summary: "Use another saved sign-in.", Run: authSwitch},
		{Name: "logout", Args: "[profile]", MaxArgs: 1, Summary: "Forget a saved sign-in on this machine.", Run: authLogout},
		{Name: "token", Summary: "Print the access token in use, for curl and scripts.", Run: authToken},
	}}
}

func authLogin(c *Ctx) error {
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	current, _ := c.Profile()
	base := firstNonEmpty(c.Flags.String("url"), c.Getenv("KANDU_URL"), urlOf(current))
	if base == "" {
		if base, err = c.Prompt("Kandu address (such as https://kandu.example.com):"); err != nil {
			return usagef("pass --url with your Kandu address, or set KANDU_URL")
		}
	}
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return usagef("%q is not a web address", base)
	}
	base = strings.TrimRight(parsed.Scheme+"://"+parsed.Host+parsed.Path, "/")
	workspace := firstNonEmpty(c.Flags.String("workspace"), c.Getenv("KANDU_WORKSPACE"))

	profile := &config.Profile{URL: base}
	if c.Flags.Bool("with-token") {
		data, err := io.ReadAll(io.LimitReader(c.Stdin, 4096))
		if err != nil {
			return err
		}
		profile.Token = strings.TrimSpace(string(data))
		if profile.Token == "" {
			return usagef("no token on stdin; pipe one in, such as `echo $KANDU_TOKEN | kandu auth login --with-token`")
		}
	} else {
		clientID := ""
		for _, p := range cfg.Profiles {
			if p.URL == base && p.ClientID != "" {
				clientID = p.ClientID
			}
		}
		flow := &auth.Flow{BaseURL: base, HTTP: c.HTTP, ClientID: clientID, Out: c.Stderr}
		if workspace != "" {
			flow.Resource = base + "/mcp/" + url.PathEscape(workspace)
		}
		if !c.Flags.Bool("no-browser") {
			flow.Open = c.OpenBrowser
		}
		clientID, tokens, err := flow.Login(context.Background())
		if err != nil {
			return err
		}
		profile.ClientID, profile.AccessToken, profile.RefreshToken = clientID, tokens.AccessToken, tokens.RefreshToken
		profile.ExpiresAt = tokens.ExpiresAt(c.Now())
	}

	token := firstNonEmpty(profile.AccessToken, profile.Token)
	client := &api.Client{BaseURL: base, HTTP: c.HTTP, UserAgent: "kandu-cli/" + c.Version, Token: func(bool) (string, error) { return token, nil }}
	identity, err := client.Get("/identity", nil)
	if err != nil {
		return fmt.Errorf("Kandu did not accept the sign-in: %w", err)
	}
	reachable, err := memberships(client)
	if err != nil {
		return err
	}
	switch {
	case len(reachable) == 0:
		return &api.Error{Status: http.StatusForbidden, Detail: "this sign-in reaches no workspace"}
	case workspace != "":
		found := false
		for _, m := range reachable {
			found = found || m.Slug == workspace
		}
		if !found {
			return &api.Error{Status: http.StatusNotFound, Detail: fmt.Sprintf("this sign-in cannot reach workspace %q", workspace)}
		}
	case len(reachable) == 1:
		workspace = reachable[0].Slug
	default:
		slugs := make([]string, len(reachable))
		for i, m := range reachable {
			slugs[i] = m.Slug
		}
		if workspace, err = c.Prompt(fmt.Sprintf("Which workspace? (%s):", strings.Join(slugs, ", "))); err != nil || workspace == "" {
			return usagef("this token reaches several workspaces (%s); pass --workspace", strings.Join(slugs, ", "))
		}
	}
	profile.Workspace = workspace
	profile.Email = str(identity["email_address"])
	for _, m := range reachable {
		if m.Slug == workspace {
			profile.UserID = m.ID
		}
	}

	name := firstNonEmpty(c.Flags.String("profile"), workspace)
	if existing, ok := cfg.Profiles[name]; ok && existing.URL != base && c.Flags.String("profile") == "" {
		name = workspace + "@" + parsed.Host
	}
	cfg.Profiles[name] = profile
	cfg.Current = name
	if err := cfg.Save(); err != nil {
		return err
	}
	return c.Done(map[string]any{"profile": name, "url": base, "workspace": workspace, "email_address": profile.Email, "method": profile.Method()},
		fmt.Sprintf("Signed in to %s as %s, workspace %s.", base, profile.Email, workspace))
}

func authStatus(c *Ctx) error {
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	current, err := c.ProfileName()
	if err != nil {
		return err
	}
	var rows []map[string]any
	if token := c.Getenv("KANDU_TOKEN"); token != "" {
		rows = append(rows, map[string]any{"profile": "KANDU_TOKEN", "current": true, "url": firstNonEmpty(c.Getenv("KANDU_URL"), urlOf(cfg.Profiles[current])), "workspace": c.Getenv("KANDU_WORKSPACE"), "method": "env"})
		current = ""
	}
	for _, name := range cfg.Names() {
		p := cfg.Profiles[name]
		row := map[string]any{"profile": name, "current": name == current, "url": p.URL, "workspace": p.Workspace, "email_address": p.Email, "method": p.Method()}
		if p.RefreshToken != "" {
			row["access_expires_at"] = p.ExpiresAt.Format(time.RFC3339)
		}
		rows = append(rows, row)
	}
	if !c.JSON() && len(rows) == 0 {
		return &api.Error{Status: http.StatusUnauthorized, Detail: "not signed in; run `kandu auth login`, or set KANDU_TOKEN and KANDU_URL"}
	}
	return c.List(rows, []Column{
		{Header: "", Value: func(m map[string]any) string {
			if m["current"] == true {
				return "*"
			}
			return ""
		}},
		col("Profile", "profile"), col("Workspace", "workspace"), col("Email", "email_address"), col("Signed in with", "method"), col("URL", "url"),
	}, "")
}

func authSwitch(c *Ctx) error {
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	name := c.Args[0]
	if _, ok := cfg.Profiles[name]; !ok {
		return usagef("no saved sign-in called %q; saved: %s", name, strings.Join(cfg.Names(), ", "))
	}
	cfg.Current = name
	if err := cfg.Save(); err != nil {
		return err
	}
	return c.Done(map[string]any{"profile": name}, "Now using "+name+".")
}

func authLogout(c *Ctx) error {
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	name := cfg.Current
	if len(c.Args) > 0 {
		name = c.Args[0]
	}
	p, ok := cfg.Profiles[name]
	if !ok {
		return usagef("no saved sign-in called %q", name)
	}
	delete(cfg.Profiles, name)
	if cfg.Current == name {
		cfg.Current = ""
		if names := cfg.Names(); len(names) > 0 {
			cfg.Current = names[0]
		}
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	return c.Done(map[string]any{"profile": name, "current": cfg.Current},
		fmt.Sprintf("Signed out of %s on this machine. To revoke the access too, delete it under Settings → Access tokens at %s.", name, p.URL))
}

func authToken(c *Ctx) error {
	client, err := c.Client()
	if err != nil {
		return err
	}
	token, err := client.Token(false)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.Stdout, token)
	return nil
}

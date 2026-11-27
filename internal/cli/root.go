package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kanduhq/cli/internal/api"
)

func Root() *Command {
	root := &Command{
		Name:    "kandu",
		Summary: "Work with Kandu from the terminal.",
		Long: `Work with Kandu boards, cards and pages from the terminal.

Output is a table in a terminal and JSON when piped, so scripts and agents
get JSON without asking. Errors go to stderr with a non-zero exit code.`,
		Examples: []string{
			"kandu auth login",
			"kandu card list --assignee me",
			"kandu card create --board Roadmap --title \"Fix the sign-in redirect\"",
			"kandu card close BREW-42",
		},
		Sub: []*Command{
			authCommand(),
			boardCommand(),
			columnCommand(),
			cardCommand(),
			commentCommand(),
			stepCommand(),
			pageCommand(),
			searchCommand(),
			notificationCommand(),
			listenCommand(),
			apiCommand(),
			skillCommand(),
			doctorCommand(),
			{Name: "commands", Summary: "List every command, with its flags, for agents.", MaxArgs: 0, Run: func(c *Ctx) error {
				if c.JSON() {
					return c.printJSON(catalog(c.Cmd.parent))
				}
				for _, entry := range catalog(c.Cmd.parent) {
					fmt.Fprintf(c.Stdout, "%-36s %s\n", strings.TrimSpace(entry["command"].(string)+" "+entry["args"].(string)), entry["summary"])
				}
				return nil
			}},
			{Name: "version", Summary: "Print the version.", Run: func(c *Ctx) error {
				return c.Done(map[string]any{"version": c.Version}, "kandu "+c.Version)
			}},
		},
	}
	root.link()
	return root
}

func Run(env *Env, args []string) int {
	root := Root()
	cmd := root
	for len(args) > 0 {
		next := cmd.find(args[0])
		if next == nil {
			break
		}
		cmd, args = next, args[1:]
	}
	if len(args) > 0 && (args[0] == "--version") && cmd == root {
		fmt.Fprintln(env.Stdout, "kandu "+env.Version)
		return ExitOK
	}

	values, positional, err := parse(cmd, args)
	if err == nil && values.Bool("help") {
		fmt.Fprint(env.Stdout, help(cmd))
		return ExitOK
	}
	if err == nil && cmd.Run == nil {
		if len(positional) > 0 {
			err = usagef("unknown command %q for `kandu %s`", positional[0], strings.TrimSpace(cmd.Path()))
		} else {
			fmt.Fprint(env.Stdout, help(cmd))
			return ExitOK
		}
	}
	if err == nil && len(positional) < cmd.MinArgs {
		err = usagef("`kandu %s` needs %s", cmd.Path(), cmd.Args)
	}
	if err == nil && cmd.MaxArgs >= 0 && len(positional) > max(cmd.MaxArgs, cmd.MinArgs) {
		err = usagef("`kandu %s` takes %s, got %d arguments", cmd.Path(), orNone(cmd.Args), len(positional))
	}
	if err == nil {
		err = cmd.Run(&Ctx{Env: env, Cmd: cmd, Flags: values, Args: positional})
	}
	if err == nil {
		return ExitOK
	}
	if !errors.Is(err, errSilent) {
		fmt.Fprintln(env.Stderr, "error: "+err.Error())
		var apiErr *api.Error
		if errors.As(err, &apiErr) && apiErr.Status == 401 && err != error(errNotSignedIn) && !strings.Contains(apiErr.Detail, "kandu auth login") {
			if env.Getenv("KANDU_TOKEN") != "" {
				fmt.Fprintln(env.Stderr, "Kandu rejected KANDU_TOKEN: it may be mistyped, expired or revoked.")
			} else {
				fmt.Fprintln(env.Stderr, "Your sign-in was rejected. Run `kandu auth login` to sign in again.")
			}
		}
		if errors.As(err, &apiErr) && apiErr.Status == 403 && strings.Contains(apiErr.Error(), "ability") {
			fmt.Fprintln(env.Stderr, "This sign-in may not do that. If you chose Read only, run `kandu auth login` again and choose Full access, or use a token with the scope this needs.")
		}
		var usage *UsageError
		if errors.As(err, &usage) && cmd != root {
			fmt.Fprintf(env.Stderr, "Run `kandu %s --help` for usage.\n", strings.TrimSpace(cmd.Path()))
		}
	} else if msg := strings.TrimSpace(err.Error()); msg != "" {
		fmt.Fprintln(env.Stderr, msg)
	}
	return exitCode(err)
}

func orNone(args string) string {
	if args == "" {
		return "no arguments"
	}
	return args
}

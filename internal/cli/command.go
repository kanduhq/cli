package cli

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type Flag struct {
	Name    string `json:"name"`
	Short   string `json:"short,omitempty"`
	Value   string `json:"value,omitempty"`
	Usage   string `json:"usage"`
	Bool    bool   `json:"boolean,omitempty"`
	Repeats bool   `json:"repeatable,omitempty"`
}

type Command struct {
	Name     string           `json:"name"`
	Aliases  []string         `json:"aliases,omitempty"`
	Args     string           `json:"args,omitempty"`
	Summary  string           `json:"summary"`
	Long     string           `json:"description,omitempty"`
	Examples []string         `json:"examples,omitempty"`
	Flags    []Flag           `json:"flags,omitempty"`
	Sub      []*Command       `json:"commands,omitempty"`
	MinArgs  int              `json:"-"`
	MaxArgs  int              `json:"-"`
	Run      func(*Ctx) error `json:"-"`
	parent   *Command
}

func (c *Command) Path() string {
	if c.parent == nil || c.parent.parent == nil {
		return c.Name
	}
	return c.parent.Path() + " " + c.Name
}

func (c *Command) find(name string) *Command {
	for _, sub := range c.Sub {
		if sub.Name == name {
			return sub
		}
		for _, alias := range sub.Aliases {
			if alias == name {
				return sub
			}
		}
	}
	return nil
}

func (c *Command) link() {
	for _, sub := range c.Sub {
		sub.parent = c
		sub.link()
	}
}

func (c *Command) allFlags() []Flag {
	flags := append([]Flag{}, c.Flags...)
	return append(flags, globalFlags...)
}

var globalFlags = []Flag{
	{Name: "json", Bool: true, Usage: "Print JSON. This is the default when output is not a terminal."},
	{Name: "fields", Value: "list", Usage: "Comma-separated fields to keep in JSON output, such as key,title."},
	{Name: "workspace", Short: "w", Value: "slug", Usage: "Workspace to use instead of the signed-in one."},
	{Name: "profile", Value: "name", Usage: "Saved sign-in to use. Defaults to the current one."},
	{Name: "help", Short: "h", Bool: true, Usage: "Show help for a command."},
}

type UsageError struct{ msg string }

func (e *UsageError) Error() string { return e.msg }

func usagef(format string, args ...any) error { return &UsageError{fmt.Sprintf(format, args...)} }

type Values struct {
	strings map[string][]string
	bools   map[string]bool
}

func (v Values) String(name string) string {
	if vals := v.strings[name]; len(vals) > 0 {
		return vals[len(vals)-1]
	}
	return ""
}

func (v Values) List(name string) []string {
	var out []string
	for _, val := range v.strings[name] {
		for _, part := range strings.Split(val, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func (v Values) Has(name string) bool {
	_, s := v.strings[name]
	return s || v.bools[name]
}

func (v Values) Bool(name string) bool { return v.bools[name] }

func (v Values) Int(name string, fallback int) (int, error) {
	raw := v.String(name)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, usagef("--%s must be a whole number, got %q", name, raw)
	}
	return n, nil
}

func parse(cmd *Command, args []string) (Values, []string, error) {
	flags := cmd.allFlags()
	lookup := func(name string) (Flag, bool) {
		for _, f := range flags {
			if f.Name == name || (f.Short != "" && f.Short == name) {
				return f, true
			}
		}
		return Flag{}, false
	}
	vals := Values{strings: map[string][]string{}, bools: map[string]bool{}}
	var positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" || isNumber(arg) {
			positional = append(positional, arg)
			continue
		}
		name := strings.TrimLeft(arg, "-")
		value, hasValue := "", false
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name, value, hasValue = name[:eq], name[eq+1:], true
		}
		f, ok := lookup(name)
		if !ok {
			return vals, nil, usagef("unknown flag %s for `kandu %s`", arg, cmd.Path())
		}
		if f.Bool {
			vals.bools[f.Name] = !hasValue || value == "true" || value == "1"
			continue
		}
		if !hasValue {
			if i+1 >= len(args) {
				return vals, nil, usagef("flag --%s needs a value", f.Name)
			}
			i++
			value = args[i]
		}
		vals.strings[f.Name] = append(vals.strings[f.Name], value)
	}
	return vals, positional, nil
}

func isNumber(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func help(cmd *Command) string {
	var b strings.Builder
	if cmd.Long != "" {
		b.WriteString(cmd.Long + "\n\n")
	} else {
		b.WriteString(cmd.Summary + "\n\n")
	}
	b.WriteString("Usage:\n  kandu " + cmd.Path())
	if len(cmd.Sub) > 0 {
		b.WriteString(" <command>")
	}
	if cmd.Args != "" {
		b.WriteString(" " + cmd.Args)
	}
	b.WriteString(" [flags]\n")
	if len(cmd.Sub) > 0 {
		b.WriteString("\nCommands:\n")
		width := 0
		for _, sub := range cmd.Sub {
			width = max(width, len(sub.Name))
		}
		for _, sub := range cmd.Sub {
			fmt.Fprintf(&b, "  %-*s  %s\n", width, sub.Name, sub.Summary)
		}
	}
	writeFlags := func(title string, flags []Flag) {
		if len(flags) == 0 {
			return
		}
		b.WriteString("\n" + title + ":\n")
		for _, f := range flags {
			name := "--" + f.Name
			if f.Short != "" {
				name = "-" + f.Short + ", " + name
			}
			if f.Value != "" {
				name += " <" + f.Value + ">"
			}
			fmt.Fprintf(&b, "  %-28s %s\n", name, f.Usage)
		}
	}
	writeFlags("Flags", cmd.Flags)
	writeFlags("Global flags", globalFlags)
	if len(cmd.Examples) > 0 {
		b.WriteString("\nExamples:\n")
		for _, ex := range cmd.Examples {
			b.WriteString("  " + ex + "\n")
		}
	}
	if len(cmd.Sub) > 0 {
		fmt.Fprintf(&b, "\nRun `kandu %s <command> --help` for more about a command.\n", strings.TrimSpace(cmd.Path()))
	}
	return b.String()
}

func catalog(root *Command) []map[string]any {
	var out []map[string]any
	var walk func(c *Command)
	walk = func(c *Command) {
		if c.Run != nil && c.parent != nil {
			out = append(out, map[string]any{
				"command":  "kandu " + c.Path(),
				"args":     c.Args,
				"summary":  c.Summary,
				"flags":    c.Flags,
				"examples": c.Examples,
			})
		}
		for _, sub := range c.Sub {
			walk(sub)
		}
	}
	walk(root)
	sort.Slice(out, func(i, j int) bool { return out[i]["command"].(string) < out[j]["command"].(string) })
	return out
}

var errSilent = errors.New("")

package cli

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

type Column struct {
	Header string
	Value  func(map[string]any) string
}

func col(header, key string) Column {
	return Column{Header: header, Value: func(m map[string]any) string { return str(m[key]) }}
}

func (c *Ctx) List(items []map[string]any, columns []Column, empty string) error {
	if c.JSON() {
		return c.printJSON(c.pick(items))
	}
	if len(items) == 0 {
		fmt.Fprintln(c.Stdout, empty)
		return nil
	}
	w := tabwriter.NewWriter(c.Stdout, 0, 0, 2, ' ', 0)
	headers := make([]string, len(columns))
	for i, column := range columns {
		headers[i] = strings.ToUpper(column.Header)
	}
	fmt.Fprintln(w, strings.Join(headers, "\t"))
	for _, item := range items {
		row := make([]string, len(columns))
		for i, column := range columns {
			row[i] = truncate(oneLine(column.Value(item)), 60)
		}
		fmt.Fprintln(w, strings.Join(row, "\t"))
	}
	return w.Flush()
}

func (c *Ctx) Show(item map[string]any, lines [][2]string, body string) error {
	if c.JSON() {
		return c.printJSON(c.pickOne(item))
	}
	w := tabwriter.NewWriter(c.Stdout, 0, 0, 2, ' ', 0)
	for _, line := range lines {
		if line[1] != "" {
			fmt.Fprintf(w, "%s:\t%s\n", line[0], line[1])
		}
	}
	w.Flush()
	if body = strings.TrimSpace(body); body != "" {
		fmt.Fprintf(c.Stdout, "\n%s\n", body)
	}
	return nil
}

func (c *Ctx) Done(item map[string]any, message string) error {
	if c.JSON() {
		if item == nil {
			item = map[string]any{"ok": true}
		}
		return c.printJSON(c.pickOne(item))
	}
	fmt.Fprintln(c.Stdout, message)
	return nil
}

func (c *Ctx) printJSON(v any) error {
	enc := json.NewEncoder(c.Stdout)
	enc.SetEscapeHTML(false)
	if c.IsTerminal {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(v)
}

func (c *Ctx) pick(items []map[string]any) []map[string]any {
	out := make([]map[string]any, len(items))
	for i, item := range items {
		out[i] = c.pickOne(item)
	}
	return out
}

func (c *Ctx) pickOne(item map[string]any) map[string]any {
	fields := c.Flags.List("fields")
	if len(fields) == 0 || item == nil {
		return item
	}
	out := map[string]any{}
	for _, f := range fields {
		if v, ok := item[f]; ok {
			out[f] = v
		}
	}
	return out
}

func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%g", t)
	case bool:
		if t {
			return "yes"
		}
		return "no"
	case map[string]any:
		for _, key := range labelKeys {
			if s := str(t[key]); s != "" {
				return s
			}
		}
		return str(t["id"])
	case []any:
		parts := make([]string, 0, len(t))
		for _, e := range t {
			parts = append(parts, str(e))
		}
		return strings.Join(parts, ", ")
	}
	return fmt.Sprint(v)
}

var labelKeys = []string{"key", "name", "title", "email_address", "code", "number"}

func names(v any) string {
	list, _ := v.([]any)
	parts := make([]string, 0, len(list))
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			parts = append(parts, firstNonEmpty(str(m["name"]), str(m["title"]), str(m["email_address"]), str(m["id"])))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func ago(v any) string {
	t, err := time.Parse(time.RFC3339Nano, str(v))
	if err != nil {
		return str(v)
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
	return t.Format("2 Jan 2006")
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

var (
	paraEnds  = regexp.MustCompile(`(?i)</(p|div|h[1-6]|blockquote|pre)>`)
	blockTags = regexp.MustCompile(`(?i)</li>|<br\s*/?>`)
	listItem  = regexp.MustCompile(`(?i)<li[^>]*>`)
	anyTag    = regexp.MustCompile(`<[^>]+>`)
	blankRuns = regexp.MustCompile(`\n{3,}`)
)

func plain(s string) string {
	s = listItem.ReplaceAllString(s, "• ")
	s = paraEnds.ReplaceAllString(s, "\n\n")
	s = blockTags.ReplaceAllString(s, "\n")
	s = anyTag.ReplaceAllString(s, "")
	return strings.TrimSpace(blankRuns.ReplaceAllString(html.UnescapeString(s), "\n\n"))
}

func toHTML(text string) string {
	var paragraphs []string
	for _, p := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			paragraphs = append(paragraphs, "<p>"+strings.ReplaceAll(html.EscapeString(p), "\n", "<br>")+"</p>")
		}
	}
	return strings.Join(paragraphs, "")
}

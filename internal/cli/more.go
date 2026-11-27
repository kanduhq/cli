package cli

import (
	"fmt"
	"net/url"
	"strings"
)

var bodyFlags = []Flag{
	{Name: "body", Value: "text", Usage: "The text. Blank lines start new paragraphs."},
	{Name: "body-file", Value: "path", Usage: "Read the text from a file, or - for stdin."},
}

func commentCommand() *Command {
	return &Command{Name: "comment", Aliases: []string{"comments"}, Summary: "Read and add comments on a card.", Sub: []*Command{
		{Name: "list", Aliases: []string{"ls"}, Args: "<card>", MinArgs: 1, Summary: "List a card's comments, oldest first.",
			Examples: []string{"kandu comment list 42"},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				p, err := cardPath(client, c.Args[0])
				if err != nil {
					return err
				}
				comments, err := client.List(p+"/comments", url.Values{"include": {"creator"}}, 0)
				if err != nil {
					return err
				}
				return c.List(comments, []Column{
					{Header: "By", Value: func(m map[string]any) string { return str(m["creator"]) }},
					{Header: "When", Value: func(m map[string]any) string { return ago(m["created_at"]) }},
					{Header: "Comment", Value: func(m map[string]any) string { return plain(str(m["body"])) }},
				}, "No comments.")
			}},
		{Name: "add", Aliases: []string{"create"}, Args: "<card> [text]", MinArgs: 1, MaxArgs: 2, Summary: "Comment on a card.",
			Flags: bodyFlags,
			Examples: []string{
				"kandu comment add 42 \"Fixed in the latest deploy.\"",
				"go test ./... 2>&1 | tail -20 | kandu comment add 42 --body-file -",
			},
			Run: func(c *Ctx) error {
				text, ok, err := c.Text("body")
				if err != nil {
					return err
				}
				if len(c.Args) > 1 {
					text, ok = c.Args[1], true
				}
				if !ok || strings.TrimSpace(text) == "" {
					return usagef("pass the comment as an argument, --body or --body-file")
				}
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				p, err := cardPath(client, c.Args[0])
				if err != nil {
					return err
				}
				comment, err := client.Post(p+"/comments", map[string]any{"body": toHTML(text)})
				if err != nil {
					return err
				}
				n, _ := cardRef(c.Args[0])
				return c.Done(comment, "Commented on card "+n+".")
			}},
	}}
}

func stepCommand() *Command {
	return &Command{Name: "step", Aliases: []string{"steps"}, Summary: "Track the steps on a card.", Sub: []*Command{
		{Name: "list", Aliases: []string{"ls"}, Args: "<card>", MinArgs: 1, Summary: "List a card's steps.",
			Examples: []string{"kandu step list 42"},
			Run: func(c *Ctx) error {
				client, p, err := cardClient(c)
				if err != nil {
					return err
				}
				steps, err := client.List(p+"/steps", nil, 0)
				if err != nil {
					return err
				}
				return c.List(steps, []Column{col("#", "position"), {Header: "Done", Value: func(m map[string]any) string {
					if m["completed"] == true {
						return "[x]"
					}
					return "[ ]"
				}}, col("Step", "content"), col("Id", "id")}, "No steps.")
			}},
		{Name: "add", Args: "<card> <text>", MinArgs: 2, Summary: "Add a step to a card.",
			Examples: []string{"kandu step add 42 \"Write the migration\""},
			Run: func(c *Ctx) error {
				client, p, err := cardClient(c)
				if err != nil {
					return err
				}
				step, err := client.Post(p+"/steps", map[string]any{"content": c.Args[1]})
				if err != nil {
					return err
				}
				return c.Done(step, fmt.Sprintf("Added step %s.", str(step["position"])))
			}},
		stepToggle("check", true), stepToggle("uncheck", false),
	}}
}

func stepToggle(name string, completed bool) *Command {
	summary, done := "Mark a step done, by its number or id.", "Checked off %q."
	if !completed {
		summary, done = "Mark a step not done.", "Unchecked %q."
	}
	return &Command{Name: name, Args: "<card> <step>", MinArgs: 2, Summary: summary,
		Examples: []string{"kandu step " + name + " 42 1"},
		Run: func(c *Ctx) error {
			client, p, err := cardClient(c)
			if err != nil {
				return err
			}
			steps, err := client.List(p+"/steps", nil, 0)
			if err != nil {
				return err
			}
			step, err := pickByName("step", c.Args[1], steps, "position", "content")
			if err != nil {
				return err
			}
			updated, err := client.Patch(p+"/steps/"+str(step["id"]), map[string]any{"completed": completed})
			if err != nil {
				return err
			}
			return c.Done(updated, fmt.Sprintf(done, str(step["content"])))
		}}
}

func cardClient(c *Ctx) (clientT, string, error) {
	client, err := c.WorkspaceClient()
	if err != nil {
		return nil, "", err
	}
	p, err := cardPath(client, c.Args[0])
	return client, p, err
}

func pageRef(ref string) string {
	ref = strings.TrimRight(ref, "/")
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		ref = ref[i+1:]
	}
	if i := strings.IndexAny(ref, "?#"); i >= 0 {
		ref = ref[:i]
	}
	return url.PathEscape(ref)
}

var pageColumns = []Column{col("Code", "code"), col("Title", "title"),
	{Header: "Board", Value: func(m map[string]any) string { return str(m["board"]) }},
	{Header: "Edited", Value: func(m map[string]any) string { return ago(m["last_edited_at"]) }}}

func pageCommand() *Command {
	pageToggle := func(name, summary, path, method, done string) *Command {
		return &Command{Name: name, Args: "<page>", MinArgs: 1, Summary: summary,
			Examples: []string{"kandu page " + name + " p9xy1p4qtx"},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				p := client.WS("/pages/" + pageRef(c.Args[0]))
				if _, err := client.Do(method, p+path, nil, nil); err != nil {
					return err
				}
				page, err := client.Get(p, nil)
				if err != nil {
					return err
				}
				return c.Done(page, fmt.Sprintf(done, str(page["title"])))
			}}
	}
	return &Command{Name: "page", Aliases: []string{"pages"}, Summary: "Read and write pages.", Long: `Read and write pages.

Name a page by its code (the key at the end of its URL) or its URL.`, Sub: []*Command{
		{Name: "list", Aliases: []string{"ls"}, Summary: "List pages, most recently edited first.",
			Flags:    []Flag{boardFlag, {Name: "archived", Bool: true, Usage: "List archived pages instead."}, {Name: "limit", Short: "L", Value: "n", Usage: "Show at most n pages (default 30, 0 for all)."}},
			Examples: []string{"kandu page list", "kandu page list --board Roadmap"},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				limit, err := c.Flags.Int("limit", 30)
				if err != nil {
					return err
				}
				path := client.WS("/pages")
				if ref := c.Flags.String("board"); ref != "" {
					board, err := findBoard(client, ref)
					if err != nil {
						return err
					}
					path = client.WS("/boards/" + str(board["id"]) + "/pages")
				}
				q := url.Values{"include": {"board"}}
				if c.Flags.Bool("archived") {
					q.Set("filter[state]", "archived")
				}
				pages, err := client.List(path, q, limit)
				if err != nil {
					return err
				}
				return c.List(pages, pageColumns, "No pages.")
			}},
		{Name: "show", Aliases: []string{"view", "read"}, Args: "<page>", MinArgs: 1, Summary: "Print a page as Markdown.",
			Examples: []string{"kandu page show p9xy1p4qtx", "kandu page show p9xy1p4qtx > notes.md"},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				page, err := client.Get(client.WS("/pages/"+pageRef(c.Args[0])), url.Values{"include": {"board"}})
				if err != nil {
					return err
				}
				if !c.JSON() {
					fmt.Fprintf(c.Stdout, "# %s\n\n%s\n", str(page["title"]), strings.TrimSpace(str(page["markdown"])))
					return nil
				}
				return c.Show(page, nil, "")
			}},
		{Name: "create", Aliases: []string{"new"}, Summary: "Create a page on a board from Markdown.",
			Flags:    append([]Flag{boardFlag, {Name: "title", Short: "T", Value: "text", Usage: "Page title."}}, bodyFlags...),
			Examples: []string{"kandu page create --board Roadmap --title \"Release notes\" --body-file notes.md"},
			Run: func(c *Ctx) error {
				client, board, err := boardFromFlag(c)
				if err != nil {
					return err
				}
				body := map[string]any{"title": c.Flags.String("title")}
				if markdown, ok, err := c.Text("body"); err != nil {
					return err
				} else if ok {
					body["markdown"] = markdown
				}
				page, err := client.Post(client.WS("/boards/"+str(board["id"])+"/pages"), body)
				if err != nil {
					return err
				}
				return c.Done(page, fmt.Sprintf("Created page %q (%s): %s", str(page["title"]), str(page["code"]), str(page["web_url"])))
			}},
		{Name: "rename", Args: "<page> <title>", MinArgs: 2, Summary: "Rename a page.",
			Examples: []string{"kandu page rename p9xy1p4qtx \"Release notes, v2\""},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				page, err := client.Patch(client.WS("/pages/"+pageRef(c.Args[0])), map[string]any{"title": c.Args[1]})
				if err != nil {
					return err
				}
				return c.Done(page, fmt.Sprintf("Renamed the page to %q.", str(page["title"])))
			}},
		{Name: "move", Args: "<page>", MinArgs: 1, Summary: "Move a page to another board.", Flags: []Flag{boardFlag},
			Examples: []string{"kandu page move p9xy1p4qtx --board Bugs"},
			Run: func(c *Ctx) error {
				client, board, err := boardFromFlag(c)
				if err != nil {
					return err
				}
				p := client.WS("/pages/" + pageRef(c.Args[0]))
				if _, err := client.Do("PATCH", p+"/board", nil, map[string]any{"board_id": str(board["id"])}); err != nil {
					return err
				}
				page, err := client.Get(p, url.Values{"include": {"board"}})
				if err != nil {
					return err
				}
				return c.Done(page, fmt.Sprintf("Moved %q to %s.", str(page["title"]), str(board["name"])))
			}},
		pageToggle("pin", "Pin a page.", "/pin", "POST", "Pinned %q."),
		pageToggle("unpin", "Unpin a page.", "/pin", "DELETE", "Unpinned %q."),
		pageToggle("publish", "Share a page by public link.", "/publication", "POST", "Published %q."),
		pageToggle("unpublish", "Turn off a page's public link.", "/publication", "DELETE", "Unpublished %q."),
		pageToggle("archive", "Archive a page.", "/archival", "POST", "Archived %q."),
		pageToggle("restore", "Bring back an archived page.", "/archival", "DELETE", "Restored %q."),
	}}
}

func searchCommand() *Command {
	return &Command{Name: "search", Args: "<query>", MinArgs: 1, MaxArgs: -1, Summary: "Search cards, or pages with --pages.",
		Flags:    []Flag{{Name: "pages", Bool: true, Usage: "Search pages instead of cards."}, {Name: "limit", Short: "L", Value: "n", Usage: "Show at most n results (default 20)."}},
		Examples: []string{"kandu search sign-in redirect", "kandu search --pages \"release notes\""},
		Run: func(c *Ctx) error {
			client, err := c.WorkspaceClient()
			if err != nil {
				return err
			}
			limit, err := c.Flags.Int("limit", 20)
			if err != nil {
				return err
			}
			q := url.Values{"query": {strings.Join(c.Args, " ")}}
			if c.Flags.Bool("pages") {
				q.Set("include", "page")
				hits, err := client.List(client.WS("/search/pages"), q, limit)
				if err != nil {
					return err
				}
				unmark(hits)
				return c.List(hits, []Column{{Header: "Page", Value: func(m map[string]any) string { return str(m["page"]) }}, col("Title", "title"), {Header: "Match", Value: func(m map[string]any) string { return plain(str(m["excerpt"])) }}}, "No pages match.")
			}
			q.Set("include", "card")
			hits, err := client.List(client.WS("/search"), q, limit)
			if err != nil {
				return err
			}
			unmark(hits)
			return c.List(hits, []Column{{Header: "Card", Value: func(m map[string]any) string { return str(m["card"]) }}, col("Title", "title"), {Header: "Match", Value: func(m map[string]any) string { return plain(str(m["excerpt"])) }}}, "No cards match.")
		}}
}

func unmark(hits []map[string]any) {
	for _, hit := range hits {
		for _, key := range []string{"title", "excerpt"} {
			if s, ok := hit[key].(string); ok {
				hit[key] = plain(s)
			}
		}
	}
}

func notificationCommand() *Command {
	return &Command{Name: "notification", Aliases: []string{"notifications", "inbox"}, Summary: "Read and clear your notifications.", Sub: []*Command{
		{Name: "list", Aliases: []string{"ls"}, Summary: "List your unread notifications, newest first.",
			Flags:    []Flag{{Name: "all", Bool: true, Usage: "Include read ones."}, {Name: "limit", Short: "L", Value: "n", Usage: "Show at most n (default 30)."}},
			Examples: []string{"kandu notification list", "kandu inbox list --all"},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				limit, err := c.Flags.Int("limit", 30)
				if err != nil {
					return err
				}
				q := url.Values{}
				if c.Flags.Bool("all") {
					q.Set("filter[state]", "all")
				}
				items, err := client.List(client.WS("/notifications"), q, limit)
				if err != nil {
					return err
				}
				return c.List(items, []Column{
					{Header: "When", Value: func(m map[string]any) string { return ago(m["created_at"]) }},
					{Header: "What", Value: func(m map[string]any) string {
						return strings.ReplaceAll(strings.TrimPrefix(str(m["type"]), "card_"), "_", " ")
					}},
					{Header: "Card", Value: func(m map[string]any) string {
						d, _ := m["data"].(map[string]any)
						return strings.TrimSpace("#" + str(d["card_number"]) + " " + str(d["card_title"]))
					}},
					{Header: "By", Value: func(m map[string]any) string { d, _ := m["data"].(map[string]any); return str(d["actor_name"]) }},
					col("Id", "id"),
				}, "No unread notifications.")
			}},
		{Name: "read", Args: "[id]", MaxArgs: 1, Summary: "Mark one notification read, or all of them with --all.",
			Flags:    []Flag{{Name: "all", Bool: true, Usage: "Mark every notification read."}},
			Examples: []string{"kandu notification read --all", "kandu notification read 6a5334b2-9b68-407e-86b2-1f5168a5ac46"},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				switch {
				case c.Flags.Bool("all"):
					if _, err := client.Do("POST", client.WS("/notifications/read"), nil, nil); err != nil {
						return err
					}
					return c.Done(nil, "Marked every notification read.")
				case len(c.Args) == 1:
					if _, err := client.Do("POST", client.WS("/notifications/"+url.PathEscape(c.Args[0])+"/read"), nil, nil); err != nil {
						return err
					}
					return c.Done(nil, "Marked it read.")
				}
				return usagef("pass a notification id, or --all")
			}},
	}}
}

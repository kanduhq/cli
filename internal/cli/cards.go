package cli

import (
	"fmt"
	"net/url"
	"strings"
)

var cardColumns = []Column{
	col("Card", "key"),
	col("Title", "title"),
	{Header: "Board", Value: func(m map[string]any) string { return str(m["board"]) }},
	{Header: "Column", Value: func(m map[string]any) string {
		if m["closed"] == true {
			return "Done"
		}
		if m["postponed"] == true {
			return "Not now"
		}
		if m["column"] == nil {
			return "Triage"
		}
		return str(m["column"])
	}},
	{Header: "Assignees", Value: func(m map[string]any) string { return names(m["assignees"]) }},
	{Header: "Active", Value: func(m map[string]any) string { return ago(m["last_active_at"]) }},
}

const cardIncludes = "board,column,assignees,tags,creator"

func cardCommand() *Command {
	cardArg := func(name, summary string, examples ...string) *Command {
		return &Command{Name: name, Args: "<card>", MinArgs: 1, Summary: summary, Examples: examples}
	}
	toggle := func(name, summary, path, method, done string, examples ...string) *Command {
		cmd := cardArg(name, summary, examples...)
		cmd.Run = func(c *Ctx) error {
			client, err := c.WorkspaceClient()
			if err != nil {
				return err
			}
			p, err := cardPath(client, c.Args[0])
			if err != nil {
				return err
			}
			if _, err := client.Do(method, p+path, nil, nil); err != nil {
				return err
			}
			return c.reportCard(client, p, done)
		}
		return cmd
	}

	return &Command{Name: "card", Aliases: []string{"cards"}, Summary: "List, show, create and work on cards.", Long: `List, show, create and work on cards.

Name a card by its number (42), #42, its key (BREW-42) or its URL.
Name a board, column or person by name, or by id when a name is ambiguous.
"me" is you.`, Sub: []*Command{
		{Name: "list", Aliases: []string{"ls"}, Summary: "List cards, most recently active first.",
			Flags: []Flag{
				{Name: "board", Short: "b", Value: "board", Usage: "Only cards on this board.", Repeats: true},
				{Name: "column", Short: "c", Value: "column", Usage: "Only cards in this column (needs --board).", Repeats: true},
				{Name: "assignee", Short: "a", Value: "person", Usage: "Only cards assigned to this person; me is you.", Repeats: true},
				{Name: "unassigned", Bool: true, Usage: "Only cards nobody is assigned to."},
				{Name: "tag", Short: "t", Value: "tag", Usage: "Only cards with this tag.", Repeats: true},
				{Name: "state", Short: "s", Value: "state", Usage: "open (default), closed, triage, not-now, stalled, postponing-soon, promoted or draft."},
				{Name: "closed", Value: "period", Usage: "Only cards closed in this period: today, yesterday, thisweek, lastweek, thismonth, lastmonth, thisyear or lastyear."},
				{Name: "sort", Value: "order", Usage: "active (default) or created."},
				{Name: "limit", Short: "L", Value: "n", Usage: "Show at most n cards (default 30, 0 for all)."},
			},
			Examples: []string{
				"kandu card list --assignee me",
				"kandu card list --board Roadmap --column \"In progress\"",
				"kandu card list --state closed --tag bug --limit 10",
				"kandu card list --json --fields key,title,column",
			},
			Run: cardList},
		{Name: "show", Aliases: []string{"view"}, Args: "<card>", MinArgs: 1, Summary: "Show a card with its steps and comments.",
			Flags:    []Flag{{Name: "comments", Bool: true, Usage: "Also show the comments."}},
			Examples: []string{"kandu card show 42", "kandu card show BREW-42 --comments", "kandu card show 42 --json"},
			Run:      cardShow},
		{Name: "create", Aliases: []string{"new"}, Summary: "Create a card on a board.",
			Flags: []Flag{
				boardFlag,
				{Name: "title", Short: "T", Value: "text", Usage: "Card title."},
				{Name: "description", Short: "d", Value: "text", Usage: "Description. Blank lines start new paragraphs."},
				{Name: "description-file", Value: "path", Usage: "Read the description from a file, or - for stdin."},
				{Name: "column", Short: "c", Value: "column", Usage: "Put it in this column. By default it goes to triage."},
				{Name: "assignee", Short: "a", Value: "person", Usage: "Assign someone; me is you. Repeatable.", Repeats: true},
				{Name: "tag", Short: "t", Value: "tag", Usage: "Tag it. Repeatable.", Repeats: true},
				{Name: "due", Value: "YYYY-MM-DD", Usage: "Due date."},
				{Name: "draft", Bool: true, Usage: "Save it as a draft only you can see."},
			},
			Examples: []string{
				"kandu card create --board Roadmap --title \"Fix the sign-in redirect\"",
				"kandu card create -b Roadmap -T \"Ship v2\" -c \"Up next\" -a me -t release",
				"git log -1 --format=%B | kandu card create -b Bugs -T \"Regression\" --description-file -",
			},
			Run: cardCreate},
		{Name: "edit", Args: "<card>", MinArgs: 1, Summary: "Change a card's title, description or due date.",
			Flags: []Flag{
				{Name: "title", Short: "T", Value: "text", Usage: "New title."},
				{Name: "description", Short: "d", Value: "text", Usage: "New description; replaces the old one."},
				{Name: "description-file", Value: "path", Usage: "Read the description from a file, or - for stdin."},
				{Name: "due", Value: "YYYY-MM-DD", Usage: "New due date; \"none\" clears it."},
			},
			Examples: []string{"kandu card edit 42 --title \"Fix the redirect after sign-in\"", "kandu card edit 42 --due none"},
			Run:      cardEdit},
		{Name: "move", Args: "<card>", MinArgs: 1, Summary: "Move a card to another column or board.",
			Flags: []Flag{
				{Name: "column", Short: "c", Value: "column", Usage: "Column to move it to; \"triage\" sends it back to triage."},
				{Name: "board", Short: "b", Value: "board", Usage: "Board to move it to. It lands in that board's triage unless --column is given."},
			},
			Examples: []string{"kandu card move 42 --column \"In progress\"", "kandu card move 42 --board Bugs --column \"Up next\"", "kandu card move 42 --column triage"},
			Run:      cardMove},
		toggle("close", "Close a card: the work is done.", "/closure", "POST", "Closed %s.", "kandu card close 42"),
		toggle("reopen", "Reopen a closed card.", "/closure", "DELETE", "Reopened %s.", "kandu card reopen 42"),
		toggle("postpone", "Set a card aside as Not now.", "/not-now", "POST", "Set %s aside as Not now.", "kandu card postpone 42"),
		toggle("resume", "Bring a Not now card back.", "/not-now", "DELETE", "Brought %s back from Not now.", "kandu card resume 42"),
		toggle("promote", "Promote a card so it shows first.", "/promotion", "POST", "Promoted %s.", "kandu card promote 42"),
		toggle("demote", "Undo a card's promotion.", "/promotion", "DELETE", "Demoted %s.", "kandu card demote 42"),
		toggle("watch", "Get notified about a card.", "/watch", "POST", "Watching %s.", "kandu card watch 42"),
		toggle("unwatch", "Stop getting notified about a card.", "/watch", "DELETE", "Stopped watching %s.", "kandu card unwatch 42"),
		toggle("pin", "Pin a card to your tray.", "/pin", "POST", "Pinned %s.", "kandu card pin 42"),
		toggle("unpin", "Unpin a card.", "/pin", "DELETE", "Unpinned %s.", "kandu card unpin 42"),
		{Name: "assign", Args: "<card> <person>...", MinArgs: 2, MaxArgs: -1, Summary: "Assign people to a card; me is you.",
			Examples: []string{"kandu card assign 42 me", "kandu card assign 42 \"Ada Lovelace\" grace@example.com"},
			Run:      cardPeople(true)},
		{Name: "unassign", Args: "<card> <person>...", MinArgs: 2, MaxArgs: -1, Summary: "Take people off a card.",
			Examples: []string{"kandu card unassign 42 me"},
			Run:      cardPeople(false)},
		{Name: "tag", Args: "<card> <tag>...", MinArgs: 2, MaxArgs: -1, Summary: "Tag a card, creating tags that don't exist yet.",
			Examples: []string{"kandu card tag 42 bug urgent"},
			Run:      cardTags(true)},
		{Name: "untag", Args: "<card> <tag>...", MinArgs: 2, MaxArgs: -1, Summary: "Remove tags from a card.",
			Examples: []string{"kandu card untag 42 urgent"},
			Run:      cardTags(false)},
		{Name: "delete", Args: "<card>", MinArgs: 1, Summary: "Delete a card for good. Prefer close.",
			Flags:    []Flag{{Name: "yes", Short: "y", Bool: true, Usage: "Don't ask; required when not in a terminal."}},
			Examples: []string{"kandu card delete 42 --yes"},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				p, err := cardPath(client, c.Args[0])
				if err != nil {
					return err
				}
				card, err := client.Get(p, nil)
				if err != nil {
					return err
				}
				if err := c.Confirm(fmt.Sprintf("Delete %s %q for good?", str(card["key"]), str(card["title"]))); err != nil {
					return err
				}
				if _, err := client.Delete(p); err != nil {
					return err
				}
				return c.Done(map[string]any{"deleted": str(card["key"])}, "Deleted "+str(card["key"])+".")
			}},
	}}
}

func (c *Ctx) reportCard(client clientT, path, format string) error {
	card, err := client.Get(path, url.Values{"include": {cardIncludes}})
	if err != nil {
		return err
	}
	return c.Done(card, fmt.Sprintf(format, str(card["key"])))
}

func cardList(c *Ctx) error {
	client, err := c.WorkspaceClient()
	if err != nil {
		return err
	}
	limit, err := c.Flags.Int("limit", 30)
	if err != nil {
		return err
	}
	q := url.Values{"include": {cardIncludes}}
	var boardIDs []string
	for _, ref := range c.Flags.List("board") {
		board, err := findBoard(client, ref)
		if err != nil {
			return err
		}
		boardIDs = append(boardIDs, str(board["id"]))
		q.Add("filter[boards][]", str(board["id"]))
	}
	for _, ref := range c.Flags.List("column") {
		if len(boardIDs) != 1 {
			return usagef("--column needs exactly one --board")
		}
		column, err := findColumn(client, boardIDs[0], ref)
		if err != nil {
			return err
		}
		q.Add("filter[columns][]", str(column["id"]))
	}
	for _, ref := range c.Flags.List("assignee") {
		id, err := findUser(client, ref)
		if err != nil {
			return err
		}
		q.Add("filter[assignees][]", id)
	}
	for _, ref := range c.Flags.List("tag") {
		id, err := findTag(client, ref)
		if err != nil {
			return err
		}
		q.Add("filter[tags][]", id)
	}
	if c.Flags.Bool("unassigned") {
		q.Set("filter[unassigned]", "1")
	}
	if period := c.Flags.String("closed"); period != "" {
		q.Set("filter[closed]", period)
	}
	if state := c.Flags.String("state"); state != "" {
		q.Set("filter[state]", state)
	}
	switch c.Flags.String("sort") {
	case "", "active":
	case "created":
		q.Set("sort", "-created_at")
	default:
		return usagef("--sort takes active or created")
	}
	cards, err := client.List(client.WS("/cards"), q, limit)
	if err != nil {
		return err
	}
	return c.List(cards, cardColumns, "No cards.")
}

func cardShow(c *Ctx) error {
	client, err := c.WorkspaceClient()
	if err != nil {
		return err
	}
	p, err := cardPath(client, c.Args[0])
	if err != nil {
		return err
	}
	card, err := client.Get(p, url.Values{"include": {cardIncludes}})
	if err != nil {
		return err
	}
	steps, err := client.List(p+"/steps", nil, 0)
	if err != nil {
		return err
	}
	card["steps"] = steps
	var comments []map[string]any
	if c.Flags.Bool("comments") {
		if comments, err = client.List(p+"/comments", url.Values{"include": {"creator"}}, 0); err != nil {
			return err
		}
		card["comments"] = comments
	}
	state := cardColumns[3].Value(card)
	var body strings.Builder
	body.WriteString(plain(str(card["description"])))
	if len(steps) > 0 {
		body.WriteString("\n\nSteps:")
		for _, s := range steps {
			mark := "[ ]"
			if s["completed"] == true {
				mark = "[x]"
			}
			fmt.Fprintf(&body, "\n  %s %s", mark, str(s["content"]))
		}
	}
	for _, comment := range comments {
		fmt.Fprintf(&body, "\n\n— %s, %s\n%s", str(comment["creator"]), ago(comment["created_at"]), plain(str(comment["body"])))
	}
	return c.Show(card, [][2]string{
		{"Card", str(card["key"]) + "  " + str(card["title"])},
		{"Board", str(card["board"]) + " → " + state},
		{"Assignees", names(card["assignees"])},
		{"Tags", names(card["tags"])},
		{"Due", str(card["due_on"])},
		{"Created by", str(card["creator"]) + ", " + ago(card["created_at"])},
		{"Active", ago(card["last_active_at"])},
	}, body.String())
}

func cardCreate(c *Ctx) error {
	if c.Flags.String("board") == "" {
		return usagef("--board is required")
	}
	client, board, err := boardFromFlag(c)
	if err != nil {
		return err
	}
	body := map[string]any{"title": c.Flags.String("title")}
	if c.Flags.String("title") == "" {
		return usagef("--title is required")
	}
	description, ok, err := c.Text("description")
	if err != nil {
		return err
	}
	if ok {
		body["description"] = toHTML(description)
	}
	if due := c.Flags.String("due"); due != "" {
		body["due_on"] = due
	}
	if c.Flags.Bool("draft") {
		body["status"] = "drafted"
	}
	if ref := c.Flags.String("column"); ref != "" {
		column, err := findColumn(client, str(board["id"]), ref)
		if err != nil {
			return err
		}
		body["column_id"] = str(column["id"])
	}
	created, err := client.Post(client.WS("/boards/"+str(board["id"])+"/cards"), body)
	if err != nil {
		return err
	}
	p := client.WS("/cards/" + str(created["number"]))
	for _, ref := range c.Flags.List("assignee") {
		id, err := findUser(client, ref)
		if err != nil {
			return fmt.Errorf("created %s, but could not assign %s: %w", str(created["key"]), ref, err)
		}
		if _, err := client.Post(p+"/assignments", map[string]any{"assignee_id": id}); err != nil {
			return fmt.Errorf("created %s, but could not assign %s: %w", str(created["key"]), ref, err)
		}
	}
	for _, tag := range c.Flags.List("tag") {
		if _, err := client.Post(p+"/tags", map[string]any{"title": strings.TrimPrefix(tag, "#")}); err != nil {
			return fmt.Errorf("created %s, but could not tag it %s: %w", str(created["key"]), tag, err)
		}
	}
	return c.reportCard(client, p, "Created %s.")
}

func cardEdit(c *Ctx) error {
	client, err := c.WorkspaceClient()
	if err != nil {
		return err
	}
	p, err := cardPath(client, c.Args[0])
	if err != nil {
		return err
	}
	body := map[string]any{}
	if c.Flags.Has("title") {
		body["title"] = c.Flags.String("title")
	}
	if description, ok, err := c.Text("description"); err != nil {
		return err
	} else if ok {
		body["description"] = toHTML(description)
	}
	if c.Flags.Has("due") {
		if due := c.Flags.String("due"); due == "none" || due == "" {
			body["due_on"] = nil
		} else {
			body["due_on"] = due
		}
	}
	if len(body) == 0 {
		return usagef("nothing to change; pass --title, --description or --due")
	}
	if _, err := client.Patch(p, body); err != nil {
		return err
	}
	return c.reportCard(client, p, "Updated %s.")
}

func cardMove(c *Ctx) error {
	columnRef, boardRef := c.Flags.String("column"), c.Flags.String("board")
	if columnRef == "" && boardRef == "" {
		return usagef("pass --column, --board or both")
	}
	client, err := c.WorkspaceClient()
	if err != nil {
		return err
	}
	p, err := cardPath(client, c.Args[0])
	if err != nil {
		return err
	}
	card, err := client.Get(p, url.Values{"include": {"board"}})
	if err != nil {
		return err
	}
	boardID := str(card["board"].(map[string]any)["id"])
	if boardRef != "" {
		board, err := findBoard(client, boardRef)
		if err != nil {
			return err
		}
		if str(board["id"]) != boardID {
			if _, err := client.Patch(p+"/board", map[string]any{"board_id": str(board["id"])}); err != nil {
				return err
			}
			boardID = str(board["id"])
		}
	}
	switch {
	case columnRef == "":
	case strings.EqualFold(columnRef, "triage"):
		if _, err := client.Delete(p + "/triage"); err != nil {
			return err
		}
	default:
		column, err := findColumn(client, boardID, columnRef)
		if err != nil {
			return err
		}
		if _, err := client.Post(p+"/triage", map[string]any{"column_id": str(column["id"])}); err != nil {
			return err
		}
	}
	card, err = client.Get(p, url.Values{"include": {cardIncludes}})
	if err != nil {
		return err
	}
	return c.Done(card, fmt.Sprintf("Moved %s to %s → %s.", str(card["key"]), str(card["board"]), cardColumns[3].Value(card)))
}

func cardPeople(assign bool) func(*Ctx) error {
	return func(c *Ctx) error {
		client, err := c.WorkspaceClient()
		if err != nil {
			return err
		}
		p, err := cardPath(client, c.Args[0])
		if err != nil {
			return err
		}
		for _, ref := range c.Args[1:] {
			id, err := findUser(client, ref)
			if err != nil {
				return err
			}
			if assign {
				_, err = client.Post(p+"/assignments", map[string]any{"assignee_id": id})
			} else {
				_, err = client.Delete(p + "/assignments/" + id)
			}
			if err != nil {
				return err
			}
		}
		verb := "Assigned"
		if !assign {
			verb = "Unassigned"
		}
		return c.reportCard(client, p, verb+" "+strings.Join(c.Args[1:], ", ")+" on %s.")
	}
}

func cardTags(add bool) func(*Ctx) error {
	return func(c *Ctx) error {
		client, err := c.WorkspaceClient()
		if err != nil {
			return err
		}
		p, err := cardPath(client, c.Args[0])
		if err != nil {
			return err
		}
		for _, tag := range c.Args[1:] {
			if add {
				_, err = client.Post(p+"/tags", map[string]any{"title": strings.TrimPrefix(tag, "#")})
			} else {
				var id string
				if id, err = findTag(client, tag); err == nil {
					_, err = client.Delete(p + "/tags/" + id)
				}
			}
			if err != nil {
				return err
			}
		}
		verb := "Tagged %s "
		if !add {
			verb = "Removed tags from %s: "
		}
		return c.reportCard(client, p, verb+strings.Join(c.Args[1:], ", ")+".")
	}
}

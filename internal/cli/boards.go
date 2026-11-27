package cli

import (
	"fmt"
	"net/url"
	"strings"
)

var boardFlag = Flag{Name: "board", Short: "b", Value: "board", Usage: "Board name or id."}

func boardCommand() *Command {
	return &Command{Name: "board", Aliases: []string{"boards"}, Summary: "List, show and create boards.", Sub: []*Command{
		{Name: "list", Aliases: []string{"ls"}, Summary: "List the boards you can see, most recently opened first.",
			Flags:    []Flag{{Name: "limit", Short: "L", Value: "n", Usage: "Show at most n boards (default all)."}},
			Examples: []string{"kandu board list", "kandu board list --json --fields id,name"},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				limit, err := c.Flags.Int("limit", 0)
				if err != nil {
					return err
				}
				boards, err := client.List(client.WS("/boards"), nil, limit)
				if err != nil {
					return err
				}
				return c.List(boards, []Column{col("Name", "name"), {Header: "Opened", Value: func(m map[string]any) string { return ago(m["accessed_at"]) }}, col("Id", "id")}, "No boards.")
			}},
		{Name: "show", Args: "<board>", MinArgs: 1, Summary: "Show a board and its columns.",
			Examples: []string{"kandu board show Roadmap"},
			Run: func(c *Ctx) error {
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				board, err := findBoard(client, c.Args[0])
				if err != nil {
					return err
				}
				board, err = client.Get(client.WS("/boards/"+str(board["id"])), url.Values{"include": {"columns"}})
				if err != nil {
					return err
				}
				columns := []string{}
				if list, ok := board["columns"].([]any); ok {
					for _, column := range list {
						columns = append(columns, str(column))
					}
				}
				return c.Show(board, [][2]string{
					{"Board", str(board["name"])}, {"Id", str(board["id"])},
					{"Columns", strings.Join(append([]string{firstNonEmpty(str(board["triage_name"]), "Triage")}, columns...), " → ")},
					{"Everyone", str(board["all_access"])}, {"Published", str(board["public_url"])},
				}, str(board["public_description"]))
			}},
		{Name: "create", Summary: "Create a board.",
			Flags: []Flag{
				{Name: "name", Short: "n", Value: "name", Usage: "Board name (required)."},
				{Name: "private", Bool: true, Usage: "Only people you add can see it. By default everyone in the workspace can."},
			},
			Examples: []string{"kandu board create --name Roadmap", "kandu board create --name \"Hiring\" --private"},
			Run: func(c *Ctx) error {
				name := c.Flags.String("name")
				if name == "" {
					return usagef("--name is required")
				}
				client, err := c.WorkspaceClient()
				if err != nil {
					return err
				}
				board, err := client.Post(client.WS("/boards"), map[string]any{"name": name, "all_access": !c.Flags.Bool("private")})
				if err != nil {
					return err
				}
				return c.Done(board, fmt.Sprintf("Created board %s (%s).", str(board["name"]), str(board["id"])))
			}},
	}}
}

func columnCommand() *Command {
	return &Command{Name: "column", Aliases: []string{"columns"}, Summary: "List and add a board's columns.", Sub: []*Command{
		{Name: "list", Aliases: []string{"ls"}, Summary: "List a board's columns in order.", Flags: []Flag{boardFlag},
			Examples: []string{"kandu column list --board Roadmap"},
			Run: func(c *Ctx) error {
				client, board, err := boardFromFlag(c)
				if err != nil {
					return err
				}
				columns, err := client.List(client.WS("/boards/"+str(board["id"])+"/columns"), nil, 0)
				if err != nil {
					return err
				}
				return c.List(columns, []Column{col("#", "position"), col("Name", "name"), col("Color", "color"), col("Id", "id")}, "No columns.")
			}},
		{Name: "create", Summary: "Add a column to the end of a board.",
			Flags:    []Flag{boardFlag, {Name: "name", Short: "n", Value: "name", Usage: "Column name (required)."}},
			Examples: []string{"kandu column create --board Roadmap --name Review"},
			Run: func(c *Ctx) error {
				if c.Flags.String("name") == "" {
					return usagef("--name is required")
				}
				client, board, err := boardFromFlag(c)
				if err != nil {
					return err
				}
				column, err := client.Post(client.WS("/boards/"+str(board["id"])+"/columns"), map[string]any{"name": c.Flags.String("name")})
				if err != nil {
					return err
				}
				return c.Done(column, fmt.Sprintf("Added column %s to %s.", str(column["name"]), str(board["name"])))
			}},
	}}
}

func boardFromFlag(c *Ctx) (clientT, map[string]any, error) {
	ref := c.Flags.String("board")
	if ref == "" {
		return nil, nil, usagef("--board is required")
	}
	client, err := c.WorkspaceClient()
	if err != nil {
		return nil, nil, err
	}
	board, err := findBoard(client, ref)
	return client, board, err
}

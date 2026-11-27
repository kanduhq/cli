package cli

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/kanduhq/cli/internal/api"
)

type clientT = *api.Client

var cardNumber = regexp.MustCompile(`^(?:#|[A-Za-z][A-Za-z0-9]*-)?(\d+)$`)
var cardURL = regexp.MustCompile(`/cards/(\d+)(?:[/?#]|$)`)

func cardRef(ref string) (string, error) {
	if m := cardNumber.FindStringSubmatch(strings.TrimSpace(ref)); m != nil {
		return m[1], nil
	}
	if m := cardURL.FindStringSubmatch(ref); m != nil {
		return m[1], nil
	}
	return "", usagef("%q is not a card; use its number (42), key (BREW-42) or URL", ref)
}

func cardPath(client *api.Client, ref string) (string, error) {
	n, err := cardRef(ref)
	if err != nil {
		return "", err
	}
	return client.WS("/cards/" + n), nil
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isUUID(s string) bool { return uuidPattern.MatchString(s) }

func pickByName(kind, ref string, items []map[string]any, keys ...string) (map[string]any, error) {
	var exact, partial []map[string]any
	needle := strings.ToLower(strings.TrimSpace(ref))
	for _, item := range items {
		if str(item["id"]) == ref {
			return item, nil
		}
		for _, key := range keys {
			value := strings.ToLower(str(item[key]))
			if value == needle {
				exact = append(exact, item)
				break
			}
			if strings.Contains(value, needle) {
				partial = append(partial, item)
				break
			}
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = partial
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, &api.Error{Status: http.StatusNotFound, Detail: fmt.Sprintf("no %s matches %q", kind, ref)}
	}
	labels := make([]string, 0, len(matches))
	for _, m := range matches {
		labels = append(labels, fmt.Sprintf("%q (%s)", str(m[keys[0]]), str(m["id"])))
	}
	return nil, usagef("%q matches %d %ss: %s; use the id", ref, len(matches), kind, strings.Join(labels, ", "))
}

func findBoard(client *api.Client, ref string) (map[string]any, error) {
	if isUUID(ref) {
		return client.Get(client.WS("/boards/"+ref), nil)
	}
	boards, err := client.List(client.WS("/boards"), nil, 0)
	if err != nil {
		return nil, err
	}
	return pickByName("board", ref, boards, "name")
}

func findColumn(client *api.Client, boardID, ref string) (map[string]any, error) {
	columns, err := client.List(client.WS("/boards/"+boardID+"/columns"), nil, 0)
	if err != nil {
		return nil, err
	}
	return pickByName("column", ref, columns, "name")
}

type membership struct {
	ID, Slug, Name string
}

func memberships(client *api.Client) ([]membership, error) {
	doc, err := client.Do(http.MethodGet, "/identity", url.Values{"include": {"users.workspace"}}, nil)
	if err != nil {
		return nil, err
	}
	workspaces := map[string]api.Resource{}
	for _, inc := range doc.Included {
		if inc.Type == "workspaces" {
			workspaces[inc.ID] = inc
		}
	}
	var out []membership
	for _, inc := range doc.Included {
		if inc.Type != "users" {
			continue
		}
		flat := doc.Flatten(inc)
		ws, _ := flat["workspace"].(map[string]any)
		w := workspaces[str(ws["id"])]
		out = append(out, membership{ID: inc.ID, Slug: str(w.Attributes["slug"]), Name: str(w.Attributes["name"])})
	}
	return out, nil
}

func me(client *api.Client) (string, error) {
	all, err := memberships(client)
	if err != nil {
		return "", err
	}
	for _, m := range all {
		if m.Slug == client.Workspace {
			return m.ID, nil
		}
	}
	return "", &api.Error{Status: http.StatusNotFound, Detail: "you are not a member of workspace " + client.Workspace}
}

func findUser(client *api.Client, ref string) (string, error) {
	if strings.EqualFold(ref, "me") || ref == "@me" {
		return me(client)
	}
	if isUUID(ref) {
		return ref, nil
	}
	users, err := client.List(client.WS("/users"), nil, 0)
	if err != nil {
		return "", err
	}
	user, err := pickByName("person", strings.TrimPrefix(ref, "@"), users, "name", "email_address")
	if err != nil {
		return "", err
	}
	return str(user["id"]), nil
}

func findTag(client *api.Client, ref string) (string, error) {
	if isUUID(ref) {
		return ref, nil
	}
	tags, err := client.List(client.WS("/tags"), nil, 0)
	if err != nil {
		return "", err
	}
	tag, err := pickByName("tag", strings.TrimPrefix(ref, "#"), tags, "title")
	if err != nil {
		return "", err
	}
	return str(tag["id"]), nil
}

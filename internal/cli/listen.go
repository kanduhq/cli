package cli

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"time"
)

func listenCommand() *Command {
	return &Command{Name: "listen", Summary: "Stream a board's events, and forward them to a local webhook handler.",
		Long: `Stream a board's events as they happen.

With --forward-to, each event is POSTed to your local URL with the same body
and Standard Webhooks headers (webhook-id, webhook-timestamp,
webhook-signature) as a real Kandu webhook delivery, so you can build and test
a webhook handler on localhost. Kandu cannot deliver webhooks to localhost
itself, so the CLI reads the board's activity and relays it.

Deliveries are signed with a whsec_ secret printed at start. Pass --secret to
reuse your own. Stop with Ctrl-C.`,
		Flags: []Flag{
			{Name: "board", Short: "b", Value: "board", Usage: "Board to listen to (required). Repeatable.", Repeats: true},
			{Name: "forward-to", Short: "f", Value: "url", Usage: "Local URL to POST each event to, such as localhost:3000/kandu."},
			{Name: "events", Short: "e", Value: "list", Usage: "Only these actions, such as card_closed,comment_created."},
			{Name: "secret", Value: "whsec_…", Usage: "Signing secret for forwarded deliveries. Also read from KANDU_WEBHOOK_SECRET."},
			{Name: "interval", Value: "seconds", Usage: "How often to check for events (default 3)."},
			{Name: "max", Value: "n", Usage: "Stop after n events."},
		},
		Examples: []string{
			"kandu listen --board Roadmap",
			"kandu listen --board Roadmap --forward-to localhost:3000/kandu",
			"kandu listen -b Roadmap -e card_closed,comment_created --json",
		},
		Run: listen}
}

func listen(c *Ctx) error {
	refs := c.Flags.List("board")
	if len(refs) == 0 {
		return usagef("--board is required")
	}
	interval, err := c.Flags.Int("interval", 3)
	if err != nil {
		return err
	}
	maxEvents, err := c.Flags.Int("max", 0)
	if err != nil {
		return err
	}
	forward := c.Flags.String("forward-to")
	if forward != "" && !strings.Contains(forward, "://") {
		forward = "http://" + forward
	}
	secret := firstNonEmpty(c.Flags.String("secret"), c.Getenv("KANDU_WEBHOOK_SECRET"))
	if secret == "" {
		key := make([]byte, 24)
		_, _ = rand.Read(key)
		secret = "whsec_" + base64.StdEncoding.EncodeToString(key)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil {
		return usagef("--secret must be whsec_ followed by base64")
	}
	actions := c.Flags.List("events")

	client, err := c.WorkspaceClient()
	if err != nil {
		return err
	}
	type watched struct{ id, name string }
	var boards []watched
	seen := map[string]bool{}
	for _, ref := range refs {
		board, err := findBoard(client, ref)
		if err != nil {
			return err
		}
		boards = append(boards, watched{str(board["id"]), str(board["name"])})
		recent, err := client.List(client.WS("/boards/"+str(board["id"])+"/events"), nil, 50)
		if err != nil {
			return err
		}
		for _, e := range recent {
			seen[str(e["id"])] = true
		}
	}

	names := make([]string, len(boards))
	for i, b := range boards {
		names[i] = b.name
	}
	fmt.Fprintf(c.Stderr, "Listening to %s. Press Ctrl-C to stop.\n", strings.Join(names, ", "))
	if forward != "" {
		fmt.Fprintf(c.Stderr, "Forwarding to %s, signed with %s\n", forward, secret)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	defer signal.Stop(stop)
	httpClient := &http.Client{Timeout: 10 * time.Second}
	count := 0
	for {
		for _, board := range boards {
			recent, err := client.List(client.WS("/boards/"+board.id+"/events"), nil, 50)
			if err != nil {
				return err
			}
			slices.Reverse(recent)
			for _, e := range recent {
				id := str(e["id"])
				if seen[id] {
					continue
				}
				seen[id] = true
				if len(actions) > 0 && !slices.Contains(actions, str(e["action"])) {
					continue
				}
				body, err := client.Raw(http.MethodGet, client.WS("/boards/"+board.id+"/events/"+id), url.Values{"include": {"board,creator,eventable"}}, nil)
				if err != nil {
					return err
				}
				status := ""
				if forward != "" {
					status = deliver(httpClient, forward, key, id, body, c.Now())
				}
				if c.JSON() {
					var doc any
					_ = json.Unmarshal(body, &doc)
					line := map[string]any{"board": board.name, "event": doc}
					if forward != "" {
						line["forwarded"] = status
					}
					out, _ := json.Marshal(line)
					fmt.Fprintln(c.Stdout, string(out))
				} else {
					fmt.Fprintf(c.Stdout, "%s  %-24s %-14s %s%s\n", c.Now().Format("15:04:05"), str(e["action"]), board.name, id, arrow(status))
				}
				count++
				if maxEvents > 0 && count >= maxEvents {
					return nil
				}
			}
		}
		select {
		case <-stop:
			return nil
		case <-time.After(time.Duration(max(interval, 1)) * time.Second):
		}
	}
}

func arrow(status string) string {
	if status == "" {
		return ""
	}
	return "  → " + status
}

func deliver(client *http.Client, target string, key []byte, id string, body []byte, now time.Time) string {
	timestamp := strconv.FormatInt(now.Unix(), 10)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "." + string(body)))
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Kandu-Webhooks (kandu listen)")
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", timestamp)
	req.Header.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	resp, err := client.Do(req)
	if err != nil {
		return "failed: " + err.Error()
	}
	resp.Body.Close()
	return strconv.Itoa(resp.StatusCode)
}

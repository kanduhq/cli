package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	BaseURL    string
	Workspace  string
	UserAgent  string
	HTTP       *http.Client
	Token      func(refresh bool) (string, error)
	CanRefresh bool
	Sleep      func(time.Duration)
}

type Error struct {
	Status  int
	Title   string
	Detail  string
	Pointer string
}

func (e *Error) Error() string {
	msg := e.Detail
	if msg == "" {
		msg = e.Title
	}
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	if e.Pointer != "" {
		msg = fmt.Sprintf("%s (%s)", msg, strings.TrimPrefix(e.Pointer, "/"))
	}
	return fmt.Sprintf("%s [HTTP %d]", msg, e.Status)
}

func (c *Client) URL(path string) string {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return strings.TrimRight(c.BaseURL, "/") + "/api/v1" + path
}

func (c *Client) WS(path string) string {
	return "/" + url.PathEscape(c.Workspace) + path
}

func (c *Client) Do(method, path string, query url.Values, body any) (*Document, error) {
	raw, err := c.Raw(method, path, query, body)
	if err != nil || len(raw) == 0 {
		return &Document{}, err
	}
	doc := &Document{}
	if err := json.Unmarshal(raw, doc); err != nil {
		return nil, fmt.Errorf("unreadable response from %s: %w", path, err)
	}
	doc.Raw = raw
	return doc, nil
}

func (c *Client) Raw(method, path string, query url.Values, body any) ([]byte, error) {
	target := c.URL(path)
	if len(query) > 0 {
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		target += sep + query.Encode()
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	refreshed, retried := false, false
	for {
		resp, err := c.send(method, target, payload, refreshed)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		switch {
		case resp.StatusCode == http.StatusUnauthorized && c.CanRefresh && !refreshed:
			refreshed = true
			continue
		case resp.StatusCode == http.StatusTooManyRequests && !retried:
			retried = true
			wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			c.sleep(time.Duration(min(max(wait, 1), 60)) * time.Second)
			continue
		case resp.StatusCode >= 400:
			return nil, parseError(resp.StatusCode, data)
		}
		return data, nil
	}
}

func (c *Client) send(method, target string, payload []byte, refresh bool) (*http.Response, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, target, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.api+json")
	req.Header.Set("User-Agent", c.UserAgent)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != nil {
		token, err := c.Token(refresh)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach Kandu at %s: %w", c.BaseURL, err)
	}
	return resp, nil
}

func (c *Client) sleep(d time.Duration) {
	if c.Sleep != nil {
		c.Sleep(d)
		return
	}
	time.Sleep(d)
}

func parseError(status int, data []byte) error {
	var doc struct {
		Errors []struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
			Source struct {
				Pointer   string `json:"pointer"`
				Parameter string `json:"parameter"`
			} `json:"source"`
		} `json:"errors"`
		Message string `json:"message"`
	}
	apiErr := &Error{Status: status}
	if json.Unmarshal(data, &doc) == nil {
		if len(doc.Errors) > 0 {
			first := doc.Errors[0]
			apiErr.Title, apiErr.Detail = first.Title, first.Detail
			apiErr.Pointer = first.Source.Pointer
			if apiErr.Pointer == "" {
				apiErr.Pointer = first.Source.Parameter
			}
		} else {
			apiErr.Detail = doc.Message
		}
	}
	return apiErr
}

func (c *Client) List(path string, query url.Values, limit int) ([]map[string]any, error) {
	if query == nil {
		query = url.Values{}
	}
	size := 100
	if limit > 0 && limit < size {
		size = limit
	}
	query.Set("page[size]", strconv.Itoa(size))
	var items []map[string]any
	next, nextQuery := path, query
	for next != "" {
		doc, err := c.Do(http.MethodGet, next, nextQuery, nil)
		if err != nil {
			return nil, err
		}
		resources, err := doc.Many()
		if err != nil {
			return nil, err
		}
		for _, r := range resources {
			items = append(items, doc.Flatten(r))
			if limit > 0 && len(items) >= limit {
				return items, nil
			}
		}
		next, nextQuery = "", nil
		if link := doc.Links["next"]; link != nil && *link != "" {
			next = *link
		}
	}
	if items == nil {
		items = []map[string]any{}
	}
	return items, nil
}

func (c *Client) Get(path string, query url.Values) (map[string]any, error) {
	return c.one(http.MethodGet, path, query, nil)
}

func (c *Client) Post(path string, body any) (map[string]any, error) {
	return c.one(http.MethodPost, path, nil, body)
}

func (c *Client) Patch(path string, body any) (map[string]any, error) {
	return c.one(http.MethodPatch, path, nil, body)
}

func (c *Client) Delete(path string) (map[string]any, error) {
	return c.one(http.MethodDelete, path, nil, nil)
}

func (c *Client) one(method, path string, query url.Values, body any) (map[string]any, error) {
	doc, err := c.Do(method, path, query, body)
	if err != nil {
		return nil, err
	}
	if len(doc.Data) == 0 || string(doc.Data) == "null" {
		return nil, nil
	}
	r, err := doc.One()
	if err != nil {
		return nil, err
	}
	return doc.Flatten(*r), nil
}

package api

import (
	"encoding/json"
	"fmt"
)

type Resource struct {
	ID            string                  `json:"id"`
	Type          string                  `json:"type"`
	Attributes    map[string]any          `json:"attributes"`
	Relationships map[string]Relationship `json:"relationships"`
	Links         map[string]any          `json:"links"`
}

type Relationship struct {
	Data json.RawMessage `json:"data"`
}

type identifier struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

type Document struct {
	Data     json.RawMessage    `json:"data"`
	Included []Resource         `json:"included"`
	Links    map[string]*string `json:"links"`
	Meta     map[string]any     `json:"meta"`
	Raw      []byte             `json:"-"`
}

func (d *Document) One() (*Resource, error) {
	var r Resource
	if err := json.Unmarshal(d.Data, &r); err != nil {
		return nil, fmt.Errorf("expected one resource: %w", err)
	}
	return &r, nil
}

func (d *Document) Many() ([]Resource, error) {
	var rs []Resource
	if err := json.Unmarshal(d.Data, &rs); err != nil {
		return nil, fmt.Errorf("expected a list: %w", err)
	}
	return rs, nil
}

var labelKeys = []string{"key", "number", "name", "title", "slug", "email_address", "code"}

func (d *Document) Flatten(r Resource) map[string]any {
	out := map[string]any{"id": r.ID}
	for k, v := range r.Attributes {
		out[k] = v
	}
	for name, rel := range r.Relationships {
		if len(rel.Data) == 0 || string(rel.Data) == "null" {
			out[name] = nil
			continue
		}
		var many []identifier
		if json.Unmarshal(rel.Data, &many) == nil {
			list := make([]any, 0, len(many))
			for _, id := range many {
				list = append(list, d.summary(id))
			}
			out[name] = list
			continue
		}
		var one identifier
		if json.Unmarshal(rel.Data, &one) == nil {
			out[name] = d.summary(one)
		}
	}
	return out
}

func (d *Document) summary(id identifier) map[string]any {
	s := map[string]any{"id": id.ID}
	for _, inc := range d.Included {
		if inc.ID != id.ID || inc.Type != id.Type {
			continue
		}
		for _, key := range labelKeys {
			if v, ok := inc.Attributes[key]; ok {
				s[key] = v
			}
		}
	}
	return s
}

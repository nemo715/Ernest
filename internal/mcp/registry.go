package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultRegistryURL is the official MCP server registry. `ernest mcp
// search` queries it live, so any registered server — curated or not —
// is one command away from ernest.json.
const DefaultRegistryURL = "https://registry.modelcontextprotocol.io"

// RegistryEntry is one flattened search hit.
type RegistryEntry struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	URL         string `json:"url,omitempty"`
	Version     string `json:"version,omitempty"`
}

// SearchRegistry queries the MCP registry for servers matching q. The
// registry's response shape has moved between versions (flat objects,
// objects nested under "server", arrays vs {"servers": []}), so the
// parser accepts every historical layout instead of guessing wrong.
func SearchRegistry(ctx context.Context, query string, limit int, registryURL string) ([]RegistryEntry, error) {
	if registryURL == "" {
		registryURL = DefaultRegistryURL
	}
	if strings.Contains(registryURL, "{q}") {
		registryURL = strings.ReplaceAll(registryURL, "{q}", url.QueryEscape(query))
	} else {
		registryURL = strings.TrimRight(registryURL, "/") +
			"/v0/servers?search=" + url.QueryEscape(query)
	}
	if limit <= 0 {
		limit = 20
	}
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, registryURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("registry: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("registry: HTTP %d from %s", resp.StatusCode, registryURL)
	}
	var body json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("registry: bad JSON: %w", err)
	}

	var out []RegistryEntry
	var walk func(raw json.RawMessage)
	walk = func(raw json.RawMessage) {
		if len(out) >= limit || len(raw) == 0 {
			return
		}
		trimmed := strings.TrimSpace(string(raw))
		switch {
		case strings.HasPrefix(trimmed, "["):
			var arr []json.RawMessage
			if json.Unmarshal(arr_(raw), &arr) == nil {
				for _, el := range arr {
					walk(el)
					if len(out) >= limit {
						return
					}
				}
			}
		case strings.HasPrefix(trimmed, "{"):
			var obj map[string]json.RawMessage
			if json.Unmarshal(raw, &obj) == nil {
				// Nested containers first.
				for _, k := range []string{"servers", "results", "items"} {
					if inner, ok := obj[k]; ok {
						walk(inner)
						delete(obj, k)
					}
				}
				// A server may sit under "server".
				if inner, ok := obj["server"]; ok {
					var e map[string]json.RawMessage
					if json.Unmarshal(inner, &e) == nil {
						addEntry(&out, e)
					}
				} else {
					addEntry(&out, obj)
				}
			}
		}
	}
	walk(body)
	if out == nil {
		out = []RegistryEntry{}
	}
	return out, nil
}

func addEntry(out *[]RegistryEntry, obj map[string]json.RawMessage) {
	name, desc := "", ""
	json.Unmarshal(obj["name"], &name)
	json.Unmarshal(obj["description"], &desc)
	if name == "" && desc == "" {
		return // not an entry-shaped object
	}
	e := RegistryEntry{Name: name, Description: desc}
	json.Unmarshal(obj["url"], &e.URL)
	json.Unmarshal(obj["websiteUrl"], &e.URL)
	json.Unmarshal(obj["version"], &e.Version)
	*out = append(*out, e)
}

// arr_ re-wraps raw bytes preserving the original slice token.
func arr_(raw json.RawMessage) json.RawMessage { return raw }

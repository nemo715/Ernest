package mcp

// The curated MCP catalog: well-known, actively maintained MCP servers
// that ernest can wire into an agent with one command (`ernest mcp add`).
// Entries pin the canonical launcher (npx/uvx) or the public endpoint,
// so a single command produces a working ernest.json block.

import (
	"encoding/json"
	"fmt"
)

// CatalogEntry describes one curated MCP server.
type CatalogEntry struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Transport   string   `json:"transport"` // http | stdio
	URL         string   `json:"url,omitempty"`
	Command     string   `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
	// Env lists environment variables the server typically needs
	// (documentation only; ernest never writes secrets).
	Env []string `json:"env,omitempty"`
}

// catalog is the curated, ordered list (filesystem first: the reference
// server everyone starts with).
var catalog = []CatalogEntry{
	{
		Name:        "filesystem",
		Description: "Read and write files in an allowed directory",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-filesystem"},
	},
	{
		Name:        "fetch",
		Description: "Fetch web pages and turn them into markdown",
		Transport:   "stdio",
		Command:     "uvx",
		Args:        []string{"mcp-server-fetch"},
	},
	{
		Name:        "memory",
		Description: "Persistent knowledge-graph memory across sessions",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-memory"},
	},
	{
		Name:        "time",
		Description: "Current time and timezone conversions",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-time"},
	},
	{
		Name:        "git",
		Description: "Git operations on a local repository (add --arg --repository <path>)",
		Transport:   "stdio",
		Command:     "uvx",
		Args:        []string{"mcp-server-git", "--repository", "."},
	},
	{
		Name:        "sqlite",
		Description: "Query a SQLite database (add --arg --db-path <file>)",
		Transport:   "stdio",
		Command:     "uvx",
		Args:        []string{"mcp-server-sqlite", "--db-path", "ernest.db"},
	},
	{
		Name:        "postgres",
		Description: "Query PostgreSQL (add --arg <connection-string>)",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-postgres"},
	},
	{
		Name:        "puppeteer",
		Description: "Drive a headless Chrome: browse, click, screenshot",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-puppeteer"},
	},
	{
		Name:        "sequential-thinking",
		Description: "Structured multi-step reasoning",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-sequential-thinking"},
	},
	{
		Name:        "everything",
		Description: "Reference server exercising every MCP feature (testing)",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-everything"},
	},
	{
		Name:        "github",
		Description: "Repos, issues and PRs on GitHub",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-github"},
		Env:         []string{"GITHUB_PERSONAL_ACCESS_TOKEN"},
	},
	{
		Name:        "slack",
		Description: "Channels, messages and users on Slack",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-slack"},
		Env:         []string{"SLACK_BOT_TOKEN", "SLACK_TEAM_ID"},
	},
	{
		Name:        "brave-search",
		Description: "Web search via the Brave Search API",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-brave-search"},
		Env:         []string{"BRAVE_API_KEY"},
	},
	{
		Name:        "exa",
		Description: "Semantic web search via Exa",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "exa-mcp-server"},
		Env:         []string{"EXA_API_KEY"},
	},
	{
		Name:        "context7",
		Description: "Up-to-date library documentation injected into prompts",
		Transport:   "http",
		URL:         "https://mcp.context7.com/mcp",
	},
	{
		Name:        "arxiv",
		Description: "Search and fetch arXiv research papers",
		Transport:   "stdio",
		Command:     "uvx",
		Args:        []string{"arxiv-mcp-server"},
	},
	{
		Name:        "youtube-transcript",
		Description: "Fetch transcripts of YouTube videos for analysis",
		Transport:   "stdio",
		Command:     "uvx",
		Args:        []string{"mcp-server-youtube-transcript"},
	},
}

// Catalog returns a copy of the curated catalog (order preserved).
func Catalog() []CatalogEntry {
	out := make([]CatalogEntry, len(catalog))
	copy(out, catalog)
	return out
}

// LookupCatalog finds a curated server by name (case-insensitive).
func LookupCatalog(name string) (CatalogEntry, bool) {
	for _, e := range catalog {
		if equalFoldName(e.Name, name) {
			return e, true
		}
	}
	return CatalogEntry{}, false
}

// MergeServers merges a catalog entry into the raw "mcpServers" value of
// a config document. An existing server with the same name is replaced;
// all others are preserved. extraArgs are appended after the entry's own
// arguments. The returned value is the new "mcpServers" JSON.
func MergeServers(existing json.RawMessage, entry CatalogEntry, extraArgs []string) (json.RawMessage, error) {
	var servers []map[string]any
	if len(existing) > 0 && string(existing) != "null" {
		if err := json.Unmarshal(existing, &servers); err != nil {
			return nil, fmt.Errorf("mcpServers: %w", err)
		}
	}
	if entry.Name == "" {
		return nil, fmt.Errorf("mcp server name is required")
	}
	if entry.Transport != "http" && entry.Transport != "stdio" {
		return nil, fmt.Errorf("mcp server %q: unknown transport %q (http|stdio)", entry.Name, entry.Transport)
	}
	if entry.Transport == "http" && entry.URL == "" {
		return nil, fmt.Errorf("mcp server %q: http transport requires url", entry.Name)
	}
	if entry.Transport == "stdio" && entry.Command == "" {
		return nil, fmt.Errorf("mcp server %q: stdio transport requires command", entry.Name)
	}

	server := map[string]any{
		"name":      entry.Name,
		"transport": entry.Transport,
	}
	switch entry.Transport {
	case "http":
		server["url"] = entry.URL
	case "stdio":
		server["command"] = entry.Command
		if args := append(append([]string{}, entry.Args...), extraArgs...); len(args) > 0 {
			server["args"] = args
		}
	}

	// Replace an existing server of the same name in place (stable config
	// order and minimal diffs); otherwise append.
	replaced := false
	merged := make([]map[string]any, 0, len(servers)+1)
	for _, s := range servers {
		if !replaced && equalFoldName(fmt.Sprint(s["name"]), entry.Name) {
			merged = append(merged, server)
			replaced = true
			continue
		}
		merged = append(merged, s)
	}
	if !replaced {
		merged = append(merged, server)
	}

	out, err := json.Marshal(merged)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AttachServer adds serverName to the "mcpServers" lists of the named
// agents in the raw "agents" value. With no agentNames it attaches to
// every agent. Unknown agent names are an error. The returned value is
// the new "agents" JSON.
func AttachServer(agents json.RawMessage, serverName string, agentNames []string) (json.RawMessage, error) {
	var list []map[string]any
	if len(agents) > 0 && string(agents) != "null" {
		if err := json.Unmarshal(agents, &list); err != nil {
			return nil, fmt.Errorf("agents: %w", err)
		}
	}
	want := make(map[string]bool, len(agentNames))
	for _, n := range agentNames {
		want[n] = true
	}
	matched := make(map[string]bool)
	for _, a := range list {
		name := fmt.Sprint(a["name"])
		if len(want) > 0 && !want[name] {
			continue
		}
		matched[name] = true
		refs, _ := a["mcpServers"].([]any)
		has := false
		for _, r := range refs {
			if fmt.Sprint(r) == serverName {
				has = true
				break
			}
		}
		if !has {
			refs = append(refs, serverName)
		}
		if len(refs) > 0 {
			a["mcpServers"] = refs
		}
	}
	for n := range want {
		if !matched[n] {
			return nil, fmt.Errorf("agent %q not found in config", n)
		}
	}
	out, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func equalFoldName(a, b string) bool {
	if a == b {
		return true
	}
	// Simple ASCII case-insensitive compare: catalog and config names are
	// short identifiers.
	la, lb := lowerASCII(a), lowerASCII(b)
	return la == lb
}

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

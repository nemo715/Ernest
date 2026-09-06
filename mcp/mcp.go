// Package mcp forwards the internal MCP client/server types so
// scaffolded projects and examples can attach external MCP servers to
// their agents.
package mcp

import (
	"context"

	"github.com/nemo715/Ernest/internal/core"
	"github.com/nemo715/Ernest/internal/mcp"
)

type (
	Client       = mcp.Client
	Options      = mcp.Options
	Result       = mcp.Result
	Resource     = mcp.Resource
	Prompt       = mcp.Prompt
	Tool         = mcp.Tool
	CatalogEntry = mcp.CatalogEntry
)

var (
	LookupCatalog  = mcp.LookupCatalog
	Catalog        = mcp.Catalog
	SearchRegistry = mcp.SearchRegistry
	NewHTTP        = mcp.NewHTTP
	NewStdio       = mcp.NewStdio
)

// Attach launches one catalog server and returns its tools as core
// tools, ready to append to an agent's Tools list. Transport follows
// the catalog entry (stdio launcher or HTTP endpoint).
func Attach(ctx context.Context, entry CatalogEntry, opts Options) ([]*core.Tool, *Client, error) {
	var cl *Client
	var err error
	switch entry.Transport {
	case "http":
		cl, err = NewHTTP(entry.URL, opts)
	default:
		cl, err = NewStdio(entry.Command, entry.Args, opts)
	}
	if err != nil {
		return nil, nil, err
	}
	tools, err := cl.AsCoreTools(ctx)
	if err != nil {
		_ = cl.Close()
		return nil, nil, err
	}
	return tools, cl, nil
}

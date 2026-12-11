package resources

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/uri"
)

const markdownMIMEType = "text/markdown"

var entityTemplates = []*mcp.ResourceTemplate{
	{
		URITemplate: "scio://tags/{tag_slug}",
		Name:        "Tag",
		Description: "A single global tag",
		MIMEType:    markdownMIMEType,
	},
	{
		URITemplate: "scio://relations/{relation_slug}",
		Name:        "Relation Type",
		Description: "A single global relation type",
		MIMEType:    markdownMIMEType,
	},
	{
		URITemplate: "scio://contexts/{context_slug}",
		Name:        "Context",
		Description: "A single knowledge context",
		MIMEType:    markdownMIMEType,
	},
	{
		URITemplate: "scio://contexts/{context_slug}/tags/{tag_slug}",
		Name:        "Context Tag",
		Description: "A single tag scoped to one context",
		MIMEType:    markdownMIMEType,
	},
	{
		URITemplate: "scio://contexts/{context_slug}/relations/{relation_slug}",
		Name:        "Context Relation Type",
		Description: "A single relation type scoped to one context",
		MIMEType:    markdownMIMEType,
	},
	{
		URITemplate: "scio://contexts/{context_slug}/domains/{domain_slug}",
		Name:        "Domain",
		Description: "A single knowledge domain",
		MIMEType:    markdownMIMEType,
	},
	{
		URITemplate: "scio://contexts/{context_slug}/domains/{domain_slug}/concepts/{concept_slug}",
		Name:        "Concept",
		Description: "A single knowledge concept",
		MIMEType:    markdownMIMEType,
	},
}

func Register(server *mcp.Server, idx *index.Index, rootDir string) {
	handler := entityReader(idx, rootDir)

	for _, template := range entityTemplates {
		server.AddResourceTemplate(template, handler)
	}
}

func entityReader(idx *index.Index, rootDir string) mcp.ResourceHandler {
	return func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		rawURI := req.Params.URI

		u, err := uri.Parse(rawURI)
		if err != nil {
			return nil, mcp.ResourceNotFoundError(rawURI)
		}

		relPath, found, err := idx.EntityPath(u)
		if err != nil {
			return nil, err
		}

		if !found {
			return nil, mcp.ResourceNotFoundError(rawURI)
		}

		content, err := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(relPath))) //nolint:gosec // relPath was recorded by the scan, which checked it against the address
		if err != nil {
			return nil, fmt.Errorf("the index lists %s at %s, but the file cannot be read; restart the server with --rebuild-db: %w", rawURI, relPath, err)
		}

		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{Text: string(content)}},
		}, nil
	}
}

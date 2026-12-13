package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jjmrocha/go-algo/fn"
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
	readEntity := entityReader(idx, rootDir)
	for _, template := range entityTemplates {
		server.AddResourceTemplate(template, readEntity)
	}

	readCollection := collectionReader(idx)
	for _, resource := range collectionResources {
		server.AddResource(resource, readCollection)
	}
	for _, template := range collectionTemplates {
		server.AddResourceTemplate(template, readCollection)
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

		pendingContent, pending, err := idx.PendingContent(u)
		if err != nil {
			return nil, err
		}

		if pending {
			return textResult(string(pendingContent)), nil
		}

		content, err := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(relPath))) //nolint:gosec // relPath was recorded by the scan, which checked it against the address
		if err != nil {
			return nil, fmt.Errorf("the index lists %s at %s, but the file cannot be read; restart the server with --rebuild-db: %w", rawURI, relPath, err)
		}

		return textResult(string(content)), nil
	}
}

func textResult(text string) *mcp.ReadResourceResult {
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{{Text: text}},
	}
}

const jsonMIMEType = "application/json"

var collectionResources = []*mcp.Resource{
	{
		URI:         "scio://tags",
		Name:        "Tags",
		Description: "All global tags",
		MIMEType:    jsonMIMEType,
	},
	{
		URI:         "scio://relations",
		Name:        "Relation Types",
		Description: "All global relation types",
		MIMEType:    jsonMIMEType,
	},
	{
		URI:         "scio://contexts",
		Name:        "Contexts",
		Description: "All knowledge contexts",
		MIMEType:    jsonMIMEType,
	},
}

var collectionTemplates = []*mcp.ResourceTemplate{
	{
		URITemplate: "scio://contexts/{context_slug}/tags",
		Name:        "Context Tags",
		Description: "All tags scoped to one context",
		MIMEType:    jsonMIMEType,
	},
	{
		URITemplate: "scio://contexts/{context_slug}/relations",
		Name:        "Context Relation Types",
		Description: "All relation types scoped to one context",
		MIMEType:    jsonMIMEType,
	},
	{
		URITemplate: "scio://contexts/{context_slug}/domains",
		Name:        "Domains",
		Description: "All domains in one context",
		MIMEType:    jsonMIMEType,
	},
	{
		URITemplate: "scio://contexts/{context_slug}/domains/{domain_slug}/concepts",
		Name:        "Concepts",
		Description: "All concepts in one domain",
		MIMEType:    jsonMIMEType,
	},
}

type collectionItem struct {
	URI  string `json:"uri"`
	Name string `json:"name,omitempty"`
}

func collectionReader(idx *index.Index) mcp.ResourceHandler {
	return func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		rawURI := req.Params.URI

		c, err := uri.ParseCollection(rawURI)
		if err != nil {
			return nil, mcp.ResourceNotFoundError(rawURI)
		}

		if parent := c.Parent(); parent != nil {
			_, found, lookupErr := idx.EntityPath(parent)
			if lookupErr != nil {
				return nil, lookupErr
			}

			if !found {
				return nil, mcp.ResourceNotFoundError(rawURI)
			}
		}

		summaries, err := idx.ListEntities(c)
		if err != nil {
			return nil, err
		}

		items := fn.Map(summaries, func(summary index.EntitySummary) collectionItem {
			return collectionItem(summary)
		})

		data, err := json.Marshal(items)
		if err != nil {
			return nil, err
		}

		return textResult(string(data)), nil
	}
}

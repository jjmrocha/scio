package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jjmrocha/go-algo/fn"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/outputs"
	"github.com/jjmrocha/scio/internal/uri"
)

const defaultSearchLimit = 10

// maxQueryChars keeps the ranking correct, see Index.FindByName.
const maxQueryChars = 32

var findByNameTool = &mcp.Tool{
	Name:  "find_by_name",
	Title: "Find by Name",
	Description: "Finds contexts, domains and concepts by a part of their name or slug, best match first. " +
		"The letters of the query must appear in the same order in the name. " +
		"Returns a JSON list with the type, the address and the name of each match.",
	Annotations: &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type findByNameInput struct {
	Query string  `json:"query" jsonschema:"a part of the name or slug, at most 32 characters, such as discount"`
	Limit *int    `json:"limit,omitempty" jsonschema:"the highest number of results, at least 1. The default is 10."`
	URI   *string `json:"uri,omitempty" jsonschema:"the address of a context or a domain, to search only there"`
}

type foundItem struct {
	Entity string `json:"entity"`
	URI    string `json:"uri"`
	Name   string `json:"name"`
}

func (h *handlers) findByName(ctx context.Context, _ *mcp.CallToolRequest, in findByNameInput) (*mcp.CallToolResult, any, error) {
	query, err := searchQuery(in.Query)
	if err != nil {
		return nil, nil, err
	}

	limit := valueOr(in.Limit, defaultSearchLimit)
	if limit < 1 {
		return nil, nil, outputs.ValidationFailed("limit", limit, "must be at least 1")
	}

	scope, err := searchScope(in.URI)
	if err != nil {
		return nil, nil, err
	}

	found, err := h.idx.FindByName(ctx, query, scope, limit)
	if errors.Is(err, index.ErrNotFound) {
		return nil, nil, outputs.NotFound(scope.Entity, scope.Raw)
	}

	if err != nil {
		return nil, nil, err
	}

	data, err := json.Marshal(fn.Map(found, func(entity index.FoundEntity) foundItem { return foundItem(entity) }))
	if err != nil {
		return nil, nil, err
	}

	return textResult(string(data)), nil, nil
}

func searchQuery(raw string) (string, error) {
	query := strings.TrimSpace(raw)

	if query == "" {
		return "", outputs.ValidationFailed("query", raw, "must not be blank")
	}

	if count := utf8.RuneCountInString(query); count > maxQueryChars {
		return "", outputs.ValidationFailed("query", count, fmt.Sprintf("must be at most %d characters", maxQueryChars))
	}

	return query, nil
}

const scopePattern = `^scio://contexts/[a-z0-9][a-z0-9-]*(/domains/[a-z0-9][a-z0-9-]*)?$`

func searchScope(raw *string) (*uri.URI, error) {
	if raw == nil {
		return nil, nil
	}

	u, err := uri.Parse(strings.ToLower(*raw))
	if err != nil || (u.Entity != model.EntityTypeContext && u.Entity != model.EntityTypeDomain) {
		return nil, outputs.InvalidURIFormat(*raw, scopePattern)
	}

	return u, nil
}

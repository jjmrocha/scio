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

var findByTagTool = &mcp.Tool{
	Name:  "find_by_tag",
	Title: "Find by Tag",
	Description: "Finds contexts, domains and concepts by their tags, ordered by address. " +
		"An entity needs at least one of the tags, or every tag when match_all is true. " +
		"Returns a JSON list with the type, the address, the name and the matched tags of each entity.",
	Annotations: &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type findByTagInput struct {
	Tags     []string `json:"tags" jsonschema:"the full addresses of one or more tags, such as scio://tags/critical"`
	MatchAll *bool    `json:"match_all,omitempty" jsonschema:"true to return only entities that have every tag. The default is false."`
	URI      *string  `json:"uri,omitempty" jsonschema:"the address of a context or a domain, to search only there"`
}

type taggedItem struct {
	foundItem
	MatchedTags []string `json:"matched_tags"`
}

func (h *handlers) findByTag(ctx context.Context, _ *mcp.CallToolRequest, in findByTagInput) (*mcp.CallToolResult, any, error) {
	tags, err := searchTags(in.Tags)
	if err != nil {
		return nil, nil, err
	}

	scope, err := searchScope(in.URI)
	if err != nil {
		return nil, nil, err
	}

	found, err := h.idx.FindByTag(ctx, tags, valueOr(in.MatchAll, false), scope)
	if missing, ok := errors.AsType[*index.MissingError](err); ok {
		return nil, nil, outputs.NotFound(missing.URI.Entity, missing.URI.Raw)
	}

	if err != nil {
		return nil, nil, err
	}

	data, err := json.Marshal(fn.Map(found, func(entity index.TaggedEntity) taggedItem {
		return taggedItem{foundItem: foundItem(entity.FoundEntity), MatchedTags: entity.MatchedTags}
	}))
	if err != nil {
		return nil, nil, err
	}

	return textResult(string(data)), nil, nil
}

func searchTags(raw []string) ([]*uri.URI, error) {
	if len(raw) == 0 {
		return nil, outputs.ValidationFailed("tags", raw, "must have at least one tag")
	}

	tags := make([]*uri.URI, 0, len(raw))

	for _, address := range raw {
		tag, err := parseAddress(address, tagAddress)
		if err != nil {
			return nil, err
		}

		tags = append(tags, tag)
	}

	return tags, nil
}

var findByRelationTool = &mcp.Tool{
	Name:  "find_by_relation",
	Title: "Find by Relation",
	Description: "Finds the contexts, domains and concepts that have a relation of one type to one target, ordered by address. " +
		"Only relations that are stored on the found entity count, so chains and reverse links are not followed. " +
		"Returns a JSON list with the type, the address and the name of each entity.",
	Annotations: &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type findByRelationInput struct {
	Relation string  `json:"relation" jsonschema:"the full address of the relation type, such as scio://relations/implements"`
	Target   string  `json:"target" jsonschema:"the address of the context, domain or concept that the relation points to"`
	URI      *string `json:"uri,omitempty" jsonschema:"the address of a context or a domain, to find only entities there"`
}

func (h *handlers) findByRelation(ctx context.Context, _ *mcp.CallToolRequest, in findByRelationInput) (*mcp.CallToolResult, any, error) {
	relation, err := parseAddress(in.Relation, relationAddress)
	if err != nil {
		return nil, nil, err
	}

	target, err := parseTarget(in.Target)
	if err != nil {
		return nil, nil, err
	}

	scope, err := searchScope(in.URI)
	if err != nil {
		return nil, nil, err
	}

	found, err := h.idx.FindByRelation(ctx, index.RelationQuery{Relation: relation, Target: target, Scope: scope})
	if missing, ok := errors.AsType[*index.MissingError](err); ok {
		return nil, nil, outputs.NotFound(missing.URI.Entity, missing.URI.Raw)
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

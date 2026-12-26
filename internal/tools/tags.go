package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/outputs"
	"github.com/jjmrocha/scio/internal/uri"
)

type addTagInput struct {
	URI             string `json:"uri" jsonschema:"the address of the entity that gets the tag"`
	Tag             string `json:"tag" jsonschema:"the full address of the tag, such as scio://tags/critical"`
	ExpectedVersion *int   `json:"expected_version,omitempty" jsonschema:"the version that you read, to detect changes by others"`
}

type removeTagInput struct {
	URI             string `json:"uri" jsonschema:"the address of the entity that has the tag"`
	Tag             string `json:"tag" jsonschema:"the full address of the tag to remove"`
	ExpectedVersion int    `json:"expected_version" jsonschema:"the version that you read, to detect changes by others"`
}

var contextAddTagTool = &mcp.Tool{
	Name:  "context_add_tag",
	Title: "Add Tag to Context",
	Description: "Adds an existing tag to a context. The tag must allow contexts, and must be global or from the same context. " +
		"Without expected_version, the tag is added to whatever version is current. " +
		"Returns JSON with the new version of the context.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) contextAddTag(ctx context.Context, _ *mcp.CallToolRequest, in addTagInput) (*mcp.CallToolResult, any, error) {
	return h.addTag(ctx, in, contextAddress)
}

var contextRemoveTagTool = &mcp.Tool{
	Name:  "context_remove_tag",
	Title: "Remove Tag from Context",
	Description: "Removes a tag from a context. The tag itself is not deleted. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns JSON with the new version of the context.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) contextRemoveTag(ctx context.Context, _ *mcp.CallToolRequest, in removeTagInput) (*mcp.CallToolResult, any, error) {
	return h.removeTag(ctx, in, contextAddress)
}

var domainAddTagTool = &mcp.Tool{
	Name:  "domain_add_tag",
	Title: "Add Tag to Domain",
	Description: "Adds an existing tag to a domain. The tag must allow domains, and must be global or from the same context. " +
		"Without expected_version, the tag is added to whatever version is current. " +
		"Returns JSON with the new version of the domain.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) domainAddTag(ctx context.Context, _ *mcp.CallToolRequest, in addTagInput) (*mcp.CallToolResult, any, error) {
	return h.addTag(ctx, in, domainAddress)
}

var domainRemoveTagTool = &mcp.Tool{
	Name:  "domain_remove_tag",
	Title: "Remove Tag from Domain",
	Description: "Removes a tag from a domain. The tag itself is not deleted. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns JSON with the new version of the domain.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) domainRemoveTag(ctx context.Context, _ *mcp.CallToolRequest, in removeTagInput) (*mcp.CallToolResult, any, error) {
	return h.removeTag(ctx, in, domainAddress)
}

var conceptAddTagTool = &mcp.Tool{
	Name:  "concept_add_tag",
	Title: "Add Tag to Concept",
	Description: "Adds an existing tag to a concept. The tag must allow concepts, and must be global or from the same context. " +
		"Without expected_version, the tag is added to whatever version is current. " +
		"Returns JSON with the new version of the concept.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) conceptAddTag(ctx context.Context, _ *mcp.CallToolRequest, in addTagInput) (*mcp.CallToolResult, any, error) {
	return h.addTag(ctx, in, conceptAddress)
}

var conceptRemoveTagTool = &mcp.Tool{
	Name:  "concept_remove_tag",
	Title: "Remove Tag from Concept",
	Description: "Removes a tag from a concept. The tag itself is not deleted. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns JSON with the new version of the concept.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) conceptRemoveTag(ctx context.Context, _ *mcp.CallToolRequest, in removeTagInput) (*mcp.CallToolResult, any, error) {
	return h.removeTag(ctx, in, conceptAddress)
}

func (h *handlers) addTag(ctx context.Context, in addTagInput, rule addressRule) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, rule)
	if err != nil {
		return nil, nil, err
	}

	tag, err := parseAddress(in.Tag, tagAddress)
	if err != nil {
		return nil, nil, err
	}

	if !inScope(u, tag) {
		return nil, nil, outputs.ScopeViolation(u, tag.Raw)
	}

	return h.changeTags(ctx, u, in.ExpectedVersion, "tag added", func(current []string, load index.LoadFunc) ([]string, error) {
		if hasTag(current, tag.Raw) {
			return nil, outputs.DuplicateTag(u, tag.Raw)
		}

		if err := checkTagAllowed(load, u, tag); err != nil {
			return nil, err
		}

		return append(current, tag.Raw), nil
	})
}

func (h *handlers) removeTag(ctx context.Context, in removeTagInput, rule addressRule) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, rule)
	if err != nil {
		return nil, nil, err
	}

	return h.changeTags(ctx, u, &in.ExpectedVersion, "tag removed", func(current []string, _ index.LoadFunc) ([]string, error) {
		if !hasTag(current, in.Tag) {
			return nil, outputs.TagNotOnEntity(u, in.Tag)
		}

		return slices.DeleteFunc(current, func(tag string) bool { return strings.EqualFold(tag, in.Tag) }), nil
	})
}

func (h *handlers) changeTags(
	ctx context.Context,
	u *uri.URI,
	expectedVersion *int,
	action string,
	change func(current []string, load index.LoadFunc) ([]string, error),
) (*mcp.CallToolResult, any, error) {
	var version int

	_, err := h.saveChange(ctx, u, func(current string, load index.LoadFunc) (index.EntityUpdate, error) {
		entity, err := parseTagged(u.Entity, current)
		if err != nil {
			return index.EntityUpdate{}, err
		}

		if err = checkRevision(u, entity.schema, *entity.version, expectedVersion); err != nil {
			return index.EntityUpdate{}, err
		}

		*entity.tags, err = change(*entity.tags, load)
		if err != nil {
			return index.EntityUpdate{}, err
		}

		*entity.version++
		*entity.lastUpdate = h.timestamp()
		version = *entity.version

		content, err := entity.encode()

		return index.EntityUpdate{Name: entity.name, Tags: *entity.tags, Content: []byte(content)}, err
	})
	if err != nil {
		return nil, nil, err
	}

	return actionResult(u, version, action)
}

// taggedEntity points into a parsed context, domain or concept, so encode sees the changes.
type taggedEntity struct {
	name       string
	schema     int
	version    *int
	lastUpdate *time.Time
	tags       *[]string
	encode     func() (string, error)
}

func parseTagged(entityType, content string) (*taggedEntity, error) {
	switch entityType {
	case model.EntityTypeContext:
		c, err := model.ParseContext(content)
		if err != nil {
			return nil, err
		}

		return &taggedEntity{c.Name, c.Schema, &c.Version, &c.LastUpdate, &c.Tags, func() (string, error) { return model.EncodeContext(c) }}, nil
	case model.EntityTypeDomain:
		d, err := model.ParseDomain(content)
		if err != nil {
			return nil, err
		}

		return &taggedEntity{d.Name, d.Schema, &d.Version, &d.LastUpdate, &d.Tags, func() (string, error) { return model.EncodeDomain(d) }}, nil
	case model.EntityTypeConcept:
		c, err := model.ParseConcept(content)
		if err != nil {
			return nil, err
		}

		return &taggedEntity{c.Name, c.Schema, &c.Version, &c.LastUpdate, &c.Tags, func() (string, error) { return model.EncodeConcept(c) }}, nil
	default:
		return nil, fmt.Errorf("a %s cannot have tags", entityType)
	}
}

func hasTag(tags []string, tag string) bool {
	return slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, tag) })
}

func inScope(u, tag *uri.URI) bool {
	if tag.Context == nil {
		return true
	}

	if u.Entity == model.EntityTypeContext {
		return u.Slug == *tag.Context
	}

	return *u.Context == *tag.Context
}

func checkTagAllowed(load index.LoadFunc, u, tagURI *uri.URI) error {
	content, err := load(tagURI)
	if errors.Is(err, index.ErrNotFound) {
		return outputs.TagNotFound(u, tagURI.Raw)
	}

	if err != nil {
		return err
	}

	tag, err := model.ParseTag(string(content))
	if err != nil {
		return err
	}

	if err = checkRevision(tagURI, tag.Schema, tag.Version, nil); err != nil {
		return err
	}

	if len(tag.AllowedEntities) > 0 && !slices.Contains(tag.AllowedEntities, u.Entity) {
		return outputs.TagTypeMismatch(u, tagURI.Raw, tag.AllowedEntities)
	}

	return nil
}

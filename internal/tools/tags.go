package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jjmrocha/go-algo/sets"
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

	return h.changeKnowledge(ctx, u, in.ExpectedVersion, "tag added", func(entity *knowledgeEntity, load index.LoadFunc) error {
		if hasTag(*entity.tags, tag.Raw) {
			return outputs.DuplicateTag(u, tag.Raw)
		}

		if err := checkTagAllowed(load, u, tag); err != nil {
			return err
		}

		*entity.tags = append(*entity.tags, tag.Raw)

		return nil
	})
}

func (h *handlers) removeTag(ctx context.Context, in removeTagInput, rule addressRule) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, rule)
	if err != nil {
		return nil, nil, err
	}

	return h.changeKnowledge(ctx, u, &in.ExpectedVersion, "tag removed", func(entity *knowledgeEntity, _ index.LoadFunc) error {
		if !hasTag(*entity.tags, in.Tag) {
			return outputs.TagNotOnEntity(u, in.Tag)
		}

		*entity.tags = slices.DeleteFunc(*entity.tags, func(tag string) bool { return strings.EqualFold(tag, in.Tag) })

		return nil
	})
}

func (h *handlers) changeKnowledge(
	ctx context.Context,
	u *uri.URI,
	expectedVersion *int,
	action string,
	change func(entity *knowledgeEntity, load index.LoadFunc) error,
) (*mcp.CallToolResult, any, error) {
	var version int

	_, err := h.saveChange(ctx, u, func(current string, load index.LoadFunc) (index.EntityState, error) {
		entity, err := parseKnowledge(u.Entity, current)
		if err != nil {
			return index.EntityState{}, err
		}

		if err = checkRevision(u, entity.schema, *entity.version, expectedVersion); err != nil {
			return index.EntityState{}, err
		}

		if err = change(entity, load); err != nil {
			return index.EntityState{}, err
		}

		state, err := h.nextState(entity)
		version = *entity.version

		return state, err
	})
	if err != nil {
		return nil, nil, err
	}

	return actionResult(u, version, action)
}

// nextState raises the version of a changed entity by one, and renders it.
func (h *handlers) nextState(entity *knowledgeEntity) (index.EntityState, error) {
	*entity.version++
	*entity.lastUpdate = h.timestamp()

	content, err := entity.encode()

	return index.EntityState{Name: entity.name, Tags: *entity.tags, Relations: *entity.relations, Content: []byte(content)}, err
}

// knowledgeEntity points into a parsed context, domain or concept, so encode sees the changes.
type knowledgeEntity struct {
	name       string
	schema     int
	version    *int
	lastUpdate *time.Time
	tags       *[]string
	relations  *[]model.RelationRef
	encode     func() (string, error)
}

func parseKnowledge(entityType, content string) (*knowledgeEntity, error) {
	switch entityType {
	case model.EntityTypeContext:
		c, err := model.ParseContext(content)
		if err != nil {
			return nil, err
		}

		return &knowledgeEntity{c.Name, c.Schema, &c.Version, &c.LastUpdate, &c.Tags, &c.Relations, func() (string, error) { return model.EncodeContext(c) }}, nil
	case model.EntityTypeDomain:
		d, err := model.ParseDomain(content)
		if err != nil {
			return nil, err
		}

		return &knowledgeEntity{d.Name, d.Schema, &d.Version, &d.LastUpdate, &d.Tags, &d.Relations, func() (string, error) { return model.EncodeDomain(d) }}, nil
	case model.EntityTypeConcept:
		c, err := model.ParseConcept(content)
		if err != nil {
			return nil, err
		}

		return &knowledgeEntity{c.Name, c.Schema, &c.Version, &c.LastUpdate, &c.Tags, &c.Relations, func() (string, error) { return model.EncodeConcept(c) }}, nil
	default:
		return nil, fmt.Errorf("a %s cannot have tags or relations", entityType)
	}
}

func hasTag(tags []string, tag string) bool {
	return slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, tag) })
}

func inScope(u, tagOrRelation *uri.URI) bool {
	if tagOrRelation.Context == nil {
		return true
	}

	if u.Entity == model.EntityTypeContext {
		return u.Slug == *tagOrRelation.Context
	}

	return *u.Context == *tagOrRelation.Context
}

var errRepeatedTag = errors.New("the list has this tag more than once")

// checkTags returns one failed item for each wrong tag. The error is for problems that the caller cannot fix.
func checkTags(load index.LoadFunc, u *uri.URI, tags []string) ([]outputs.FailedItem, error) {
	var failed []outputs.FailedItem
	var err error

	seen := sets.New[string]()

	for _, raw := range tags {
		if failed, err = appendFailure(failed, itemTag, raw, checkListedTag(load, u, raw, seen)); err != nil {
			return nil, err
		}
	}

	return failed, nil
}

func checkListedTag(load index.LoadFunc, u *uri.URI, raw string, seen sets.Set[string]) error {
	tag, err := parseAddress(raw, tagAddress)
	if err != nil {
		return err
	}

	if seen.Contains(tag.Raw) {
		return errRepeatedTag
	}

	seen.Add(tag.Raw)

	if !inScope(u, tag) {
		return outputs.ScopeViolation(u, tag.Raw)
	}

	return checkTagAllowed(load, u, tag)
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

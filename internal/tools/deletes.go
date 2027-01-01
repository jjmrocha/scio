package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/outputs"
	"github.com/jjmrocha/scio/internal/uri"
)

type deleteInput struct {
	URI             string `json:"uri" jsonschema:"the address of the entity to delete"`
	ExpectedVersion int    `json:"expected_version" jsonschema:"the version that you read, to detect changes by others"`
}

var tagDeleteTool = &mcp.Tool{
	Name:  "tag_delete",
	Title: "Delete Tag",
	Description: "Deletes a tag that no context, domain or concept has. " +
		"When the tag is still in use, nothing is deleted, and the error lists some of the entities that have it. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns JSON that confirms the delete.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) tagDelete(ctx context.Context, _ *mcp.CallToolRequest, in deleteInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, tagAddress)
	if err != nil {
		return nil, nil, err
	}

	err = h.deleteEntity(ctx, u, func(current string) error {
		tag, parseErr := model.ParseTag(current)
		if parseErr != nil {
			return parseErr
		}

		return checkRevision(u, tag.Schema, tag.Version, &in.ExpectedVersion)
	})
	if inUse, ok := errors.AsType[*index.InUseError](err); ok {
		return nil, nil, outputs.TagInUse(u, inUse.Count, inUse.Examples)
	}

	if err != nil {
		return nil, nil, err
	}

	return deleteResult(u)
}

var relationDeleteTool = &mcp.Tool{
	Name:  "relation_delete",
	Title: "Delete Relation Type",
	Description: "Deletes a relation type that no context, domain or concept uses. " +
		"When it is still in use, nothing is deleted, and the error lists some of the entities that use it. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns JSON that confirms the delete.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) relationDelete(ctx context.Context, _ *mcp.CallToolRequest, in deleteInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, relationAddress)
	if err != nil {
		return nil, nil, err
	}

	err = h.deleteEntity(ctx, u, func(current string) error {
		relation, parseErr := model.ParseRelationType(current)
		if parseErr != nil {
			return parseErr
		}

		return checkRevision(u, relation.Schema, relation.Version, &in.ExpectedVersion)
	})
	if inUse, ok := errors.AsType[*index.InUseError](err); ok {
		return nil, nil, outputs.RelationInUse(u, inUse.Count, inUse.Examples)
	}

	if err != nil {
		return nil, nil, err
	}

	return deleteResult(u)
}

var conceptDeleteTool = &mcp.Tool{
	Name:  "concept_delete",
	Title: "Delete Concept",
	Description: "Deletes a concept. It also removes the relations that point to the concept from other contexts, domains and concepts, " +
		"and each of them gets a new version. " +
		"expected_version must be the current version of the concept, otherwise nothing changes. " +
		"Returns JSON that confirms the delete. updated_entities lists the addresses of the changed entities.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) conceptDelete(ctx context.Context, _ *mcp.CallToolRequest, in deleteInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, conceptAddress)
	if err != nil {
		return nil, nil, err
	}

	check := func(current []byte) error {
		concept, parseErr := model.ParseConcept(string(current))
		if parseErr != nil {
			return parseErr
		}

		return checkRevision(u, concept.Schema, concept.Version, &in.ExpectedVersion)
	}

	unlink := func(source *uri.URI, current []byte) (index.EntityState, error) {
		return h.withoutRelationsTo(u, source, string(current))
	}

	updated, err := h.idx.DeleteKnowledge(ctx, u, h.readFile, check, unlink)
	if errors.Is(err, index.ErrNotFound) {
		return nil, nil, outputs.NotFound(u.Entity, u.Raw)
	}

	if err != nil {
		return nil, nil, err
	}

	h.wake()

	data, err := json.Marshal(struct {
		deletedItem
		UpdatedEntities []string `json:"updated_entities"`
	}{deletedItem: newDeletedItem(u), UpdatedEntities: updated})
	if err != nil {
		return nil, nil, err
	}

	return textResult(string(data)), nil, nil
}

func (h *handlers) withoutRelationsTo(target, source *uri.URI, current string) (index.EntityState, error) {
	entity, err := parseKnowledge(source.Entity, current)
	if err != nil {
		return index.EntityState{}, err
	}

	if err = checkRevision(source, entity.schema, *entity.version, nil); err != nil {
		return index.EntityState{}, errors.New(failureReason(err))
	}

	*entity.relations = slices.DeleteFunc(*entity.relations, func(r model.RelationRef) bool {
		return strings.EqualFold(r.Target, target.Raw)
	})

	return h.nextState(entity)
}

func (h *handlers) deleteEntity(ctx context.Context, u *uri.URI, check func(current string) error) error {
	err := h.idx.DeleteEntity(ctx, u, h.readFile, func(current []byte) error { return check(string(current)) })
	if errors.Is(err, index.ErrNotFound) {
		return outputs.NotFound(u.Entity, u.Raw)
	}

	if err != nil {
		return err
	}

	h.wake()

	return nil
}

type deletedItem struct {
	URI     string `json:"uri"`
	Deleted bool   `json:"deleted"`
	Action  string `json:"action"`
}

func newDeletedItem(u *uri.URI) deletedItem {
	return deletedItem{URI: u.Raw, Deleted: true, Action: "deleted"}
}

func deleteResult(u *uri.URI) (*mcp.CallToolResult, any, error) {
	data, err := json.Marshal(newDeletedItem(u))
	if err != nil {
		return nil, nil, err
	}

	return textResult(string(data)), nil, nil
}

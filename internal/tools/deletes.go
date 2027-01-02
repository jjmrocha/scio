package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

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

	updated, err := h.deleteKnowledge(ctx, u, func(current string, _ []*uri.URI) error {
		concept, parseErr := model.ParseConcept(current)
		if parseErr != nil {
			return parseErr
		}

		return checkRevision(u, concept.Schema, concept.Version, &in.ExpectedVersion)
	})
	if err != nil {
		return nil, nil, err
	}

	data, err := json.Marshal(struct {
		deletedItem
		UpdatedEntities []string `json:"updated_entities"`
	}{deletedItem: newDeletedItem(u), UpdatedEntities: updated})
	if err != nil {
		return nil, nil, err
	}

	return textResult(string(data)), nil, nil
}

type recursiveDeleteInput struct {
	URI             string `json:"uri" jsonschema:"the address of the entity to delete"`
	ExpectedVersion int    `json:"expected_version" jsonschema:"the version that you read, to detect changes by others"`
	Confirm         bool   `json:"confirm,omitempty" jsonschema:"must be true to delete an entity that is not empty"`
}

var contextDeleteTool = &mcp.Tool{
	Name:  "context_delete",
	Title: "Delete Context",
	Description: "Deletes a context and everything inside it: its domains, concepts, tags and relation types. " +
		"The whole folder of the context is removed, also files that were added to it by hand. " +
		"When the context is not empty and confirm is not true, nothing is deleted, and the error says how much there is inside. " +
		"It also removes the relations that point into the context from other contexts, domains and concepts, " +
		"and each of them gets a new version. " +
		"expected_version must be the current version of the context, otherwise nothing changes. " +
		"Returns JSON that confirms the delete. deleted_count is the number of entities deleted inside the context, " +
		"and updated_entities lists the addresses of the changed entities.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) contextDelete(ctx context.Context, _ *mcp.CallToolRequest, in recursiveDeleteInput) (*mcp.CallToolResult, any, error) {
	return h.deleteWithContents(ctx, in, contextAddress)
}

var domainDeleteTool = &mcp.Tool{
	Name:  "domain_delete",
	Title: "Delete Domain",
	Description: "Deletes a domain and all its concepts. The whole folder of the domain is removed, also files that were added to it by hand. " +
		"When the domain has concepts and confirm is not true, nothing is deleted, and the error says how many concepts there are. " +
		"It also removes the relations that point to the domain or its concepts from other contexts, domains and concepts, " +
		"and each of them gets a new version. " +
		"expected_version must be the current version of the domain, otherwise nothing changes. " +
		"Returns JSON that confirms the delete. deleted_count is the number of deleted concepts, " +
		"and updated_entities lists the addresses of the changed entities.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) domainDelete(ctx context.Context, _ *mcp.CallToolRequest, in recursiveDeleteInput) (*mcp.CallToolResult, any, error) {
	return h.deleteWithContents(ctx, in, domainAddress)
}

func (h *handlers) deleteWithContents(ctx context.Context, in recursiveDeleteInput, rule addressRule) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, rule)
	if err != nil {
		return nil, nil, err
	}

	var deleted int

	updated, err := h.deleteKnowledge(ctx, u, func(current string, inside []*uri.URI) error {
		entity, checkErr := parseKnowledge(u.Entity, current)
		if checkErr != nil {
			return checkErr
		}

		if checkErr = checkRevision(u, entity.schema, *entity.version, &in.ExpectedVersion); checkErr != nil {
			return checkErr
		}

		deleted = len(inside)
		if deleted > 0 && !in.Confirm {
			return outputs.ConfirmationRequired(u, inside)
		}

		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	data, err := json.Marshal(struct {
		deletedItem
		DeletedCount    int      `json:"deleted_count"`
		UpdatedEntities []string `json:"updated_entities"`
	}{deletedItem: newDeletedItem(u), DeletedCount: deleted, UpdatedEntities: updated})
	if err != nil {
		return nil, nil, err
	}

	return textResult(string(data)), nil, nil
}

func (h *handlers) deleteKnowledge(ctx context.Context, u *uri.URI, check func(current string, inside []*uri.URI) error) ([]string, error) {
	updated, err := h.idx.DeleteKnowledge(ctx, u, h.readFile,
		func(current []byte, inside []*uri.URI) error { return check(string(current), inside) },
		func(source *uri.URI, current []byte) (index.EntityState, error) {
			return h.withoutRelationsTo(u, source, string(current))
		},
	)
	if errors.Is(err, index.ErrNotFound) {
		return nil, outputs.NotFound(u.Entity, u.Raw)
	}

	if err != nil {
		return nil, err
	}

	h.wake()

	return updated, nil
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
		return target.Contains(r.Target)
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

package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/outputs"
	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
)

var tagUpdateTool = &mcp.Tool{
	Name:  "tag_update",
	Title: "Update Tag",
	Description: "Changes the description or the allowed entity types of a tag. " +
		"Parameters that are left out keep their current value. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns the updated file as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type tagUpdateInput struct {
	URI             string   `json:"uri" jsonschema:"the address of the tag to update"`
	Description     *string  `json:"description,omitempty" jsonschema:"the new description"`
	AllowedEntities []string `json:"allowed-entities,omitempty" jsonschema:"the new entity types the tag may be applied to: context, domain and concept. An empty list allows all three."`
	ExpectedVersion int      `json:"expected_version" jsonschema:"the version that you read, to detect changes by others"`
}

func (h *handlers) tagUpdate(ctx context.Context, _ *mcp.CallToolRequest, in tagUpdateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, tagAddress)
	if err != nil {
		return nil, nil, err
	}

	if in.Description == nil && in.AllowedEntities == nil {
		return nil, nil, nothingToChange("description, allowed-entities")
	}

	body, err := optionalBody(in.Description)
	if err != nil {
		return nil, nil, err
	}

	allowed, err := optionalEntityTypes("allowed-entities", in.AllowedEntities)
	if err != nil {
		return nil, nil, err
	}

	return h.updateEntity(ctx, u, func(current string) (index.EntityUpdate, error) {
		tag, err := model.ParseTag(current)
		if err != nil {
			return index.EntityUpdate{}, err
		}

		if err = checkRevision(u, tag.Schema, tag.Version, &in.ExpectedVersion); err != nil {
			return index.EntityUpdate{}, err
		}

		if allowed != nil {
			tag.AllowedEntities = allowed
		}

		tag.Body = valueOr(body, tag.Body)
		tag.Version++
		tag.LastUpdate = h.timestamp()

		content, err := model.EncodeTag(tag)

		return index.EntityUpdate{Content: []byte(content)}, err
	})
}

var relationUpdateTool = &mcp.Tool{
	Name:  "relation_update",
	Title: "Update Relation Type",
	Description: "Changes the description or the constraints of a relation type. " +
		"Parameters that are left out keep their current value. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns the updated file as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type relationUpdateInput struct {
	URI                   string   `json:"uri" jsonschema:"the address of the relation type to update"`
	Description           *string  `json:"description,omitempty" jsonschema:"the new description"`
	AllowedSourceEntities []string `json:"allowed-source-entities,omitempty" jsonschema:"the new entity types a link may start from: context, domain and concept. An empty list allows all three."`
	AllowedTargetEntities []string `json:"allowed-target-entities,omitempty" jsonschema:"the new entity types a link may point to: context, domain and concept. An empty list allows all three."`
	Transitive            *bool    `json:"transitive,omitempty" jsonschema:"true when A linked to B and B linked to C means that A is also linked to C"`
	Symmetric             *bool    `json:"symmetric,omitempty" jsonschema:"true when A linked to B means that B is also linked to A"`
	ExpectedVersion       int      `json:"expected_version" jsonschema:"the version that you read, to detect changes by others"`
}

func (in relationUpdateInput) isEmpty() bool {
	return in.Description == nil &&
		in.AllowedSourceEntities == nil && in.AllowedTargetEntities == nil &&
		in.Transitive == nil && in.Symmetric == nil
}

func (h *handlers) relationUpdate(ctx context.Context, _ *mcp.CallToolRequest, in relationUpdateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, relationAddress)
	if err != nil {
		return nil, nil, err
	}

	if in.isEmpty() {
		return nil, nil, nothingToChange("description, allowed-source-entities, allowed-target-entities, transitive, symmetric")
	}

	body, err := optionalBody(in.Description)
	if err != nil {
		return nil, nil, err
	}

	sources, err := optionalEntityTypes("allowed-source-entities", in.AllowedSourceEntities)
	if err != nil {
		return nil, nil, err
	}

	targets, err := optionalEntityTypes("allowed-target-entities", in.AllowedTargetEntities)
	if err != nil {
		return nil, nil, err
	}

	return h.updateEntity(ctx, u, func(current string) (index.EntityUpdate, error) {
		relation, err := model.ParseRelationType(current)
		if err != nil {
			return index.EntityUpdate{}, err
		}

		if err = checkRevision(u, relation.Schema, relation.Version, &in.ExpectedVersion); err != nil {
			return index.EntityUpdate{}, err
		}

		if sources != nil {
			relation.AllowedSourceEntities = sources
		}

		if targets != nil {
			relation.AllowedTargetEntities = targets
		}

		relation.Transitive = valueOr(in.Transitive, relation.Transitive)
		relation.Symmetric = valueOr(in.Symmetric, relation.Symmetric)
		relation.Body = valueOr(body, relation.Body)
		relation.Version++
		relation.LastUpdate = h.timestamp()

		content, err := model.EncodeRelationType(relation)

		return index.EntityUpdate{Content: []byte(content)}, err
	})
}

var contextUpdateTool = &mcp.Tool{
	Name:  "context_update",
	Title: "Update Context",
	Description: "Changes the display name or the description of a context. " +
		"Parameters that are left out keep their current value. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns the updated file as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

var domainUpdateTool = &mcp.Tool{
	Name:  "domain_update",
	Title: "Update Domain",
	Description: "Changes the display name or the description of a domain. " +
		"Parameters that are left out keep their current value. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns the updated file as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

var conceptUpdateTool = &mcp.Tool{
	Name:  "concept_update",
	Title: "Update Concept",
	Description: "Changes the display name or the description of a concept. " +
		"Parameters that are left out keep their current value. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns the updated file as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type entityUpdateInput struct {
	URI             string  `json:"uri" jsonschema:"the address of the entity to update"`
	Name            *string `json:"name,omitempty" jsonschema:"the new display name, one line of at most 200 characters"`
	Description     *string `json:"description,omitempty" jsonschema:"the new description, in Markdown"`
	ExpectedVersion int     `json:"expected_version" jsonschema:"the version that you read, to detect changes by others"`
}

func (h *handlers) contextUpdate(ctx context.Context, _ *mcp.CallToolRequest, in entityUpdateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, contextAddress)
	if err != nil {
		return nil, nil, err
	}

	body, err := checkEntityUpdate(in)
	if err != nil {
		return nil, nil, err
	}

	return h.updateEntity(ctx, u, func(current string) (index.EntityUpdate, error) {
		knowledge, err := model.ParseContext(current)
		if err != nil {
			return index.EntityUpdate{}, err
		}

		if err = checkRevision(u, knowledge.Schema, knowledge.Version, &in.ExpectedVersion); err != nil {
			return index.EntityUpdate{}, err
		}

		knowledge.Name = valueOr(in.Name, knowledge.Name)
		knowledge.Body = valueOr(body, knowledge.Body)
		knowledge.Version++
		knowledge.LastUpdate = h.timestamp()

		content, err := model.EncodeContext(knowledge)

		return index.EntityUpdate{Name: knowledge.Name, Tags: knowledge.Tags, Relations: knowledge.Relations, Content: []byte(content)}, err
	})
}

func (h *handlers) domainUpdate(ctx context.Context, _ *mcp.CallToolRequest, in entityUpdateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, domainAddress)
	if err != nil {
		return nil, nil, err
	}

	body, err := checkEntityUpdate(in)
	if err != nil {
		return nil, nil, err
	}

	return h.updateEntity(ctx, u, func(current string) (index.EntityUpdate, error) {
		domain, err := model.ParseDomain(current)
		if err != nil {
			return index.EntityUpdate{}, err
		}

		if err = checkRevision(u, domain.Schema, domain.Version, &in.ExpectedVersion); err != nil {
			return index.EntityUpdate{}, err
		}

		domain.Name = valueOr(in.Name, domain.Name)
		domain.Body = valueOr(body, domain.Body)
		domain.Version++
		domain.LastUpdate = h.timestamp()

		content, err := model.EncodeDomain(domain)

		return index.EntityUpdate{Name: domain.Name, Tags: domain.Tags, Relations: domain.Relations, Content: []byte(content)}, err
	})
}

func (h *handlers) conceptUpdate(ctx context.Context, _ *mcp.CallToolRequest, in entityUpdateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, conceptAddress)
	if err != nil {
		return nil, nil, err
	}

	body, err := checkEntityUpdate(in)
	if err != nil {
		return nil, nil, err
	}

	return h.updateEntity(ctx, u, func(current string) (index.EntityUpdate, error) {
		concept, err := model.ParseConcept(current)
		if err != nil {
			return index.EntityUpdate{}, err
		}

		if err = checkRevision(u, concept.Schema, concept.Version, &in.ExpectedVersion); err != nil {
			return index.EntityUpdate{}, err
		}

		concept.Name = valueOr(in.Name, concept.Name)
		concept.Body = valueOr(body, concept.Body)
		concept.Version++
		concept.LastUpdate = h.timestamp()

		content, err := model.EncodeConcept(concept)

		return index.EntityUpdate{Name: concept.Name, Tags: concept.Tags, Relations: concept.Relations, Content: []byte(content)}, err
	})
}

func (h *handlers) updateEntity(
	ctx context.Context,
	u *uri.URI,
	change func(current string) (index.EntityUpdate, error),
) (*mcp.CallToolResult, any, error) {
	updated, err := h.saveChange(ctx, u, func(current string, _ index.LoadFunc) (index.EntityUpdate, error) {
		return change(current)
	})
	if err != nil {
		return nil, nil, err
	}

	return textResult(updated), nil, nil
}

func (h *handlers) saveChange(
	ctx context.Context,
	u *uri.URI,
	change func(current string, load index.LoadFunc) (index.EntityUpdate, error),
) (string, error) {
	var updated string

	err := h.idx.UpdateEntity(ctx, u, h.readFile, func(current []byte, load index.LoadFunc) (index.EntityUpdate, error) {
		update, err := change(string(current), load)
		updated = string(update.Content)

		return update, err
	})
	if errors.Is(err, index.ErrNotFound) {
		return "", outputs.NotFound(u.Entity, u.Raw)
	}

	if err != nil {
		return "", err
	}

	h.wake()

	return updated, nil
}

func (h *handlers) readFile(u *uri.URI) ([]byte, error) {
	content, err := storage.ReadFile(h.rootDir, u)
	if err != nil {
		return nil, fmt.Errorf("the index lists %s, but its file cannot be read; restart the server with --rebuild-db: %w", u, err)
	}

	return content, nil
}

func checkEntityUpdate(in entityUpdateInput) (*string, error) {
	if in.Name == nil && in.Description == nil {
		return nil, nothingToChange("name, description")
	}

	if in.Name != nil {
		if err := checkName(*in.Name); err != nil {
			return nil, err
		}
	}

	return optionalBody(in.Description)
}

func nothingToChange(parameters string) error {
	return outputs.ValidationFailed(parameters, nil, "at least one of them must be given")
}

func optionalBody(description *string) (*string, error) {
	if description == nil {
		return nil, nil
	}

	body, err := descriptionBody(*description)
	if err != nil {
		return nil, err
	}

	return &body, nil
}

func optionalEntityTypes(field string, values []string) ([]string, error) {
	if values == nil {
		return nil, nil
	}

	return allowedEntities(field, values)
}

func checkRevision(u *uri.URI, schema, version int, expectedVersion *int) error {
	if schema != schemaVersion {
		return outputs.SchemaUnsupported(schema, schemaVersion)
	}

	if expectedVersion != nil && version != *expectedVersion {
		return outputs.VersionConflict(u.Raw, *expectedVersion, version)
	}

	return nil
}

func valueOr[T any](value *T, current T) T {
	if value == nil {
		return current
	}

	return *value
}

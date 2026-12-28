package tools

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/outputs"
	"github.com/jjmrocha/scio/internal/uri"
)

type addRelationInput struct {
	URI             string `json:"uri" jsonschema:"the address of the entity that gets the relation"`
	Relation        string `json:"relation" jsonschema:"the full address of the relation type, such as scio://relations/implements"`
	Target          string `json:"target" jsonschema:"the address of the context, domain or concept that the relation points to"`
	ExpectedVersion *int   `json:"expected_version,omitempty" jsonschema:"the version that you read, to detect changes by others"`
}

type removeRelationInput struct {
	URI             string `json:"uri" jsonschema:"the address of the entity that has the relation"`
	Relation        string `json:"relation" jsonschema:"the full address of the relation type"`
	Target          string `json:"target" jsonschema:"the address that the relation points to"`
	ExpectedVersion int    `json:"expected_version" jsonschema:"the version that you read, to detect changes by others"`
}

var contextAddRelationTool = &mcp.Tool{
	Name:  "context_add_relation",
	Title: "Add Relation to Context",
	Description: "Adds a relation from a context to another context, domain or concept. " +
		"The relation type must allow both entity types, and must be global or from the same context as the context. " +
		"Without expected_version, the relation is added to whatever version is current. " +
		"Returns JSON with the new version of the context.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) contextAddRelation(ctx context.Context, _ *mcp.CallToolRequest, in addRelationInput) (*mcp.CallToolResult, any, error) {
	return h.addRelation(ctx, in, contextAddress)
}

var contextRemoveRelationTool = &mcp.Tool{
	Name:  "context_remove_relation",
	Title: "Remove Relation from Context",
	Description: "Removes a relation from a context. The relation type and the target are not deleted. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns JSON with the new version of the context.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) contextRemoveRelation(ctx context.Context, _ *mcp.CallToolRequest, in removeRelationInput) (*mcp.CallToolResult, any, error) {
	return h.removeRelation(ctx, in, contextAddress)
}

var domainAddRelationTool = &mcp.Tool{
	Name:  "domain_add_relation",
	Title: "Add Relation to Domain",
	Description: "Adds a relation from a domain to another context, domain or concept. " +
		"The relation type must allow both entity types, and must be global or from the same context as the domain. " +
		"Without expected_version, the relation is added to whatever version is current. " +
		"Returns JSON with the new version of the domain.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) domainAddRelation(ctx context.Context, _ *mcp.CallToolRequest, in addRelationInput) (*mcp.CallToolResult, any, error) {
	return h.addRelation(ctx, in, domainAddress)
}

var domainRemoveRelationTool = &mcp.Tool{
	Name:  "domain_remove_relation",
	Title: "Remove Relation from Domain",
	Description: "Removes a relation from a domain. The relation type and the target are not deleted. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns JSON with the new version of the domain.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) domainRemoveRelation(ctx context.Context, _ *mcp.CallToolRequest, in removeRelationInput) (*mcp.CallToolResult, any, error) {
	return h.removeRelation(ctx, in, domainAddress)
}

var conceptAddRelationTool = &mcp.Tool{
	Name:  "concept_add_relation",
	Title: "Add Relation to Concept",
	Description: "Adds a relation from a concept to another context, domain or concept. " +
		"The relation type must allow both entity types, and must be global or from the same context as the concept. " +
		"Without expected_version, the relation is added to whatever version is current. " +
		"Returns JSON with the new version of the concept.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) conceptAddRelation(ctx context.Context, _ *mcp.CallToolRequest, in addRelationInput) (*mcp.CallToolResult, any, error) {
	return h.addRelation(ctx, in, conceptAddress)
}

var conceptRemoveRelationTool = &mcp.Tool{
	Name:  "concept_remove_relation",
	Title: "Remove Relation from Concept",
	Description: "Removes a relation from a concept. The relation type and the target are not deleted. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns JSON with the new version of the concept.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

func (h *handlers) conceptRemoveRelation(ctx context.Context, _ *mcp.CallToolRequest, in removeRelationInput) (*mcp.CallToolResult, any, error) {
	return h.removeRelation(ctx, in, conceptAddress)
}

func (h *handlers) addRelation(ctx context.Context, in addRelationInput, rule addressRule) (*mcp.CallToolResult, any, error) {
	link, err := parseLink(in, rule)
	if err != nil {
		return nil, nil, err
	}

	ref := model.RelationRef{Type: link.relation.Raw, Target: link.target.Raw}

	return h.changeKnowledge(ctx, link.source, in.ExpectedVersion, "relation added", func(entity *knowledgeEntity, load index.LoadFunc) error {
		if hasRelation(*entity.relations, ref) {
			return outputs.DuplicateRelation(link.source, ref)
		}

		if err := checkRelationAllowed(load, link); err != nil {
			return err
		}

		*entity.relations = append(*entity.relations, ref)

		return nil
	})
}

func (h *handlers) removeRelation(ctx context.Context, in removeRelationInput, rule addressRule) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, rule)
	if err != nil {
		return nil, nil, err
	}

	ref := model.RelationRef{Type: in.Relation, Target: in.Target}

	return h.changeKnowledge(ctx, u, &in.ExpectedVersion, "relation removed", func(entity *knowledgeEntity, _ index.LoadFunc) error {
		if !hasRelation(*entity.relations, ref) {
			return outputs.RelationNotOnEntity(u, ref)
		}

		*entity.relations = slices.DeleteFunc(*entity.relations, func(r model.RelationRef) bool { return sameRelation(r, ref) })

		return nil
	})
}

type relationLink struct {
	source   *uri.URI
	relation *uri.URI
	target   *uri.URI
}

func parseLink(in addRelationInput, rule addressRule) (*relationLink, error) {
	source, err := parseAddress(in.URI, rule)
	if err != nil {
		return nil, err
	}

	relation, err := parseAddress(in.Relation, relationAddress)
	if err != nil {
		return nil, err
	}

	target, err := parseTarget(in.Target)
	if err != nil {
		return nil, err
	}

	if target.Raw == source.Raw {
		return nil, outputs.ValidationFailed("target", in.Target, "must not be the entity itself")
	}

	if !inScope(source, relation) {
		return nil, outputs.ScopeViolation(source, relation.Raw)
	}

	return &relationLink{source: source, relation: relation, target: target}, nil
}

const targetPattern = `^scio://contexts/[a-z0-9][a-z0-9-]*(/domains/[a-z0-9][a-z0-9-]*(/concepts/[a-z0-9][a-z0-9-]*)?)?$`

func parseTarget(raw string) (*uri.URI, error) {
	u, err := uri.Parse(strings.ToLower(raw))
	if err != nil || u.Entity == model.EntityTypeTag || u.Entity == model.EntityTypeRelation {
		return nil, outputs.InvalidURIFormat(raw, targetPattern)
	}

	return u, nil
}

func hasRelation(refs []model.RelationRef, ref model.RelationRef) bool {
	return slices.ContainsFunc(refs, func(r model.RelationRef) bool { return sameRelation(r, ref) })
}

func sameRelation(a, b model.RelationRef) bool {
	return strings.EqualFold(a.Type, b.Type) && strings.EqualFold(a.Target, b.Target)
}

func checkRelationAllowed(load index.LoadFunc, link *relationLink) error {
	ref := model.RelationRef{Type: link.relation.Raw, Target: link.target.Raw}

	content, err := load(link.relation)
	if errors.Is(err, index.ErrNotFound) {
		return outputs.RelationTypeNotFound(link.source, link.relation.Raw)
	}

	if err != nil {
		return err
	}

	relation, err := model.ParseRelationType(string(content))
	if err != nil {
		return err
	}

	if err = checkRevision(link.relation, relation.Schema, relation.Version, nil); err != nil {
		return err
	}

	_, err = load(link.target)
	if errors.Is(err, index.ErrNotFound) {
		return outputs.TargetNotFound(link.source, ref)
	}

	if err != nil {
		return err
	}

	if !allowsType(relation.AllowedSourceEntities, link.source.Entity) {
		return outputs.RelationSourceMismatch(link.source, link.relation.Raw, relation.AllowedSourceEntities)
	}

	if !allowsType(relation.AllowedTargetEntities, link.target.Entity) {
		return outputs.RelationTargetMismatch(link.source, ref, link.target.Entity, relation.AllowedTargetEntities)
	}

	return nil
}

func allowsType(allowed []string, entityType string) bool {
	return len(allowed) == 0 || slices.Contains(allowed, entityType)
}

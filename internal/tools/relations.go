package tools

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jjmrocha/go-algo/sets"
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

	ref := link.ref()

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

func (l *relationLink) ref() model.RelationRef {
	return model.RelationRef{Type: l.relation.Raw, Target: l.target.Raw}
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
		return nil, errTargetIsSource(in.Target)
	}

	if !inScope(source, relation) {
		return nil, outputs.ScopeViolation(source, relation.Raw)
	}

	return &relationLink{source: source, relation: relation, target: target}, nil
}

func errTargetIsSource(raw string) error {
	return outputs.ValidationFailed("target", raw, "must not be the entity itself")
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
	relationType, err := loadRelationType(load, link.source, link.relation)
	if err != nil {
		return err
	}

	if err = checkTargetExists(load, link.source, link.ref(), link.target); err != nil {
		return err
	}

	if err = checkSourceAllowed(link.source, link.relation, relationType); err != nil {
		return err
	}

	return checkTargetAllowed(link.source, link.ref(), link.target.Entity, relationType)
}

func loadRelationType(load index.LoadFunc, source, relation *uri.URI) (*model.RelationType, error) {
	content, err := load(relation)
	if errors.Is(err, index.ErrNotFound) {
		return nil, outputs.RelationTypeNotFound(source, relation.Raw)
	}

	if err != nil {
		return nil, err
	}

	relationType, err := model.ParseRelationType(string(content))
	if err != nil {
		return nil, err
	}

	if err = checkRevision(relation, relationType.Schema, relationType.Version, nil); err != nil {
		return nil, err
	}

	return relationType, nil
}

func checkTargetExists(load index.LoadFunc, source *uri.URI, ref model.RelationRef, target *uri.URI) error {
	_, err := load(target)
	if errors.Is(err, index.ErrNotFound) {
		return outputs.TargetNotFound(source, ref)
	}

	return err
}

func checkSourceAllowed(source, relation *uri.URI, relationType *model.RelationType) error {
	if !allowsType(relationType.AllowedSourceEntities, source.Entity) {
		return outputs.RelationSourceMismatch(source, relation.Raw, relationType.AllowedSourceEntities)
	}

	return nil
}

func checkTargetAllowed(source *uri.URI, ref model.RelationRef, targetType string, relationType *model.RelationType) error {
	if !allowsType(relationType.AllowedTargetEntities, targetType) {
		return outputs.RelationTargetMismatch(source, ref, targetType, relationType.AllowedTargetEntities)
	}

	return nil
}

func allowsType(allowed []string, entityType string) bool {
	return len(allowed) == 0 || slices.Contains(allowed, entityType)
}

type relationInput struct {
	Type   string `json:"type" jsonschema:"the full address of the relation type, such as scio://relations/implements"`
	Target string `json:"target" jsonschema:"the address of the context, domain or concept that the relation points to"`
}

func (in relationInput) ref() model.RelationRef {
	return model.RelationRef{Type: strings.ToLower(in.Type), Target: strings.ToLower(in.Target)}
}

const repeatedRelation = "the list has this relation more than once"

// checkRelations returns the failed items of a list. A relation with a wrong type and a wrong target gives two.
// The error is for problems that the caller cannot fix.
func checkRelations(load index.LoadFunc, u *uri.URI, relations []relationInput) ([]outputs.FailedItem, error) {
	var failed []outputs.FailedItem
	var err error

	seen := sets.New[model.RelationRef]()

	for _, in := range relations {
		if seen.Contains(in.ref()) {
			failed = append(failed, outputs.FailedItem{Type: itemRelationTarget, URI: in.Target, Reason: repeatedRelation})
			continue
		}

		seen.Add(in.ref())

		typeErr, targetErr := checkListedRelation(load, u, in)

		if failed, err = appendFailure(failed, itemRelationType, in.Type, typeErr); err != nil {
			return nil, err
		}

		if failed, err = appendFailure(failed, itemRelationTarget, in.Target, targetErr); err != nil {
			return nil, err
		}
	}

	return failed, nil
}

func checkListedRelation(load index.LoadFunc, u *uri.URI, in relationInput) (typeErr, targetErr error) {
	relationType, typeErr := usableRelationType(load, u, in.Type)

	target, targetErr := parseTarget(in.Target)
	if targetErr != nil {
		return typeErr, targetErr
	}

	if target.Raw == u.Raw {
		return typeErr, errTargetIsSource(in.Target)
	}

	if targetErr = checkTargetExists(load, u, in.ref(), target); targetErr != nil || typeErr != nil {
		return typeErr, targetErr
	}

	return nil, checkTargetAllowed(u, in.ref(), target.Entity, relationType)
}

func usableRelationType(load index.LoadFunc, source *uri.URI, raw string) (*model.RelationType, error) {
	relation, err := parseAddress(raw, relationAddress)
	if err != nil {
		return nil, err
	}

	if !inScope(source, relation) {
		return nil, outputs.ScopeViolation(source, relation.Raw)
	}

	relationType, err := loadRelationType(load, source, relation)
	if err != nil {
		return nil, err
	}

	return relationType, checkSourceAllowed(source, relation, relationType)
}

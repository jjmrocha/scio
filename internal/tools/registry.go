package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jjmrocha/go-algo/fn"
	"github.com/jjmrocha/go-algo/sets"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/outputs"
	"github.com/jjmrocha/scio/internal/uri"
)

var tagCreateTool = &mcp.Tool{
	Name:  "tag_create",
	Title: "Create Tag",
	Description: "Creates a tag, either global or inside an existing context. " +
		"The uri is its permanent address, such as scio://tags/critical or scio://contexts/ecommerce/tags/local-tag. " +
		"broader places the tag below more general tags. Each of them lists the new tag in narrower, and gets a new version. " +
		"When a tag in broader is not valid, nothing is created, and the error lists every item to fix. " +
		"Returns the created tag as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type tagCreateInput struct {
	URI             string   `json:"uri" jsonschema:"the tag address, such as scio://tags/critical (global) or scio://contexts/ecommerce/tags/local-tag (inside a context)"`
	Description     string   `json:"description" jsonschema:"what the tag means and when to apply it"`
	AllowedEntities []string `json:"allowed-entities" jsonschema:"the entity types the tag may be applied to: context, domain and concept. An empty list allows all three."`
	Broader         []string `json:"broader,omitempty" jsonschema:"the full addresses of existing, more general tags, such as scio://tags/rule. A global tag allows only global tags here. A tag inside a context also allows tags of the same context."`
}

func (h *handlers) tagCreate(ctx context.Context, _ *mcp.CallToolRequest, in tagCreateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, tagAddress)
	if err != nil {
		return nil, nil, err
	}

	body, err := descriptionBody(in.Description)
	if err != nil {
		return nil, nil, err
	}

	allowed, err := allowedEntities("allowed-entities", in.AllowedEntities)
	if err != nil {
		return nil, nil, err
	}

	timestamp := h.timestamp()

	content, err := model.EncodeTag(&model.Tag{
		Entity:          model.EntityTypeTag,
		Schema:          schemaVersion,
		URI:             u.Raw,
		Version:         firstVersion,
		Created:         timestamp,
		LastUpdate:      timestamp,
		AllowedEntities: allowed,
		Broader:         fn.Map(in.Broader, strings.ToLower),
		Body:            body,
	})
	if err != nil {
		return nil, nil, err
	}

	return h.createEntity(ctx, u, index.EntityState{Content: []byte(content)}, func(load index.LoadFunc) ([]index.EntityChange, error) {
		return h.linkBroader(load, u, in.Broader)
	})
}

var relationCreateTool = &mcp.Tool{
	Name:  "relation_create",
	Title: "Create Relation Type",
	Description: "Creates a relation type: a named kind of link between entities, either global or inside an existing context. " +
		"The uri is its permanent address, such as scio://relations/implements or scio://contexts/ecommerce/relations/local-rel. " +
		"Returns the created relation type as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type relationCreateInput struct {
	URI                   string   `json:"uri" jsonschema:"the relation type address, such as scio://relations/implements (global) or scio://contexts/ecommerce/relations/local-rel (inside a context)"`
	Description           string   `json:"description" jsonschema:"what the relation type means and how to use it"`
	AllowedSourceEntities []string `json:"allowed-source-entities" jsonschema:"the entity types a link may start from: context, domain and concept. An empty list allows all three."`
	AllowedTargetEntities []string `json:"allowed-target-entities" jsonschema:"the entity types a link may point to: context, domain and concept. An empty list allows all three."`
	Transitive            bool     `json:"transitive" jsonschema:"true when A linked to B and B linked to C means that A is also linked to C"`
	Symmetric             bool     `json:"symmetric" jsonschema:"true when A linked to B means that B is also linked to A"`
}

func (h *handlers) relationCreate(ctx context.Context, _ *mcp.CallToolRequest, in relationCreateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, relationAddress)
	if err != nil {
		return nil, nil, err
	}

	body, err := descriptionBody(in.Description)
	if err != nil {
		return nil, nil, err
	}

	sources, err := allowedEntities("allowed-source-entities", in.AllowedSourceEntities)
	if err != nil {
		return nil, nil, err
	}

	targets, err := allowedEntities("allowed-target-entities", in.AllowedTargetEntities)
	if err != nil {
		return nil, nil, err
	}

	timestamp := h.timestamp()

	content, err := model.EncodeRelationType(&model.RelationType{
		Entity:                model.EntityTypeRelation,
		Schema:                schemaVersion,
		URI:                   u.Raw,
		Version:               firstVersion,
		Created:               timestamp,
		LastUpdate:            timestamp,
		AllowedSourceEntities: sources,
		AllowedTargetEntities: targets,
		Transitive:            in.Transitive,
		Symmetric:             in.Symmetric,
		Body:                  body,
	})
	if err != nil {
		return nil, nil, err
	}

	return h.createEntity(ctx, u, index.EntityState{Content: []byte(content)}, nil)
}

var contextCreateTool = &mcp.Tool{
	Name:  "context_create",
	Title: "Create Context",
	Description: "Creates a context: the top-level knowledge area for an application, product or repository. " +
		"The uri is its permanent address, such as scio://contexts/e-commerce-platform. " +
		"When a tag or a relation is not valid, nothing is created, and the error lists every item to fix. " +
		"Returns the created context as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

var domainCreateTool = &mcp.Tool{
	Name:  "domain_create",
	Title: "Create Domain",
	Description: "Creates a domain inside an existing context. " +
		"The uri is its permanent address, such as scio://contexts/ecommerce/domains/business-rules. " +
		"When a tag or a relation is not valid, nothing is created, and the error lists every item to fix. " +
		"Returns the created domain as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

var conceptCreateTool = &mcp.Tool{
	Name:  "concept_create",
	Title: "Create Concept",
	Description: "Creates a concept inside an existing domain. " +
		"The uri is its permanent address, such as scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation. " +
		"When a tag, a relation or a source is not valid, nothing is created, and the error lists every item to fix. " +
		"Returns the created concept as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type entityCreateInput struct {
	URI         string          `json:"uri" jsonschema:"the permanent address of the new entity"`
	Name        string          `json:"name" jsonschema:"the display name, one line of at most 200 characters"`
	Description string          `json:"description" jsonschema:"what the entity covers, in Markdown"`
	Tags        []string        `json:"tags,omitempty" jsonschema:"the full addresses of existing tags for the new entity, such as scio://tags/critical"`
	Relations   []relationInput `json:"relations,omitempty" jsonschema:"the relations from the new entity to existing entities"`
}

type conceptCreateInput struct {
	entityCreateInput
	Sources []sourceInput `json:"sources,omitempty" jsonschema:"the files and web pages that support the concept"`
}

func (h *handlers) contextCreate(ctx context.Context, _ *mcp.CallToolRequest, in entityCreateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, contextAddress)
	if err != nil {
		return nil, nil, err
	}

	if err = checkName(in.Name); err != nil {
		return nil, nil, err
	}

	body, err := descriptionBody(in.Description)
	if err != nil {
		return nil, nil, err
	}

	tags := fn.Map(in.Tags, strings.ToLower)
	relations := fn.Map(in.Relations, relationInput.ref)
	timestamp := h.timestamp()

	content, err := model.EncodeContext(&model.Context{
		Entity:     model.EntityTypeContext,
		Schema:     schemaVersion,
		URI:        u.Raw,
		Name:       in.Name,
		Version:    firstVersion,
		Created:    timestamp,
		LastUpdate: timestamp,
		Tags:       tags,
		Relations:  relations,
		Body:       body,
	})
	if err != nil {
		return nil, nil, err
	}

	state := index.EntityState{Name: in.Name, Tags: tags, Relations: relations, Content: []byte(content)}

	return h.createEntity(ctx, u, state, checkItems(u, in, nil))
}

func (h *handlers) domainCreate(ctx context.Context, _ *mcp.CallToolRequest, in entityCreateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, domainAddress)
	if err != nil {
		return nil, nil, err
	}

	if err = checkName(in.Name); err != nil {
		return nil, nil, err
	}

	body, err := descriptionBody(in.Description)
	if err != nil {
		return nil, nil, err
	}

	tags := fn.Map(in.Tags, strings.ToLower)
	relations := fn.Map(in.Relations, relationInput.ref)
	timestamp := h.timestamp()

	content, err := model.EncodeDomain(&model.Domain{
		Entity:     model.EntityTypeDomain,
		Schema:     schemaVersion,
		URI:        u.Raw,
		Name:       in.Name,
		Version:    firstVersion,
		Created:    timestamp,
		LastUpdate: timestamp,
		Tags:       tags,
		Relations:  relations,
		Body:       body,
	})
	if err != nil {
		return nil, nil, err
	}

	state := index.EntityState{Name: in.Name, Tags: tags, Relations: relations, Content: []byte(content)}

	return h.createEntity(ctx, u, state, checkItems(u, in, nil))
}

func (h *handlers) conceptCreate(ctx context.Context, _ *mcp.CallToolRequest, in conceptCreateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, conceptAddress)
	if err != nil {
		return nil, nil, err
	}

	if err = checkName(in.Name); err != nil {
		return nil, nil, err
	}

	body, err := descriptionBody(in.Description)
	if err != nil {
		return nil, nil, err
	}

	sources, failedSources := parseSources(in.Sources)
	tags := fn.Map(in.Tags, strings.ToLower)
	relations := fn.Map(in.Relations, relationInput.ref)
	timestamp := h.timestamp()

	content, err := model.EncodeConcept(&model.Concept{
		Entity:     model.EntityTypeConcept,
		Schema:     schemaVersion,
		URI:        u.Raw,
		Name:       in.Name,
		Version:    firstVersion,
		Created:    timestamp,
		LastUpdate: timestamp,
		Tags:       tags,
		Relations:  relations,
		Sources:    sources,
		Body:       body,
	})
	if err != nil {
		return nil, nil, err
	}

	state := index.EntityState{Name: in.Name, Tags: tags, Relations: relations, Content: []byte(content)}

	return h.createEntity(ctx, u, state, checkItems(u, in.entityCreateInput, failedSources))
}

const (
	itemTag            = "tag"
	itemRelationType   = "relation_type"
	itemRelationTarget = "relation_target"
	itemSource         = "source"
	itemBroader        = "broader"
)

// checkItems returns the check of all lists in a create call. It reports every wrong item in one error.
func checkItems(u *uri.URI, in entityCreateInput, failedSources []outputs.FailedItem) func(load index.LoadFunc) ([]index.EntityChange, error) {
	return func(load index.LoadFunc) ([]index.EntityChange, error) {
		failed, err := checkTags(load, u, in.Tags)
		if err != nil {
			return nil, err
		}

		failedRelations, err := checkRelations(load, u, in.Relations)
		if err != nil {
			return nil, err
		}

		failed = slices.Concat(failed, failedRelations, failedSources)
		if len(failed) > 0 {
			return nil, outputs.BatchValidationFailed(u, failed)
		}

		return nil, nil
	}
}

// appendFailure adds a wrong item to failed. It returns err when the caller cannot fix the problem.
func appendFailure(failed []outputs.FailedItem, itemType, address string, err error) ([]outputs.FailedItem, error) {
	if err == nil {
		return failed, nil
	}

	if _, ok := errors.AsType[*outputs.AppError](err); !ok && !errors.Is(err, errRepeatedTag) {
		return nil, err
	}

	return append(failed, outputs.FailedItem{Type: itemType, URI: address, Reason: failureReason(err)}), nil
}

func (h *handlers) createEntity(
	ctx context.Context,
	u *uri.URI,
	entity index.EntityState,
	check func(load index.LoadFunc) ([]index.EntityChange, error),
) (*mcp.CallToolResult, any, error) {
	if err := h.idx.CreateEntity(ctx, u, entity, h.readFile, check); err != nil {
		switch {
		case errors.Is(err, index.ErrAlreadyExists):
			return nil, nil, outputs.AlreadyExists(u.Entity, u.Raw)
		case errors.Is(err, index.ErrParentNotFound):
			return nil, nil, outputs.ParentNotFound(u)
		default:
			return nil, nil, err
		}
	}

	h.wake()

	return textResult(string(entity.Content)), nil, nil
}

type addressRule struct {
	entityType string
	pattern    string
}

var (
	tagAddress = addressRule{
		entityType: model.EntityTypeTag,
		pattern:    `^scio://(contexts/[a-z0-9][a-z0-9-]*/)?tags/[a-z0-9][a-z0-9-]*$`,
	}
	relationAddress = addressRule{
		entityType: model.EntityTypeRelation,
		pattern:    `^scio://(contexts/[a-z0-9][a-z0-9-]*/)?relations/[a-z0-9][a-z0-9-]*$`,
	}
	contextAddress = addressRule{
		entityType: model.EntityTypeContext,
		pattern:    `^scio://contexts/[a-z0-9][a-z0-9-]*$`,
	}
	domainAddress = addressRule{
		entityType: model.EntityTypeDomain,
		pattern:    `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*$`,
	}
	conceptAddress = addressRule{
		entityType: model.EntityTypeConcept,
		pattern:    `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*/concepts/[a-z0-9][a-z0-9-]*$`,
	}
)

func parseAddress(raw string, rule addressRule) (*uri.URI, error) {
	u, err := uri.Parse(strings.ToLower(raw))
	if err != nil || u.Entity != rule.entityType {
		return nil, outputs.InvalidURIFormat(raw, rule.pattern)
	}

	return u, nil
}

const maxNameChars = 200

func checkName(name string) error {
	if strings.TrimSpace(name) == "" {
		return outputs.ValidationFailed("name", name, "must not be blank")
	}

	if strings.ContainsAny(name, "\r\n") {
		return outputs.ValidationFailed("name", name, "must be a single line")
	}

	if count := utf8.RuneCountInString(name); count > maxNameChars {
		return outputs.ValidationFailed("name", count, fmt.Sprintf("must be at most %d characters", maxNameChars))
	}

	return nil
}

func descriptionBody(description string) (string, error) {
	if strings.TrimSpace(description) == "" {
		return "", outputs.ValidationFailed("description", description, "must not be blank")
	}

	if len(description) > maxDescriptionBytes {
		return "", outputs.ValidationFailed("description", len(description),
			fmt.Sprintf("must be at most %d bytes", maxDescriptionBytes))
	}

	if !strings.HasSuffix(description, "\n") {
		return description + "\n", nil
	}

	return description, nil
}

// knowledgeTypes is also the order in which a file lists its allowed entity types.
var knowledgeTypes = []string{model.EntityTypeContext, model.EntityTypeDomain, model.EntityTypeConcept}

func allowedEntities(field string, values []string) ([]string, error) {
	if len(values) == 0 {
		return slices.Clone(knowledgeTypes), nil
	}

	chosen := sets.New[string]()

	for _, value := range values {
		entityType := strings.ToLower(value)

		if !slices.Contains(knowledgeTypes, entityType) {
			return nil, outputs.ValidationFailed(field, value, "each value must be context, domain or concept")
		}

		chosen.Add(entityType)
	}

	return fn.Filter(knowledgeTypes, chosen.Contains), nil
}

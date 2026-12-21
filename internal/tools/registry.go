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
	Description: "Creates a global tag. The uri is its permanent address, such as scio://tags/critical. " +
		"Returns the created tag as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type tagCreateInput struct {
	URI             string   `json:"uri" jsonschema:"the tag address, such as scio://tags/critical"`
	Description     string   `json:"description" jsonschema:"what the tag means and when to apply it"`
	AllowedEntities []string `json:"allowed-entities" jsonschema:"the entity types the tag may be applied to: context, domain and concept. An empty list allows all three."`
}

func (h *handlers) tagCreate(ctx context.Context, _ *mcp.CallToolRequest, in tagCreateInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, globalTagAddress)
	if err != nil {
		return nil, nil, err
	}

	body, err := descriptionBody(in.Description)
	if err != nil {
		return nil, nil, err
	}

	allowed, err := allowedEntities(in.AllowedEntities)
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
		Body:            body,
	})
	if err != nil {
		return nil, nil, err
	}

	return h.createEntity(ctx, u, "", content)
}

var contextCreateTool = &mcp.Tool{
	Name:  "context_create",
	Title: "Create Context",
	Description: "Creates a context: the top-level knowledge area for an application, product or repository. " +
		"The uri is its permanent address, such as scio://contexts/e-commerce-platform. " +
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
		"Returns the created concept as Markdown with a YAML header.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type entityCreateInput struct {
	URI         string `json:"uri" jsonschema:"the permanent address of the new entity"`
	Name        string `json:"name" jsonschema:"the display name, one line of at most 200 characters"`
	Description string `json:"description" jsonschema:"what the entity covers, in Markdown"`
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

	timestamp := h.timestamp()

	content, err := model.EncodeContext(&model.Context{
		Entity:     model.EntityTypeContext,
		Schema:     schemaVersion,
		URI:        u.Raw,
		Name:       in.Name,
		Version:    firstVersion,
		Created:    timestamp,
		LastUpdate: timestamp,
		Body:       body,
	})
	if err != nil {
		return nil, nil, err
	}

	return h.createEntity(ctx, u, in.Name, content)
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

	timestamp := h.timestamp()

	content, err := model.EncodeDomain(&model.Domain{
		Entity:     model.EntityTypeDomain,
		Schema:     schemaVersion,
		URI:        u.Raw,
		Name:       in.Name,
		Version:    firstVersion,
		Created:    timestamp,
		LastUpdate: timestamp,
		Body:       body,
	})
	if err != nil {
		return nil, nil, err
	}

	return h.createEntity(ctx, u, in.Name, content)
}

func (h *handlers) conceptCreate(ctx context.Context, _ *mcp.CallToolRequest, in entityCreateInput) (*mcp.CallToolResult, any, error) {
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

	timestamp := h.timestamp()

	content, err := model.EncodeConcept(&model.Concept{
		Entity:     model.EntityTypeConcept,
		Schema:     schemaVersion,
		URI:        u.Raw,
		Name:       in.Name,
		Version:    firstVersion,
		Created:    timestamp,
		LastUpdate: timestamp,
		Body:       body,
	})
	if err != nil {
		return nil, nil, err
	}

	return h.createEntity(ctx, u, in.Name, content)
}

func (h *handlers) createEntity(ctx context.Context, u *uri.URI, name, content string) (*mcp.CallToolResult, any, error) {
	if err := h.idx.CreateEntity(ctx, u, name, []byte(content)); err != nil {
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

	return textResult(content), nil, nil
}

type addressRule struct {
	entityType string
	inContext  bool
	pattern    string
}

var (
	globalTagAddress = addressRule{
		entityType: model.EntityTypeTag,
		pattern:    `^scio://tags/[a-z0-9][a-z0-9-]*$`,
	}
	contextAddress = addressRule{
		entityType: model.EntityTypeContext,
		pattern:    `^scio://contexts/[a-z0-9][a-z0-9-]*$`,
	}
	domainAddress = addressRule{
		entityType: model.EntityTypeDomain,
		inContext:  true,
		pattern:    `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*$`,
	}
	conceptAddress = addressRule{
		entityType: model.EntityTypeConcept,
		inContext:  true,
		pattern:    `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*/concepts/[a-z0-9][a-z0-9-]*$`,
	}
)

func parseAddress(raw string, rule addressRule) (*uri.URI, error) {
	u, err := uri.Parse(strings.ToLower(raw))
	if err != nil || u.Entity != rule.entityType || (u.Context != nil) != rule.inContext {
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

// taggableTypes is also the order in which a tag file lists its allowed entity types.
var taggableTypes = []string{model.EntityTypeContext, model.EntityTypeDomain, model.EntityTypeConcept}

func allowedEntities(values []string) ([]string, error) {
	if len(values) == 0 {
		return slices.Clone(taggableTypes), nil
	}

	chosen := sets.New[string]()

	for _, value := range values {
		entityType := strings.ToLower(value)

		if !slices.Contains(taggableTypes, entityType) {
			return nil, outputs.ValidationFailed("allowed-entities", value, "each value must be context, domain or concept")
		}

		chosen.Add(entityType)
	}

	return fn.Filter(taggableTypes, chosen.Contains), nil
}

package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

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
	u, err := globalTagURI(in.URI)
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

	if err := h.idx.CreateEntity(ctx, u, "", []byte(content)); err != nil {
		if errors.Is(err, index.ErrAlreadyExists) {
			return nil, nil, outputs.AlreadyExists(model.EntityTypeTag, u.Raw)
		}

		return nil, nil, err
	}

	h.wake()

	return textResult(content), nil, nil
}

const globalTagPattern = `^scio://tags/[a-z0-9][a-z0-9-]*$`

func globalTagURI(raw string) (*uri.URI, error) {
	u, err := uri.Parse(strings.ToLower(raw))
	if err != nil || u.Entity != model.EntityTypeTag || u.Context != nil {
		return nil, outputs.InvalidURIFormat(raw, globalTagPattern)
	}

	return u, nil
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

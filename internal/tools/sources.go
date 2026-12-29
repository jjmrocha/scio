package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jjmrocha/go-algo/sets"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/outputs"
	"github.com/jjmrocha/scio/internal/uri"
)

const (
	sourceTypeFile = "file"
	sourceTypeURL  = "url"
)

const maxHrefChars = 2048

var conceptAddSourceTool = &mcp.Tool{
	Name:  "concept_add_source",
	Title: "Add Source",
	Description: "Adds a source to a concept: a reference to a file or a web page that supports it. " +
		"Without expected_version, the source is added to whatever version is current. " +
		"Returns JSON with the new version of the concept.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false),
		OpenWorldHint:   new(false),
	},
}

type addSourceInput struct {
	URI             string `json:"uri" jsonschema:"the address of the concept"`
	Type            string `json:"type" jsonschema:"file for a file path, url for a web address"`
	Href            string `json:"href" jsonschema:"for file, a path relative to the knowledge store root, such as docs/architecture.md; for url, a full address that starts with http:// or https://"`
	ExpectedVersion *int   `json:"expected_version,omitempty" jsonschema:"the version that you read, to detect changes by others"`
}

func (h *handlers) conceptAddSource(ctx context.Context, _ *mcp.CallToolRequest, in addSourceInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, conceptAddress)
	if err != nil {
		return nil, nil, err
	}

	source, err := parseSource(in.Type, in.Href)
	if err != nil {
		return nil, nil, err
	}

	if err = checkHref(source); err != nil {
		return nil, nil, err
	}

	return h.changeSources(ctx, u, in.ExpectedVersion, "source added", func(current []model.Source) ([]model.Source, error) {
		if slices.Contains(current, source) {
			return nil, outputs.DuplicateSource(u.Raw, source)
		}

		return append(current, source), nil
	})
}

var conceptRemoveSourceTool = &mcp.Tool{
	Name:  "concept_remove_source",
	Title: "Remove Source",
	Description: "Removes a source from a concept. The type and href must match the stored source exactly. " +
		"expected_version must be the current version, otherwise nothing changes. " +
		"Returns JSON with the new version of the concept.",
	Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true),
		OpenWorldHint:   new(false),
	},
}

type removeSourceInput struct {
	URI             string `json:"uri" jsonschema:"the address of the concept"`
	Type            string `json:"type" jsonschema:"file or url"`
	Href            string `json:"href" jsonschema:"the exact href of the source to remove"`
	ExpectedVersion int    `json:"expected_version" jsonschema:"the version that you read, to detect changes by others"`
}

func (h *handlers) conceptRemoveSource(ctx context.Context, _ *mcp.CallToolRequest, in removeSourceInput) (*mcp.CallToolResult, any, error) {
	u, err := parseAddress(in.URI, conceptAddress)
	if err != nil {
		return nil, nil, err
	}

	source, err := parseSource(in.Type, in.Href)
	if err != nil {
		return nil, nil, err
	}

	return h.changeSources(ctx, u, &in.ExpectedVersion, "source removed", func(current []model.Source) ([]model.Source, error) {
		if !slices.Contains(current, source) {
			return nil, outputs.SourceNotFound(u.Raw, source)
		}

		return slices.DeleteFunc(current, func(s model.Source) bool { return s == source }), nil
	})
}

func (h *handlers) changeSources(
	ctx context.Context,
	u *uri.URI,
	expectedVersion *int,
	action string,
	change func(current []model.Source) ([]model.Source, error),
) (*mcp.CallToolResult, any, error) {
	var version int

	_, err := h.saveChange(ctx, u, func(current string, _ index.LoadFunc) (index.EntityUpdate, error) {
		concept, err := model.ParseConcept(current)
		if err != nil {
			return index.EntityUpdate{}, err
		}

		if err = checkRevision(u, concept.Schema, concept.Version, expectedVersion); err != nil {
			return index.EntityUpdate{}, err
		}

		concept.Sources, err = change(concept.Sources)
		if err != nil {
			return index.EntityUpdate{}, err
		}

		concept.Version++
		concept.LastUpdate = h.timestamp()
		version = concept.Version

		content, err := model.EncodeConcept(concept)

		return index.EntityUpdate{Name: concept.Name, Tags: concept.Tags, Relations: concept.Relations, Content: []byte(content)}, err
	})
	if err != nil {
		return nil, nil, err
	}

	return actionResult(u, version, action)
}

func actionResult(u *uri.URI, version int, action string) (*mcp.CallToolResult, any, error) {
	data, err := json.Marshal(struct {
		URI     string `json:"uri"`
		Version int    `json:"version"`
		Action  string `json:"action"`
	}{URI: u.Raw, Version: version, Action: action})
	if err != nil {
		return nil, nil, err
	}

	return textResult(string(data)), nil, nil
}

type sourceInput struct {
	Type string `json:"type" jsonschema:"file for a file path, url for a web address"`
	Href string `json:"href" jsonschema:"for file, a path relative to the knowledge store root, such as docs/architecture.md; for url, a full address that starts with http:// or https://"`
}

// parseSources returns the valid sources in order, and one failed item for each other one.
func parseSources(inputs []sourceInput) ([]model.Source, []outputs.FailedItem) {
	var sources []model.Source
	var failed []outputs.FailedItem

	seen := sets.New[model.Source]()

	for _, in := range inputs {
		source, err := parseSource(in.Type, in.Href)
		if err == nil {
			err = checkHref(source)
		}

		if err == nil && seen.Contains(source) {
			err = errRepeatedSource
		}

		if err != nil {
			failed = append(failed, outputs.FailedItem{Type: "source", URI: shortHref(in.Href), Reason: failureReason(err)})
			continue
		}

		seen.Add(source)
		sources = append(sources, source)
	}

	return sources, failed
}

var errRepeatedSource = errors.New("the list has this source more than once")

const shortHrefChars = 100

// shortHref keeps an href that is too long from filling the error result.
func shortHref(href string) string {
	if utf8.RuneCountInString(href) <= maxHrefChars {
		return href
	}

	return string([]rune(href)[:shortHrefChars]) + "..."
}

func failureReason(err error) string {
	if appErr, ok := errors.AsType[*outputs.AppError](err); ok {
		return appErr.Message
	}

	return err.Error()
}

func parseSource(sourceType, href string) (model.Source, error) {
	source := model.Source{Type: strings.ToLower(sourceType), Href: href}

	if source.Type != sourceTypeFile && source.Type != sourceTypeURL {
		return model.Source{}, outputs.ValidationFailed("type", sourceType, "must be file or url")
	}

	return source, nil
}

func checkHref(source model.Source) error {
	if strings.TrimSpace(source.Href) == "" {
		return outputs.ValidationFailed("href", source.Href, "must not be blank")
	}

	if strings.ContainsAny(source.Href, "\r\n") {
		return outputs.ValidationFailed("href", source.Href, "must be a single line")
	}

	if count := utf8.RuneCountInString(source.Href); count > maxHrefChars {
		return outputs.ValidationFailed("href", count, fmt.Sprintf("must be at most %d characters", maxHrefChars))
	}

	if source.Type == sourceTypeURL && !isWebAddress(source.Href) {
		return outputs.InvalidSourceFormat(source, "a full address that starts with http:// or https://")
	}

	if source.Type == sourceTypeFile && !isRelativePath(source.Href) {
		return outputs.InvalidSourceFormat(source, "a relative path, such as docs/architecture.md")
	}

	return nil
}

func isWebAddress(href string) bool {
	if !strings.HasPrefix(href, "http://") && !strings.HasPrefix(href, "https://") {
		return false
	}

	address, err := url.Parse(href)

	return err == nil && address.Hostname() != ""
}

func isRelativePath(href string) bool {
	return !strings.HasPrefix(href, "/") && !strings.HasPrefix(href, `\`) && !strings.Contains(href, "://")
}

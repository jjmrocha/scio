package outputs

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/uri"
)

const (
	detailURI        = "uri"
	detailEntityType = "entity_type"
	detailEntityURI  = "entity_uri"
	detailSourceType = "source_type"
	detailHref       = "href"
	detailTagURI     = "tag_uri"
)

type AppError struct {
	Message         string         `json:"error"`
	ErrorCode       string         `json:"error_code"`
	Details         map[string]any `json:"details"`
	SuggestedAction string         `json:"suggested_action"`
	Recoverable     bool           `json:"recoverable"`
}

func (e *AppError) Error() string {
	data, err := json.Marshal(e)
	if err != nil {
		return e.ErrorCode
	}

	return string(data)
}

func InvalidURIFormat(value, expectedPattern string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%q is not a valid address", value),
		ErrorCode: ErrInvalidURIFormat,
		Details: map[string]any{
			detailURI:          value,
			"expected_pattern": expectedPattern,
		},
		SuggestedAction: "Use an address that matches " + expectedPattern,
	}
}

func ValidationFailed(field string, value any, constraint string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("invalid %s: %s", field, constraint),
		ErrorCode: ErrValidationFailed,
		Details: map[string]any{
			"field":      field,
			"value":      value,
			"constraint": constraint,
		},
		SuggestedAction: fmt.Sprintf("Change %s so that it meets the constraint, then retry", field),
	}
}

func AlreadyExists(entityType, uri string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the %s %s already exists", entityType, uri),
		ErrorCode: ErrAlreadyExists,
		Details: map[string]any{
			detailEntityType: entityType,
			detailURI:        uri,
		},
		SuggestedAction: fmt.Sprintf("Read %s to use the existing %s, or choose another address", uri, entityType),
	}
}

func NotFound(entityType, uri string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the %s %s does not exist", entityType, uri),
		ErrorCode: ErrNotFound,
		Details: map[string]any{
			detailEntityType: entityType,
			detailURI:        uri,
		},
		SuggestedAction: fmt.Sprintf("Check the address, or create the %s first", entityType),
	}
}

func VersionConflict(uri string, expected, current int) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s has version %d, not the expected version %d", uri, current, expected),
		ErrorCode: ErrVersionConflict,
		Details: map[string]any{
			"expected_version": expected,
			"current_version":  current,
			detailEntityURI:    uri,
		},
		SuggestedAction: fmt.Sprintf("Read %s again, merge your changes, then retry with its current version", uri),
		Recoverable:     true,
	}
}

func SchemaUnsupported(schema, supported int) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the file has schema %d, but the server supports only schema %d", schema, supported),
		ErrorCode: ErrSchemaUnsupported,
		Details: map[string]any{
			"schema":             schema,
			"supported_versions": []int{supported},
		},
		SuggestedAction: fmt.Sprintf("Ask the user to convert the file to schema %d", supported),
	}
}

func InvalidSourceFormat(source model.Source, expectedFormat string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%q is not a valid %s source", source.Href, source.Type),
		ErrorCode: ErrInvalidSourceFormat,
		Details: map[string]any{
			detailSourceType:  source.Type,
			detailHref:        source.Href,
			"expected_format": expectedFormat,
		},
		SuggestedAction: "Use " + expectedFormat,
	}
}

func DuplicateSource(conceptURI string, source model.Source) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s already has the %s source %q", conceptURI, source.Type, source.Href),
		ErrorCode: ErrDuplicateSource,
		Details: map[string]any{
			detailSourceType: source.Type,
			detailHref:       source.Href,
			detailEntityURI:  conceptURI,
		},
		SuggestedAction: "Nothing to do: the source is already on the concept",
	}
}

func SourceNotFound(conceptURI string, source model.Source) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s does not have the %s source %q", conceptURI, source.Type, source.Href),
		ErrorCode: ErrNotFound,
		Details: map[string]any{
			detailEntityType: "source",
			detailSourceType: source.Type,
			detailHref:       source.Href,
			detailEntityURI:  conceptURI,
		},
		SuggestedAction: fmt.Sprintf("Read %s and use the exact type and href of one of its sources", conceptURI),
	}
}

func TagNotFound(entity *uri.URI, tag string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the tag %s does not exist", tag),
		ErrorCode: ErrTagNotFound,
		Details: map[string]any{
			detailTagURI:    tag,
			detailEntityURI: entity.Raw,
		},
		SuggestedAction: "Create the tag first with tag_create, or use an existing tag",
		Recoverable:     true,
	}
}

func TagTypeMismatch(entity *uri.URI, tag string, allowed []string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("the tag %s cannot be used on a %s", tag, entity.Entity),
		ErrorCode: ErrTypeMismatch,
		Details: map[string]any{
			detailTagURI:     tag,
			"expected_types": allowed,
			"actual_type":    entity.Entity,
			detailEntityURI:  entity.Raw,
		},
		SuggestedAction: fmt.Sprintf("Use another tag. This one allows only: %s", strings.Join(allowed, ", ")),
	}
}

func ScopeViolation(entity *uri.URI, tag string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s belongs to another context than %s", tag, entity.Raw),
		ErrorCode: ErrScopeViolation,
		Details: map[string]any{
			"tag_or_relation_uri": tag,
			detailEntityURI:       entity.Raw,
		},
		SuggestedAction: "Use a global one, or one from the same context",
	}
}

func DuplicateTag(entity *uri.URI, tag string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s already has the tag %s", entity.Raw, tag),
		ErrorCode: ErrDuplicateTag,
		Details: map[string]any{
			detailTagURI:    tag,
			detailEntityURI: entity.Raw,
		},
		SuggestedAction: "Nothing to do: the entity already has the tag",
	}
}

func TagNotOnEntity(entity *uri.URI, tag string) *AppError {
	return &AppError{
		Message:   fmt.Sprintf("%s does not have the tag %q", entity.Raw, tag),
		ErrorCode: ErrNotFound,
		Details: map[string]any{
			detailEntityType: "tag",
			detailURI:        tag,
			detailEntityURI:  entity.Raw,
		},
		SuggestedAction: fmt.Sprintf("Read %s and use one of its tags", entity.Raw),
	}
}

func ParentNotFound(child *uri.URI) *AppError {
	parentURI, _ := child.ParentURI()

	parentType := ""
	if parent, err := uri.Parse(parentURI); err == nil {
		parentType = parent.Entity
	}

	return &AppError{
		Message:   fmt.Sprintf("the %s %s does not exist, so %s cannot be created", parentType, parentURI, child.Raw),
		ErrorCode: ErrParentNotFound,
		Details: map[string]any{
			"parent_type": parentType,
			"parent_uri":  parentURI,
			"child_uri":   child.Raw,
		},
		SuggestedAction: fmt.Sprintf("Create the %s %s first, then retry", parentType, parentURI),
		Recoverable:     true,
	}
}

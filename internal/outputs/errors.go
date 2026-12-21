package outputs

import (
	"encoding/json"
	"fmt"

	"github.com/jjmrocha/scio/internal/uri"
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
			"uri":              value,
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
			"entity_type": entityType,
			"uri":         uri,
		},
		SuggestedAction: fmt.Sprintf("Read %s to use the existing %s, or choose another address", uri, entityType),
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

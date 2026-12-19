package outputs

import (
	"encoding/json"
	"fmt"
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

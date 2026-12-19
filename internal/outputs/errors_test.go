package outputs_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jjmrocha/scio/internal/outputs"
)

func TestAppErrorError(t *testing.T) {
	// given
	appErr := &outputs.AppError{
		Message:         "the tag scio://tags/critical already exists",
		ErrorCode:       outputs.ErrAlreadyExists,
		Details:         map[string]any{"uri": "scio://tags/critical"},
		SuggestedAction: "Choose another address",
		Recoverable:     true,
	}
	// when
	result := appErr.Error()
	// then
	expected := `{
		"error": "the tag scio://tags/critical already exists",
		"error_code": "ALREADY_EXISTS",
		"details": {"uri": "scio://tags/critical"},
		"suggested_action": "Choose another address",
		"recoverable": true
	}`
	assert.JSONEq(t, expected, result)
}

func TestConstructors(t *testing.T) {
	tests := []struct {
		name            string
		build           func() *outputs.AppError
		expectedCode    string
		expectedDetails map[string]any
	}{
		{
			name: "invalid address format",
			build: func() *outputs.AppError {
				return outputs.InvalidURIFormat("scio://tags/Bad_Tag", `^scio://tags/[a-z0-9][a-z0-9-]*$`)
			},
			expectedCode: outputs.ErrInvalidURIFormat,
			expectedDetails: map[string]any{
				"uri":              "scio://tags/Bad_Tag",
				"expected_pattern": `^scio://tags/[a-z0-9][a-z0-9-]*$`,
			},
		},
		{
			name: "failed validation",
			build: func() *outputs.AppError {
				return outputs.ValidationFailed("allowed-entities", "policy", "each value must be context, domain or concept")
			},
			expectedCode: outputs.ErrValidationFailed,
			expectedDetails: map[string]any{
				"field":      "allowed-entities",
				"value":      "policy",
				"constraint": "each value must be context, domain or concept",
			},
		},
		{
			name:         "address already taken",
			build:        func() *outputs.AppError { return outputs.AlreadyExists("tag", "scio://tags/critical") },
			expectedCode: outputs.ErrAlreadyExists,
			expectedDetails: map[string]any{
				"entity_type": "tag",
				"uri":         "scio://tags/critical",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// when
			result := tc.build()
			// then
			assert.Equal(t, tc.expectedCode, result.ErrorCode)
			assert.Equal(t, tc.expectedDetails, result.Details)
			assert.NotEmpty(t, result.Message)
			assert.NotEmpty(t, result.SuggestedAction)
			assert.False(t, result.Recoverable)
		})
	}
}

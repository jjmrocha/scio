package outputs_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jjmrocha/scio/internal/outputs"
	"github.com/jjmrocha/scio/internal/uri"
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
		name                string
		build               func(t testing.TB) *outputs.AppError
		expectedCode        string
		expectedDetails     map[string]any
		expectedRecoverable bool
	}{
		{
			name: "invalid address format",
			build: func(testing.TB) *outputs.AppError {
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
			build: func(testing.TB) *outputs.AppError {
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
			build:        func(testing.TB) *outputs.AppError { return outputs.AlreadyExists("tag", "scio://tags/critical") },
			expectedCode: outputs.ErrAlreadyExists,
			expectedDetails: map[string]any{
				"entity_type": "tag",
				"uri":         "scio://tags/critical",
			},
		},
		{
			name:         "unknown entity",
			build:        func(testing.TB) *outputs.AppError { return outputs.NotFound("tag", "scio://tags/critical") },
			expectedCode: outputs.ErrNotFound,
			expectedDetails: map[string]any{
				"entity_type": "tag",
				"uri":         "scio://tags/critical",
			},
		},
		{
			name:         "outdated version",
			build:        func(testing.TB) *outputs.AppError { return outputs.VersionConflict("scio://tags/critical", 5, 7) },
			expectedCode: outputs.ErrVersionConflict,
			expectedDetails: map[string]any{
				"expected_version": 5,
				"current_version":  7,
				"entity_uri":       "scio://tags/critical",
			},
			expectedRecoverable: true,
		},
		{
			name:         "unknown file schema",
			build:        func(testing.TB) *outputs.AppError { return outputs.SchemaUnsupported(2, 1) },
			expectedCode: outputs.ErrSchemaUnsupported,
			expectedDetails: map[string]any{
				"schema":             2,
				"supported_versions": []int{1},
			},
		},
		{
			name: "missing context of a domain",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.ParentNotFound(mustParseURI(t, "scio://contexts/shop/domains/pricing"))
			},
			expectedCode: outputs.ErrParentNotFound,
			expectedDetails: map[string]any{
				"parent_type": "context",
				"parent_uri":  "scio://contexts/shop",
				"child_uri":   "scio://contexts/shop/domains/pricing",
			},
			expectedRecoverable: true,
		},
		{
			name: "missing domain of a concept",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.ParentNotFound(mustParseURI(t, "scio://contexts/shop/domains/pricing/concepts/discount"))
			},
			expectedCode: outputs.ErrParentNotFound,
			expectedDetails: map[string]any{
				"parent_type": "domain",
				"parent_uri":  "scio://contexts/shop/domains/pricing",
				"child_uri":   "scio://contexts/shop/domains/pricing/concepts/discount",
			},
			expectedRecoverable: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// when
			result := tc.build(t)
			// then
			assert.Equal(t, tc.expectedCode, result.ErrorCode)
			assert.Equal(t, tc.expectedDetails, result.Details)
			assert.NotEmpty(t, result.Message)
			assert.NotEmpty(t, result.SuggestedAction)
			assert.Equal(t, tc.expectedRecoverable, result.Recoverable)
		})
	}
}

func mustParseURI(t testing.TB, raw string) *uri.URI {
	t.Helper()
	u, err := uri.Parse(raw)
	if err != nil {
		t.Fatalf("uri.Parse(%q): unexpected error: %v", raw, err)
	}
	return u
}

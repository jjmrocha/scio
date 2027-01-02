package outputs_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jjmrocha/scio/internal/model"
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
			name: "delete that needs a confirmation",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.ConfirmationRequired(mustParseURI(t, "scio://contexts/shop/domains/pricing"), []*uri.URI{
					mustParseURI(t, "scio://contexts/shop/domains/pricing/concepts/discount"),
					mustParseURI(t, "scio://contexts/shop/domains/pricing/concepts/margin"),
				})
			},
			expectedCode: outputs.ErrConfirmationRequired,
			expectedDetails: map[string]any{
				"entity_uri":     "scio://contexts/shop/domains/pricing",
				"child_concepts": 2,
			},
			expectedRecoverable: true,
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
			name: "invalid items in a create call",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.BatchValidationFailed(mustParseURI(t, "scio://contexts/shop"), []outputs.FailedItem{{Type: "source", URI: "/etc/hosts", Reason: "not relative"}})
			},
			expectedCode: outputs.ErrBatchValidationFailed,
			expectedDetails: map[string]any{
				"failed_items": []outputs.FailedItem{{Type: "source", URI: "/etc/hosts", Reason: "not relative"}},
				"entity_uri":   "scio://contexts/shop",
			},
			expectedRecoverable: true,
		},
		{
			name: "source with a bad format",
			build: func(testing.TB) *outputs.AppError {
				return outputs.InvalidSourceFormat(model.Source{Type: "url", Href: "example.com"}, "a full address")
			},
			expectedCode:    outputs.ErrInvalidSourceFormat,
			expectedDetails: map[string]any{"source_type": "url", "href": "example.com", "expected_format": "a full address"},
		},
		{
			name: "source already on the concept",
			build: func(testing.TB) *outputs.AppError {
				return outputs.DuplicateSource("scio://contexts/shop/domains/pricing/concepts/discount", model.Source{Type: "file", Href: "docs/a.md"})
			},
			expectedCode: outputs.ErrDuplicateSource,
			expectedDetails: map[string]any{
				"source_type": "file",
				"href":        "docs/a.md",
				"entity_uri":  "scio://contexts/shop/domains/pricing/concepts/discount",
			},
		},
		{
			name: "source not on the concept",
			build: func(testing.TB) *outputs.AppError {
				return outputs.SourceNotFound("scio://contexts/shop/domains/pricing/concepts/discount", model.Source{Type: "file", Href: "docs/a.md"})
			},
			expectedCode: outputs.ErrNotFound,
			expectedDetails: map[string]any{
				"entity_type": "source",
				"source_type": "file",
				"href":        "docs/a.md",
				"entity_uri":  "scio://contexts/shop/domains/pricing/concepts/discount",
			},
		},
		{
			name: "unknown tag",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.TagNotFound(mustParseURI(t, "scio://contexts/shop"), "scio://tags/critical")
			},
			expectedCode:        outputs.ErrTagNotFound,
			expectedDetails:     map[string]any{"tag_uri": "scio://tags/critical", "entity_uri": "scio://contexts/shop"},
			expectedRecoverable: true,
		},
		{
			name: "tag that does not allow the entity type",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.TagTypeMismatch(mustParseURI(t, "scio://contexts/shop"), "scio://tags/critical", []string{"domain", "concept"})
			},
			expectedCode: outputs.ErrTypeMismatch,
			expectedDetails: map[string]any{
				"tag_uri":        "scio://tags/critical",
				"expected_types": []string{"domain", "concept"},
				"actual_type":    "context",
				"entity_uri":     "scio://contexts/shop",
			},
		},
		{
			name: "tag of another context",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.ScopeViolation(mustParseURI(t, "scio://contexts/shop"), "scio://contexts/bank/tags/critical")
			},
			expectedCode: outputs.ErrScopeViolation,
			expectedDetails: map[string]any{
				"tag_or_relation_uri": "scio://contexts/bank/tags/critical",
				"entity_uri":          "scio://contexts/shop",
			},
		},
		{
			name: "tag already on the entity",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.DuplicateTag(mustParseURI(t, "scio://contexts/shop"), "scio://tags/critical")
			},
			expectedCode:    outputs.ErrDuplicateTag,
			expectedDetails: map[string]any{"tag_uri": "scio://tags/critical", "entity_uri": "scio://contexts/shop"},
		},
		{
			name: "tag not on the entity",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.TagNotOnEntity(mustParseURI(t, "scio://contexts/shop"), "scio://tags/critical")
			},
			expectedCode:    outputs.ErrNotFound,
			expectedDetails: map[string]any{"entity_type": "tag", "uri": "scio://tags/critical", "entity_uri": "scio://contexts/shop"},
		},
		{
			name: "unknown relation type",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.RelationTypeNotFound(mustParseURI(t, "scio://contexts/shop"), "scio://relations/implements")
			},
			expectedCode:        outputs.ErrRelationTypeNotFound,
			expectedDetails:     map[string]any{"relation_uri": "scio://relations/implements", "entity_uri": "scio://contexts/shop"},
			expectedRecoverable: true,
		},
		{
			name: "unknown target",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.TargetNotFound(mustParseURI(t, "scio://contexts/shop"), model.RelationRef{Type: "scio://relations/implements", Target: "scio://contexts/bank"})
			},
			expectedCode:        outputs.ErrTargetNotFound,
			expectedDetails:     map[string]any{"relation_uri": "scio://relations/implements", "target_uri": "scio://contexts/bank", "source_uri": "scio://contexts/shop"},
			expectedRecoverable: true,
		},
		{
			name: "relation type that cannot start from the entity",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.RelationSourceMismatch(mustParseURI(t, "scio://contexts/shop"), "scio://relations/implements", []string{"concept"})
			},
			expectedCode:    outputs.ErrTypeMismatch,
			expectedDetails: map[string]any{"relation_uri": "scio://relations/implements", "constraint_type": "allowed-source-entities", "expected_types": []string{"concept"}, "actual_type": "context", "entity_uri": "scio://contexts/shop"},
		},
		{
			name: "relation type that cannot point to the target",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.RelationTargetMismatch(mustParseURI(t, "scio://contexts/shop"), model.RelationRef{Type: "scio://relations/implements", Target: "scio://contexts/bank"}, "context", []string{"concept"})
			},
			expectedCode:    outputs.ErrTypeMismatch,
			expectedDetails: map[string]any{"relation_uri": "scio://relations/implements", "constraint_type": "allowed-target-entities", "expected_types": []string{"concept"}, "actual_type": "context", "target_uri": "scio://contexts/bank", "entity_uri": "scio://contexts/shop"},
		},
		{
			name: "relation already on the entity",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.DuplicateRelation(mustParseURI(t, "scio://contexts/shop"), model.RelationRef{Type: "scio://relations/implements", Target: "scio://contexts/bank"})
			},
			expectedCode:    outputs.ErrDuplicateRelation,
			expectedDetails: map[string]any{"relation_uri": "scio://relations/implements", "target_uri": "scio://contexts/bank", "entity_uri": "scio://contexts/shop"},
		},
		{
			name: "relation not on the entity",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.RelationNotOnEntity(mustParseURI(t, "scio://contexts/shop"), model.RelationRef{Type: "scio://relations/implements", Target: "scio://contexts/bank"})
			},
			expectedCode:    outputs.ErrNotFound,
			expectedDetails: map[string]any{"entity_type": "relation", "uri": "scio://relations/implements", "target_uri": "scio://contexts/bank", "entity_uri": "scio://contexts/shop"},
		},
		{
			name: "tag that is still in use",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.TagInUse(mustParseURI(t, "scio://tags/critical"), 12, []string{"scio://contexts/bank", "scio://contexts/shop"})
			},
			expectedCode: outputs.ErrTagInUse,
			expectedDetails: map[string]any{
				"tag_uri": "scio://tags/critical", "reference_count": 12, "example_references": []string{"scio://contexts/bank", "scio://contexts/shop"},
			},
		},
		{
			name: "relation type that is still in use",
			build: func(t testing.TB) *outputs.AppError {
				return outputs.RelationInUse(mustParseURI(t, "scio://relations/implements"), 1, []string{"scio://contexts/shop"})
			},
			expectedCode: outputs.ErrRelationInUse,
			expectedDetails: map[string]any{
				"relation_uri": "scio://relations/implements", "reference_count": 1, "example_references": []string{"scio://contexts/shop"},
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

func TestScopeViolation(t *testing.T) {
	tests := []struct {
		name     string
		entity   string
		expected string
	}{
		{name: "context", entity: "scio://contexts/shop", expected: "scio://contexts/bank/tags/critical belongs to another context than scio://contexts/shop"},
		{name: "tag of a context", entity: "scio://contexts/shop/tags/local", expected: "scio://contexts/bank/tags/critical belongs to another context than scio://contexts/shop/tags/local"},
		{name: "global tag", entity: "scio://tags/rule", expected: "scio://contexts/bank/tags/critical belongs to a context, but scio://tags/rule is global"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// given
			entity := mustParseURI(t, tc.entity)
			// when
			result := outputs.ScopeViolation(entity, "scio://contexts/bank/tags/critical")
			// then
			assert.Equal(t, tc.expected, result.Message)
		})
	}
}

func TestConfirmationRequired(t *testing.T) {
	// given
	shop := mustParseURI(t, "scio://contexts/shop")
	inside := []*uri.URI{
		mustParseURI(t, "scio://contexts/shop/domains/pricing"),
		mustParseURI(t, "scio://contexts/shop/domains/pricing/concepts/discount"),
		mustParseURI(t, "scio://contexts/shop/domains/pricing/concepts/margin"),
		mustParseURI(t, "scio://contexts/shop/tags/local"),
	}
	// when
	result := outputs.ConfirmationRequired(shop, inside)
	// then
	assert.Equal(t, "the context scio://contexts/shop was not deleted, because it is not empty (domains: 1, concepts: 2, tags: 1, relation types: 0)", result.Message)
	assert.Equal(t, map[string]any{
		"entity_uri": "scio://contexts/shop", "child_domains": 1, "child_concepts": 2, "child_tags": 1, "child_relations": 0,
	}, result.Details)
}

func TestBatchValidationFailed(t *testing.T) {
	item := outputs.FailedItem{Type: "source", URI: "/etc/hosts", Reason: "not relative"}

	tests := []struct {
		name     string
		items    []outputs.FailedItem
		expected string
	}{
		{name: "one item", items: []outputs.FailedItem{item}, expected: "scio://contexts/shop was not created, because 1 item is not valid"},
		{name: "two items", items: []outputs.FailedItem{item, item}, expected: "scio://contexts/shop was not created, because 2 items are not valid"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// given
			entity := mustParseURI(t, "scio://contexts/shop")
			// when
			result := outputs.BatchValidationFailed(entity, tc.items)
			// then
			assert.Equal(t, tc.expected, result.Message)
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

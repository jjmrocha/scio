package uri_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/uri"
)

func TestParse(t *testing.T) {
	t.Run("valid uris", func(t *testing.T) {
		tests := []struct {
			name           string
			input          string
			expectedEntity string
			expectedCtx    *string
			expectedDomain *string
			expectedSlug   string
		}{
			{
				name:           "global tag",
				input:          "scio://tags/business-rule",
				expectedEntity: model.EntityTypeTag,
				expectedSlug:   "business-rule",
			},
			{
				name:           "context-scoped tag",
				input:          "scio://contexts/ecommerce/tags/local-tag",
				expectedEntity: model.EntityTypeTag,
				expectedCtx:    new("ecommerce"),
				expectedSlug:   "local-tag",
			},
			{
				name:           "global relation",
				input:          "scio://relations/implements",
				expectedEntity: model.EntityTypeRelation,
				expectedSlug:   "implements",
			},
			{
				name:           "context-scoped relation",
				input:          "scio://contexts/ecommerce/relations/owns",
				expectedEntity: model.EntityTypeRelation,
				expectedCtx:    new("ecommerce"),
				expectedSlug:   "owns",
			},
			{
				name:           "context",
				input:          "scio://contexts/ecommerce",
				expectedEntity: model.EntityTypeContext,
				expectedSlug:   "ecommerce",
			},
			{
				name:           "domain",
				input:          "scio://contexts/ecommerce/domains/business-rules",
				expectedEntity: model.EntityTypeDomain,
				expectedCtx:    new("ecommerce"),
				expectedSlug:   "business-rules",
			},
			{
				name:           "concept",
				input:          "scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation",
				expectedEntity: model.EntityTypeConcept,
				expectedCtx:    new("ecommerce"),
				expectedDomain: new("business-rules"),
				expectedSlug:   "discount-calculation",
			},
			{
				name:           "single-char slug",
				input:          "scio://tags/a",
				expectedEntity: model.EntityTypeTag,
				expectedSlug:   "a",
			},
			{
				name:           "slug with digits",
				input:          "scio://tags/rule-v2",
				expectedEntity: model.EntityTypeTag,
				expectedSlug:   "rule-v2",
			},
			{
				name:           "slug starting with a digit",
				input:          "scio://tags/2fa",
				expectedEntity: model.EntityTypeTag,
				expectedSlug:   "2fa",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				input := tc.input
				// when
				result, err := uri.Parse(input)
				// then
				require.NoError(t, err)
				assert.Equal(t, input, result.Raw)
				assert.Equal(t, tc.expectedEntity, result.Entity)
				assert.Equal(t, tc.expectedCtx, result.Context)
				assert.Equal(t, tc.expectedDomain, result.Domain)
				assert.Equal(t, tc.expectedSlug, result.Slug)
			})
		}
	})

	t.Run("invalid uris", func(t *testing.T) {
		tests := []string{
			"",
			"scio://",
			"scio://tags/",
			"scio://tags/UPPERCASE",
			"scio://tags/has space",
			"scio://tags/has_underscore",
			"scio://tags/-starts-with-hyphen",
			"http://tags/wrong-scheme",
			"scio://contexts/",
			"scio://contexts/ecommerce/",
			"scio://contexts/ecommerce/unknown/section",
			"scio://contexts/ecommerce/domains/",
			"scio://contexts/ecommerce/domains/rules/concepts/",
			"scio://contexts/ecommerce/domains/rules/concepts/x/extra",
			"tags/no-scheme",
		}

		for _, tc := range tests {
			t.Run(tc, func(t *testing.T) {
				// given
				input := tc
				// when
				result, err := uri.Parse(input)
				// then
				assert.Error(t, err)
				assert.Nil(t, result)
			})
		}
	})
}

func TestParentURI(t *testing.T) {
	t.Run("entities with a parent", func(t *testing.T) {
		tests := []struct {
			name     string
			input    string
			expected string
		}{
			{
				name:     "context-scoped tag parent is context",
				input:    "scio://contexts/ecommerce/tags/local-tag",
				expected: "scio://contexts/ecommerce",
			},
			{
				name:     "context-scoped relation parent is context",
				input:    "scio://contexts/ecommerce/relations/owns",
				expected: "scio://contexts/ecommerce",
			},
			{
				name:     "domain parent is context",
				input:    "scio://contexts/ecommerce/domains/business-rules",
				expected: "scio://contexts/ecommerce",
			},
			{
				name:     "concept parent is domain",
				input:    "scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation",
				expected: "scio://contexts/ecommerce/domains/business-rules",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				u := mustParse(t, tc.input)
				// when
				result, err := u.ParentURI()
				// then
				assert.NoError(t, err)
				assert.Equal(t, tc.expected, result)
			})
		}
	})

	t.Run("entities without a parent", func(t *testing.T) {
		tests := []struct {
			name  string
			input string
		}{
			{name: "global tag", input: "scio://tags/rule"},
			{name: "global relation", input: "scio://relations/implements"},
			{name: "context", input: "scio://contexts/ecommerce"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				u := mustParse(t, tc.input)
				// when
				result, err := u.ParentURI()
				// then
				assert.Error(t, err)
				assert.Empty(t, result)
			})
		}
	})
}

func TestContains(t *testing.T) {
	const pricing = "scio://contexts/shop/domains/pricing"

	tests := []struct {
		name     string
		address  string
		expected bool
	}{
		{name: "the entity itself", address: pricing, expected: true},
		{name: "concept inside", address: pricing + "/concepts/discount", expected: true},
		{name: "uppercase letters", address: "scio://contexts/shop/domains/Pricing/concepts/DISCOUNT", expected: true},
		{name: "neighbour whose name starts the same", address: pricing + "-rules/concepts/discount"},
		{name: "parent", address: "scio://contexts/shop"},
		{name: "empty text", address: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// given
			u := mustParse(t, pricing)
			// when
			result := u.Contains(tc.address)
			// then
			assert.Equal(t, tc.expected, result)
		})
	}
}

func TestString(t *testing.T) {
	// given
	raw := "scio://tags/critical"
	u := mustParse(t, raw)
	// when
	result := u.String()
	// then
	assert.Equal(t, raw, result)
}

func mustParse(t testing.TB, raw string) *uri.URI {
	t.Helper()
	u, err := uri.Parse(raw)
	if err != nil {
		t.Fatalf("uri.Parse(%q): unexpected error: %v", raw, err)
	}
	return u
}

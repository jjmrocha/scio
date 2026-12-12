package uri_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/uri"
)

func TestParseCollection(t *testing.T) {
	t.Run("valid collections", func(t *testing.T) {
		tests := []struct {
			name           string
			input          string
			expectedEntity string
			expectedCtx    *string
			expectedDomain *string
		}{
			{name: "global tags", input: "scio://tags", expectedEntity: model.EntityTypeTag},
			{name: "global relation types", input: "scio://relations", expectedEntity: model.EntityTypeRelation},
			{name: "contexts", input: "scio://contexts", expectedEntity: model.EntityTypeContext},
			{name: "context tags", input: "scio://contexts/shop/tags", expectedEntity: model.EntityTypeTag, expectedCtx: new("shop")},
			{name: "context relation types", input: "scio://contexts/shop/relations", expectedEntity: model.EntityTypeRelation, expectedCtx: new("shop")},
			{name: "domains", input: "scio://contexts/shop/domains", expectedEntity: model.EntityTypeDomain, expectedCtx: new("shop")},
			{
				name:           "concepts",
				input:          "scio://contexts/shop/domains/rules/concepts",
				expectedEntity: model.EntityTypeConcept,
				expectedCtx:    new("shop"),
				expectedDomain: new("rules"),
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				input := tc.input
				// when
				result, err := uri.ParseCollection(input)
				// then
				require.NoError(t, err)
				assert.Equal(t, input, result.Raw)
				assert.Equal(t, tc.expectedEntity, result.Entity)
				assert.Equal(t, tc.expectedCtx, result.Context)
				assert.Equal(t, tc.expectedDomain, result.Domain)
			})
		}
	})

	t.Run("invalid collections", func(t *testing.T) {
		tests := []string{
			"scio://tags/",
			"scio://contexts/shop",
			"scio://contexts/Shop/domains",
			"scio://contexts/shop/concepts",
			"scio://contexts/shop/domains/rules/concepts/x",
		}

		for _, tc := range tests {
			t.Run(tc, func(t *testing.T) {
				// given
				input := tc
				// when
				result, err := uri.ParseCollection(input)
				// then
				assert.Error(t, err)
				assert.Nil(t, result)
			})
		}
	})
}

func TestCollectionParent(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected *uri.URI
	}{
		{name: "global tags", input: "scio://tags"},
		{name: "global relation types", input: "scio://relations"},
		{name: "contexts", input: "scio://contexts"},
		{name: "context tags", input: "scio://contexts/shop/tags", expected: mustParse(t, "scio://contexts/shop")},
		{name: "context relation types", input: "scio://contexts/shop/relations", expected: mustParse(t, "scio://contexts/shop")},
		{name: "domains", input: "scio://contexts/shop/domains", expected: mustParse(t, "scio://contexts/shop")},
		{name: "concepts", input: "scio://contexts/shop/domains/rules/concepts", expected: mustParse(t, "scio://contexts/shop/domains/rules")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// given
			c := mustParseCollection(t, tc.input)
			// when
			result := c.Parent()
			// then
			assert.Equal(t, tc.expected, result)
		})
	}
}

func TestMemberPrefix(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "global tags", input: "scio://tags", expected: "scio://tags/"},
		{name: "global relation types", input: "scio://relations", expected: "scio://relations/"},
		{name: "contexts", input: "scio://contexts", expected: "scio://contexts/"},
		{name: "context tags", input: "scio://contexts/shop/tags", expected: "scio://contexts/shop/tags/"},
		{name: "context relation types", input: "scio://contexts/shop/relations", expected: "scio://contexts/shop/relations/"},
		{name: "domains", input: "scio://contexts/shop/domains", expected: "scio://contexts/shop/domains/"},
		{name: "concepts", input: "scio://contexts/shop/domains/rules/concepts", expected: "scio://contexts/shop/domains/rules/concepts/"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// given
			c := mustParseCollection(t, tc.input)
			// when
			result := c.MemberPrefix()
			// then
			assert.Equal(t, tc.expected, result)
		})
	}
}

func mustParseCollection(t testing.TB, raw string) *uri.Collection {
	t.Helper()
	c, err := uri.ParseCollection(raw)
	if err != nil {
		t.Fatalf("uri.ParseCollection(%q): unexpected error: %v", raw, err)
	}
	return c
}

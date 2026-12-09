package model_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseConcept(t *testing.T) {
	t.Run("valid concept", func(t *testing.T) {
		// given
		meta := `entity: concept
schema: 1
uri: scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation
name: Discount Calculation
version: 3
created: 2026-02-15T10:00:00Z
last-update: 2026-02-19T14:30:00Z
tags:
    - scio://tags/business-rule
    - scio://tags/pricing
relations:
    - type: scio://relations/implements
      target: scio://contexts/ecommerce/domains/policies/concepts/pricing-policy
sources:
    - type: file
      href: src/pricing/discount.go`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseConcept(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, "concept", result.Entity)
		assert.Equal(t, 1, result.Schema)
		assert.Equal(t, "scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation", result.URI)
		assert.Equal(t, "Discount Calculation", result.Name)
		assert.Equal(t, 3, result.Version)
		assert.True(t, result.Created.Equal(time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC)))
		assert.True(t, result.LastUpdate.Equal(time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC)))
		assert.Equal(t, []string{"scio://tags/business-rule", "scio://tags/pricing"}, result.Tags)
		expectedRelations := []model.RelationRef{
			{Type: "scio://relations/implements", Target: "scio://contexts/ecommerce/domains/policies/concepts/pricing-policy"},
		}
		assert.Equal(t, expectedRelations, result.Relations)
		expectedSources := []model.Source{
			{Type: "file", Href: "src/pricing/discount.go"},
		}
		assert.Equal(t, expectedSources, result.Sources)
	})

	t.Run("body is extracted", func(t *testing.T) {
		// given
		meta := `entity: concept
schema: 1
uri: scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation
name: Discount Calculation
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
tags: []
relations: []
sources: []`
		body := "Business logic for calculating tiered discounts based on order total.\n"
		content := entityContent(meta, body)
		// when
		result, err := model.ParseConcept(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, body, result.Body)
	})

	t.Run("empty tags, relations and sources", func(t *testing.T) {
		// given
		meta := `entity: concept
schema: 1
uri: scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation
name: Discount Calculation
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
tags: []
relations: []
sources: []`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseConcept(content)
		// then
		require.NoError(t, err)
		assert.Empty(t, result.Tags)
		assert.Empty(t, result.Relations)
		assert.Empty(t, result.Sources)
	})

	t.Run("multiple sources", func(t *testing.T) {
		// given
		meta := `entity: concept
schema: 1
uri: scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation
name: Discount Calculation
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
tags: []
relations: []
sources:
    - type: file
      href: src/pricing/discount.go
    - type: url
      href: https://wiki.internal/discount`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseConcept(content)
		// then
		require.NoError(t, err)
		expected := []model.Source{
			{Type: "file", Href: "src/pricing/discount.go"},
			{Type: "url", Href: "https://wiki.internal/discount"},
		}
		assert.Equal(t, expected, result.Sources)
	})

	t.Run("missing frontmatter", func(t *testing.T) {
		tests := []struct {
			name  string
			input string
		}{
			{name: "empty string", input: ""},
			{name: "no delimiters", input: "entity: concept\nschema: 1"},
			{name: "only opening delimiter", input: "---\nentity: concept\n"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				input := tc.input
				// when
				result, err := model.ParseConcept(input)
				// then
				assert.ErrorContains(t, err, "failed to parse concept file")
				assert.Nil(t, result)
			})
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		// given
		content := entityContent("entity: [\nbad yaml", "")
		// when
		result, err := model.ParseConcept(content)
		// then
		assert.ErrorContains(t, err, "failed to unmarshal concept metadata")
		assert.Nil(t, result)
	})

	t.Run("wrong entity type", func(t *testing.T) {
		tests := []struct {
			name       string
			entityType string
		}{
			{name: "tag entity", entityType: "tag"},
			{name: "context entity", entityType: "context"},
			{name: "domain entity", entityType: "domain"},
			{name: "relation entity", entityType: "relation"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				meta := "entity: " + tc.entityType + "\nschema: 1\nuri: scio://contexts/x/domains/y/concepts/z\nname: Z\nversion: 1\ncreated: 2026-01-01T00:00:00Z\nlast-update: 2026-01-01T00:00:00Z\ntags: []\nrelations: []\nsources: []"
				content := entityContent(meta, "")
				// when
				result, err := model.ParseConcept(content)
				// then
				assert.ErrorContains(t, err, "invalid entity type")
				assert.ErrorContains(t, err, tc.entityType)
				assert.Nil(t, result)
			})
		}
	})

	t.Run("parses the output of EncodeConcept", func(t *testing.T) {
		// given
		original := &model.Concept{
			Entity:     "concept",
			Schema:     1,
			URI:        "scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation",
			Name:       "Discount Calculation",
			Version:    3,
			Created:    time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC),
			Tags:       []string{"scio://tags/business-rule", "scio://tags/pricing"},
			Relations: []model.RelationRef{
				{Type: "scio://relations/implements", Target: "scio://contexts/ecommerce/domains/policies/concepts/pricing-policy"},
			},
			Sources: []model.Source{
				{Type: "file", Href: "src/pricing/discount.go"},
			},
			Body: "Business logic for calculating tiered discounts based on order total.\n",
		}
		encoded, err := model.EncodeConcept(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseConcept(encoded)
		// then
		require.NoError(t, err)
		assert.Equal(t, original.Entity, result.Entity)
		assert.Equal(t, original.Schema, result.Schema)
		assert.Equal(t, original.URI, result.URI)
		assert.Equal(t, original.Name, result.Name)
		assert.Equal(t, original.Version, result.Version)
		assert.True(t, original.Created.Equal(result.Created))
		assert.True(t, original.LastUpdate.Equal(result.LastUpdate))
		assert.Equal(t, original.Tags, result.Tags)
		assert.Equal(t, original.Relations, result.Relations)
		assert.Equal(t, original.Sources, result.Sources)
		assert.Equal(t, original.Body, result.Body)
	})

	t.Run("parses the defaults EncodeConcept writes for nil lists", func(t *testing.T) {
		// given
		original := &model.Concept{
			Entity:     "concept",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y/concepts/z",
			Name:       "Z",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		encoded, err := model.EncodeConcept(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseConcept(encoded)
		// then
		require.NoError(t, err)
		assert.Empty(t, result.Tags)
		assert.Empty(t, result.Relations)
		assert.Empty(t, result.Sources)
	})
}

func TestEncodeConcept(t *testing.T) {
	t.Run("nil tags defaults to empty list", func(t *testing.T) {
		// given
		concept := &model.Concept{
			Entity:     "concept",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y/concepts/z",
			Name:       "Z",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       nil,
			Relations:  []model.RelationRef{},
			Sources:    []model.Source{},
		}
		// when
		result, err := model.EncodeConcept(concept)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "tags: []")
	})

	t.Run("nil relations defaults to empty list", func(t *testing.T) {
		// given
		concept := &model.Concept{
			Entity:     "concept",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y/concepts/z",
			Name:       "Z",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{},
			Relations:  nil,
			Sources:    []model.Source{},
		}
		// when
		result, err := model.EncodeConcept(concept)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "relations: []")
	})

	t.Run("nil sources defaults to empty list", func(t *testing.T) {
		// given
		concept := &model.Concept{
			Entity:     "concept",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y/concepts/z",
			Name:       "Z",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{},
			Relations:  []model.RelationRef{},
			Sources:    nil,
		}
		// when
		result, err := model.EncodeConcept(concept)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "sources: []")
	})

	t.Run("does not modify the original", func(t *testing.T) {
		// given
		concept := &model.Concept{
			Entity:     "concept",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y/concepts/z",
			Name:       "Z",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		_, err := model.EncodeConcept(concept)
		// then
		assert.NoError(t, err)
		assert.Nil(t, concept.Tags)
		assert.Nil(t, concept.Relations)
		assert.Nil(t, concept.Sources)
	})

	t.Run("explicit lists are kept", func(t *testing.T) {
		// given
		concept := &model.Concept{
			Entity:     "concept",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y/concepts/z",
			Name:       "Z",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{"scio://tags/business-rule"},
			Relations:  []model.RelationRef{{Type: "scio://relations/implements", Target: "scio://contexts/x/domains/y/concepts/policy"}},
			Sources:    []model.Source{{Type: "file", Href: "src/discount.go"}},
		}
		// when
		result, err := model.EncodeConcept(concept)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "scio://tags/business-rule")
		assert.Contains(t, result, "scio://relations/implements")
		assert.Contains(t, result, "src/discount.go")
	})

	t.Run("body is written after the frontmatter", func(t *testing.T) {
		// given
		body := "Business logic for calculating tiered discounts.\n"
		concept := &model.Concept{
			Entity:     "concept",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y/concepts/z",
			Name:       "Z",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{},
			Relations:  []model.RelationRef{},
			Sources:    []model.Source{},
			Body:       body,
		}
		// when
		result, err := model.EncodeConcept(concept)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasSuffix(result, body))
	})

	t.Run("output starts with the frontmatter delimiter", func(t *testing.T) {
		// given
		concept := &model.Concept{
			Entity:     "concept",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y/concepts/z",
			Name:       "Z",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		result, err := model.EncodeConcept(concept)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasPrefix(result, "---\n"))
	})
}

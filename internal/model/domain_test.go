package model_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseDomain(t *testing.T) {
	t.Run("valid domain", func(t *testing.T) {
		// given
		meta := `entity: domain
schema: 1
uri: scio://contexts/ecommerce/domains/business-rules
name: Business Rules
version: 1
created: 2026-02-15T10:00:00Z
last-update: 2026-02-19T14:30:00Z
tags:
    - scio://tags/core
relations: []`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseDomain(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, "domain", result.Entity)
		assert.Equal(t, 1, result.Schema)
		assert.Equal(t, "scio://contexts/ecommerce/domains/business-rules", result.URI)
		assert.Equal(t, "Business Rules", result.Name)
		assert.Equal(t, 1, result.Version)
		assert.True(t, result.Created.Equal(time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC)))
		assert.True(t, result.LastUpdate.Equal(time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC)))
		assert.Equal(t, []string{"scio://tags/core"}, result.Tags)
		assert.Empty(t, result.Relations)
	})

	t.Run("body is extracted", func(t *testing.T) {
		// given
		meta := `entity: domain
schema: 1
uri: scio://contexts/ecommerce/domains/business-rules
name: Business Rules
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
tags: []
relations: []`
		body := "Core business rules governing e-commerce operations.\n"
		content := entityContent(meta, body)
		// when
		result, err := model.ParseDomain(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, body, result.Body)
	})

	t.Run("with relations", func(t *testing.T) {
		// given
		meta := `entity: domain
schema: 1
uri: scio://contexts/ecommerce/domains/business-rules
name: Business Rules
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
tags: []
relations:
    - type: scio://relations/depends-on
      target: scio://contexts/ecommerce/domains/products`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseDomain(content)
		// then
		require.NoError(t, err)
		expected := []model.RelationRef{
			{Type: "scio://relations/depends-on", Target: "scio://contexts/ecommerce/domains/products"},
		}
		assert.Equal(t, expected, result.Relations)
	})

	t.Run("empty tags and relations", func(t *testing.T) {
		// given
		meta := `entity: domain
schema: 1
uri: scio://contexts/ecommerce/domains/business-rules
name: Business Rules
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
tags: []
relations: []`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseDomain(content)
		// then
		require.NoError(t, err)
		assert.Empty(t, result.Tags)
		assert.Empty(t, result.Relations)
	})

	t.Run("missing frontmatter", func(t *testing.T) {
		tests := []struct {
			name  string
			input string
		}{
			{name: "empty string", input: ""},
			{name: "no delimiters", input: "entity: domain\nschema: 1"},
			{name: "only opening delimiter", input: "---\nentity: domain\n"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				input := tc.input
				// when
				result, err := model.ParseDomain(input)
				// then
				assert.ErrorContains(t, err, "failed to parse domain file")
				assert.Nil(t, result)
			})
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		// given
		content := entityContent("entity: [\nbad yaml", "")
		// when
		result, err := model.ParseDomain(content)
		// then
		assert.ErrorContains(t, err, "failed to unmarshal domain metadata")
		assert.Nil(t, result)
	})

	t.Run("wrong entity type", func(t *testing.T) {
		tests := []struct {
			name       string
			entityType string
		}{
			{name: "tag entity", entityType: "tag"},
			{name: "context entity", entityType: "context"},
			{name: "concept entity", entityType: "concept"},
			{name: "relation entity", entityType: "relation"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				meta := "entity: " + tc.entityType + "\nschema: 1\nuri: scio://contexts/x/domains/y\nname: Y\nversion: 1\ncreated: 2026-01-01T00:00:00Z\nlast-update: 2026-01-01T00:00:00Z\ntags: []\nrelations: []"
				content := entityContent(meta, "")
				// when
				result, err := model.ParseDomain(content)
				// then
				assert.ErrorContains(t, err, "invalid entity type")
				assert.ErrorContains(t, err, tc.entityType)
				assert.Nil(t, result)
			})
		}
	})

	t.Run("parses the output of EncodeDomain", func(t *testing.T) {
		// given
		original := &model.Domain{
			Entity:     "domain",
			Schema:     1,
			URI:        "scio://contexts/ecommerce/domains/business-rules",
			Name:       "Business Rules",
			Version:    3,
			Created:    time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC),
			Tags:       []string{"scio://tags/core"},
			Relations: []model.RelationRef{
				{Type: "scio://relations/depends-on", Target: "scio://contexts/ecommerce/domains/products"},
			},
			Body: "Core business rules.\n",
		}
		encoded, err := model.EncodeDomain(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseDomain(encoded)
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
		assert.Equal(t, original.Body, result.Body)
	})

	t.Run("parses the defaults EncodeDomain writes for nil lists", func(t *testing.T) {
		// given
		original := &model.Domain{
			Entity:     "domain",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y",
			Name:       "Y",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		encoded, err := model.EncodeDomain(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseDomain(encoded)
		// then
		require.NoError(t, err)
		assert.Empty(t, result.Tags)
		assert.Empty(t, result.Relations)
	})
}

func TestEncodeDomain(t *testing.T) {
	t.Run("nil tags defaults to empty list", func(t *testing.T) {
		// given
		domain := &model.Domain{
			Entity:     "domain",
			Schema:     1,
			URI:        "scio://contexts/ecommerce/domains/business-rules",
			Name:       "Business Rules",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       nil,
			Relations:  []model.RelationRef{},
		}
		// when
		result, err := model.EncodeDomain(domain)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "tags: []")
	})

	t.Run("nil relations defaults to empty list", func(t *testing.T) {
		// given
		domain := &model.Domain{
			Entity:     "domain",
			Schema:     1,
			URI:        "scio://contexts/ecommerce/domains/business-rules",
			Name:       "Business Rules",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{},
			Relations:  nil,
		}
		// when
		result, err := model.EncodeDomain(domain)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "relations: []")
	})

	t.Run("does not modify the original", func(t *testing.T) {
		// given
		domain := &model.Domain{
			Entity:     "domain",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y",
			Name:       "Y",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		_, err := model.EncodeDomain(domain)
		// then
		assert.NoError(t, err)
		assert.Nil(t, domain.Tags)
		assert.Nil(t, domain.Relations)
	})

	t.Run("explicit lists are kept", func(t *testing.T) {
		// given
		domain := &model.Domain{
			Entity:     "domain",
			Schema:     1,
			URI:        "scio://contexts/ecommerce/domains/business-rules",
			Name:       "Business Rules",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{"scio://tags/core"},
			Relations: []model.RelationRef{
				{Type: "scio://relations/depends-on", Target: "scio://contexts/ecommerce/domains/products"},
			},
		}
		// when
		result, err := model.EncodeDomain(domain)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "scio://tags/core")
		assert.Contains(t, result, "scio://relations/depends-on")
	})

	t.Run("body is written after the frontmatter", func(t *testing.T) {
		// given
		body := "Core business rules governing e-commerce operations.\n"
		domain := &model.Domain{
			Entity:     "domain",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y",
			Name:       "Y",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{},
			Relations:  []model.RelationRef{},
			Body:       body,
		}
		// when
		result, err := model.EncodeDomain(domain)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasSuffix(result, body))
	})

	t.Run("output starts with the frontmatter delimiter", func(t *testing.T) {
		// given
		domain := &model.Domain{
			Entity:     "domain",
			Schema:     1,
			URI:        "scio://contexts/x/domains/y",
			Name:       "Y",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		result, err := model.EncodeDomain(domain)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasPrefix(result, "---\n"))
	})
}

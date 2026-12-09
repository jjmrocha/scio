package model_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseContext(t *testing.T) {
	t.Run("valid context", func(t *testing.T) {
		// given
		meta := `entity: context
schema: 1
uri: scio://contexts/ecommerce
name: E-Commerce Platform
version: 2
created: 2026-02-15T10:00:00Z
last-update: 2026-02-19T14:30:00Z
tags:
    - scio://tags/business-rule
relations: []`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseContext(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, "context", result.Entity)
		assert.Equal(t, 1, result.Schema)
		assert.Equal(t, "scio://contexts/ecommerce", result.URI)
		assert.Equal(t, "E-Commerce Platform", result.Name)
		assert.Equal(t, 2, result.Version)
		assert.True(t, result.Created.Equal(time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC)))
		assert.True(t, result.LastUpdate.Equal(time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC)))
		assert.Equal(t, []string{"scio://tags/business-rule"}, result.Tags)
		assert.Empty(t, result.Relations)
	})

	t.Run("body is extracted", func(t *testing.T) {
		// given
		meta := `entity: context
schema: 1
uri: scio://contexts/ecommerce
name: E-Commerce Platform
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
tags: []
relations: []`
		body := "Top-level knowledge area for e-commerce domain.\n"
		content := entityContent(meta, body)
		// when
		result, err := model.ParseContext(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, body, result.Body)
	})

	t.Run("with relations", func(t *testing.T) {
		// given
		meta := `entity: context
schema: 1
uri: scio://contexts/ecommerce
name: E-Commerce Platform
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
tags: []
relations:
    - type: scio://relations/depends-on
      target: scio://contexts/payment`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseContext(content)
		// then
		require.NoError(t, err)
		expected := []model.RelationRef{
			{Type: "scio://relations/depends-on", Target: "scio://contexts/payment"},
		}
		assert.Equal(t, expected, result.Relations)
	})

	t.Run("empty tags and relations", func(t *testing.T) {
		// given
		meta := `entity: context
schema: 1
uri: scio://contexts/ecommerce
name: E-Commerce
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
tags: []
relations: []`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseContext(content)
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
			{name: "no delimiters", input: "entity: context\nschema: 1"},
			{name: "only opening delimiter", input: "---\nentity: context\n"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				input := tc.input
				// when
				result, err := model.ParseContext(input)
				// then
				assert.ErrorContains(t, err, "failed to parse context file")
				assert.Nil(t, result)
			})
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		// given
		content := entityContent("entity: [\nbad yaml", "")
		// when
		result, err := model.ParseContext(content)
		// then
		assert.ErrorContains(t, err, "failed to unmarshal context metadata")
		assert.Nil(t, result)
	})

	t.Run("wrong entity type", func(t *testing.T) {
		tests := []struct {
			name       string
			entityType string
		}{
			{name: "tag entity", entityType: "tag"},
			{name: "domain entity", entityType: "domain"},
			{name: "concept entity", entityType: "concept"},
			{name: "relation entity", entityType: "relation"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				meta := "entity: " + tc.entityType + "\nschema: 1\nuri: scio://contexts/x\nname: X\nversion: 1\ncreated: 2026-01-01T00:00:00Z\nlast-update: 2026-01-01T00:00:00Z\ntags: []\nrelations: []"
				content := entityContent(meta, "")
				// when
				result, err := model.ParseContext(content)
				// then
				assert.ErrorContains(t, err, "invalid entity type")
				assert.ErrorContains(t, err, tc.entityType)
				assert.Nil(t, result)
			})
		}
	})

	t.Run("parses the output of EncodeContext", func(t *testing.T) {
		// given
		original := &model.Context{
			Entity:     "context",
			Schema:     1,
			URI:        "scio://contexts/ecommerce",
			Name:       "E-Commerce Platform",
			Version:    2,
			Created:    time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC),
			Tags:       []string{"scio://tags/business-rule"},
			Relations: []model.RelationRef{
				{Type: "scio://relations/depends-on", Target: "scio://contexts/payment"},
			},
			Body: "Top-level e-commerce knowledge area.\n",
		}
		encoded, err := model.EncodeContext(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseContext(encoded)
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

	t.Run("parses the defaults EncodeContext writes for nil lists", func(t *testing.T) {
		// given
		original := &model.Context{
			Entity:     "context",
			Schema:     1,
			URI:        "scio://contexts/x",
			Name:       "X",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		encoded, err := model.EncodeContext(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseContext(encoded)
		// then
		require.NoError(t, err)
		assert.Empty(t, result.Tags)
		assert.Empty(t, result.Relations)
	})
}

func TestEncodeContext(t *testing.T) {
	t.Run("nil tags defaults to empty list", func(t *testing.T) {
		// given
		context := &model.Context{
			Entity:     "context",
			Schema:     1,
			URI:        "scio://contexts/ecommerce",
			Name:       "E-Commerce",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       nil,
			Relations:  []model.RelationRef{},
		}
		// when
		result, err := model.EncodeContext(context)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "tags: []")
	})

	t.Run("nil relations defaults to empty list", func(t *testing.T) {
		// given
		context := &model.Context{
			Entity:     "context",
			Schema:     1,
			URI:        "scio://contexts/ecommerce",
			Name:       "E-Commerce",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{},
			Relations:  nil,
		}
		// when
		result, err := model.EncodeContext(context)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "relations: []")
	})

	t.Run("does not modify the original", func(t *testing.T) {
		// given
		context := &model.Context{
			Entity:     "context",
			Schema:     1,
			URI:        "scio://contexts/x",
			Name:       "X",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		_, err := model.EncodeContext(context)
		// then
		assert.NoError(t, err)
		assert.Nil(t, context.Tags)
		assert.Nil(t, context.Relations)
	})

	t.Run("explicit lists are kept", func(t *testing.T) {
		// given
		context := &model.Context{
			Entity:     "context",
			Schema:     1,
			URI:        "scio://contexts/ecommerce",
			Name:       "E-Commerce",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{"scio://tags/business-rule"},
			Relations: []model.RelationRef{
				{Type: "scio://relations/depends-on", Target: "scio://contexts/payment"},
			},
		}
		// when
		result, err := model.EncodeContext(context)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "scio://tags/business-rule")
		assert.Contains(t, result, "scio://relations/depends-on")
		assert.Contains(t, result, "scio://contexts/payment")
	})

	t.Run("body is written after the frontmatter", func(t *testing.T) {
		// given
		body := "Top-level knowledge area.\n"
		context := &model.Context{
			Entity:     "context",
			Schema:     1,
			URI:        "scio://contexts/x",
			Name:       "X",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Tags:       []string{},
			Relations:  []model.RelationRef{},
			Body:       body,
		}
		// when
		result, err := model.EncodeContext(context)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasSuffix(result, body))
	})

	t.Run("output starts with the frontmatter delimiter", func(t *testing.T) {
		// given
		context := &model.Context{
			Entity:     "context",
			Schema:     1,
			URI:        "scio://contexts/x",
			Name:       "X",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		result, err := model.EncodeContext(context)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasPrefix(result, "---\n"))
	})
}

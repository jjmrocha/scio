package model_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTag(t *testing.T) {
	t.Run("valid tag", func(t *testing.T) {
		// given
		meta := `entity: tag
schema: 1
uri: scio://tags/business-rule
version: 1
created: 2026-02-15T10:00:00Z
last-update: 2026-02-19T14:30:00Z
allowed-entities:
    - context
    - domain
    - concept
broader: []
narrower: []`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseTag(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, "tag", result.Entity)
		assert.Equal(t, 1, result.Schema)
		assert.Equal(t, "scio://tags/business-rule", result.URI)
		assert.Equal(t, 1, result.Version)
		assert.True(t, result.Created.Equal(time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC)))
		assert.True(t, result.LastUpdate.Equal(time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC)))
		assert.Equal(t, []string{"context", "domain", "concept"}, result.AllowedEntities)
		assert.Equal(t, []string{}, result.Broader)
		assert.Equal(t, []string{}, result.Narrower)
	})

	t.Run("body is extracted", func(t *testing.T) {
		// given
		meta := `entity: tag
schema: 1
uri: scio://tags/pricing
version: 2
created: 2026-01-01T00:00:00Z
last-update: 2026-01-02T00:00:00Z
allowed-entities:
    - concept
broader: []
narrower: []`
		body := "Tags all entities related to pricing logic.\n"
		content := entityContent(meta, body)
		// when
		result, err := model.ParseTag(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, body, result.Body)
	})

	t.Run("empty allowed-entities", func(t *testing.T) {
		// given
		meta := `entity: tag
schema: 1
uri: scio://tags/disabled
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
allowed-entities: []
broader: []
narrower: []`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseTag(content)
		// then
		require.NoError(t, err)
		assert.Empty(t, result.AllowedEntities)
	})

	t.Run("broader and narrower", func(t *testing.T) {
		// given
		meta := `entity: tag
schema: 1
uri: scio://tags/discount
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
allowed-entities:
    - concept
broader:
    - scio://tags/pricing
narrower:
    - scio://tags/seasonal-discount
    - scio://tags/bulk-discount`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseTag(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, []string{"scio://tags/pricing"}, result.Broader)
		assert.Equal(t, []string{"scio://tags/seasonal-discount", "scio://tags/bulk-discount"}, result.Narrower)
	})

	t.Run("missing frontmatter", func(t *testing.T) {
		tests := []struct {
			name  string
			input string
		}{
			{name: "empty string", input: ""},
			{name: "no delimiters", input: "entity: tag\nschema: 1"},
			{name: "only opening delimiter", input: "---\nentity: tag\n"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				input := tc.input
				// when
				result, err := model.ParseTag(input)
				// then
				assert.ErrorContains(t, err, "failed to parse tag file")
				assert.Nil(t, result)
			})
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		// given
		content := entityContent("entity: [\nbad yaml", "")
		// when
		result, err := model.ParseTag(content)
		// then
		assert.ErrorContains(t, err, "failed to unmarshal tag metadata")
		assert.Nil(t, result)
	})

	t.Run("wrong entity type", func(t *testing.T) {
		tests := []struct {
			name       string
			entityType string
		}{
			{name: "concept entity", entityType: "concept"},
			{name: "context entity", entityType: "context"},
			{name: "domain entity", entityType: "domain"},
			{name: "relation entity", entityType: "relation"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				meta := "entity: " + tc.entityType + "\nschema: 1\nuri: scio://tags/x\nversion: 1\ncreated: 2026-01-01T00:00:00Z\nlast-update: 2026-01-01T00:00:00Z\nallowed-entities: []\nbroader: []\nnarrower: []"
				content := entityContent(meta, "")
				// when
				result, err := model.ParseTag(content)
				// then
				assert.ErrorContains(t, err, "invalid entity type")
				assert.ErrorContains(t, err, tc.entityType)
				assert.Nil(t, result)
			})
		}
	})

	t.Run("parses the output of EncodeTag", func(t *testing.T) {
		// given
		original := &model.Tag{
			Entity:          "tag",
			Schema:          1,
			URI:             "scio://tags/business-rule",
			Version:         3,
			Created:         time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC),
			LastUpdate:      time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC),
			AllowedEntities: []string{"context", "domain", "concept"},
			Broader:         []string{"scio://tags/rule"},
			Narrower:        []string{"scio://tags/payment-rule"},
			Body:            "All entities that encode a business rule.\n",
		}
		encoded, err := model.EncodeTag(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseTag(encoded)
		// then
		require.NoError(t, err)
		assert.Equal(t, original.Entity, result.Entity)
		assert.Equal(t, original.Schema, result.Schema)
		assert.Equal(t, original.URI, result.URI)
		assert.Equal(t, original.Version, result.Version)
		assert.True(t, original.Created.Equal(result.Created))
		assert.True(t, original.LastUpdate.Equal(result.LastUpdate))
		assert.Equal(t, original.AllowedEntities, result.AllowedEntities)
		assert.Equal(t, original.Broader, result.Broader)
		assert.Equal(t, original.Narrower, result.Narrower)
		assert.Equal(t, original.Body, result.Body)
	})

	t.Run("parses the defaults EncodeTag writes for nil lists", func(t *testing.T) {
		// given
		original := &model.Tag{
			Entity:     "tag",
			Schema:     1,
			URI:        "scio://tags/x",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		encoded, err := model.EncodeTag(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseTag(encoded)
		// then
		require.NoError(t, err)
		assert.Equal(t, []string{"context", "domain", "concept"}, result.AllowedEntities)
		assert.Equal(t, []string{}, result.Broader)
		assert.Equal(t, []string{}, result.Narrower)
	})
}

func TestEncodeTag(t *testing.T) {
	t.Run("nil allowed-entities defaults to all entity types", func(t *testing.T) {
		// given
		tag := &model.Tag{
			Entity:          "tag",
			Schema:          1,
			URI:             "scio://tags/new",
			Version:         1,
			Created:         time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			AllowedEntities: nil,
			Broader:         []string{},
			Narrower:        []string{},
		}
		// when
		result, err := model.EncodeTag(tag)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "- context")
		assert.Contains(t, result, "- domain")
		assert.Contains(t, result, "- concept")
	})

	t.Run("does not modify the original", func(t *testing.T) {
		// given
		tag := &model.Tag{
			Entity:     "tag",
			Schema:     1,
			URI:        "scio://tags/x",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		_, err := model.EncodeTag(tag)
		// then
		assert.NoError(t, err)
		assert.Nil(t, tag.AllowedEntities)
		assert.Nil(t, tag.Broader)
		assert.Nil(t, tag.Narrower)
	})

	t.Run("nil broader defaults to empty list", func(t *testing.T) {
		// given
		tag := &model.Tag{
			Entity:          "tag",
			Schema:          1,
			URI:             "scio://tags/x",
			Version:         1,
			Created:         time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			AllowedEntities: []string{},
			Broader:         nil,
			Narrower:        []string{},
		}
		// when
		result, err := model.EncodeTag(tag)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "broader: []")
	})

	t.Run("nil narrower defaults to empty list", func(t *testing.T) {
		// given
		tag := &model.Tag{
			Entity:          "tag",
			Schema:          1,
			URI:             "scio://tags/x",
			Version:         1,
			Created:         time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			AllowedEntities: []string{},
			Broader:         []string{},
			Narrower:        nil,
		}
		// when
		result, err := model.EncodeTag(tag)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "narrower: []")
	})

	t.Run("explicit lists are kept", func(t *testing.T) {
		// given
		tag := &model.Tag{
			Entity:          "tag",
			Schema:          1,
			URI:             "scio://tags/discount",
			Version:         1,
			Created:         time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			AllowedEntities: []string{"concept"},
			Broader:         []string{"scio://tags/pricing"},
			Narrower:        []string{"scio://tags/seasonal-discount"},
		}
		// when
		result, err := model.EncodeTag(tag)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "- concept")
		assert.NotContains(t, result, "- context")
		assert.Contains(t, result, "scio://tags/pricing")
		assert.Contains(t, result, "scio://tags/seasonal-discount")
	})

	t.Run("body is written after the frontmatter", func(t *testing.T) {
		// given
		body := "Human-readable description of the tag.\n"
		tag := &model.Tag{
			Entity:          "tag",
			Schema:          1,
			URI:             "scio://tags/x",
			Version:         1,
			Created:         time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			AllowedEntities: []string{},
			Broader:         []string{},
			Narrower:        []string{},
			Body:            body,
		}
		// when
		result, err := model.EncodeTag(tag)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasSuffix(result, body))
	})

	t.Run("output starts with the frontmatter delimiter", func(t *testing.T) {
		// given
		tag := &model.Tag{
			Entity:     "tag",
			Schema:     1,
			URI:        "scio://tags/x",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		result, err := model.EncodeTag(tag)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasPrefix(result, "---\n"))
	})
}

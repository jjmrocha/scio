package model_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRelationType(t *testing.T) {
	t.Run("valid relation type", func(t *testing.T) {
		// given
		meta := `entity: relation
schema: 1
uri: scio://relations/implements
version: 1
created: 2026-02-15T10:00:00Z
last-update: 2026-02-19T14:30:00Z
inverse-of: scio://relations/implemented-by
allowed-source-entities:
    - context
    - domain
    - concept
allowed-target-entities:
    - concept
transitive: false
symmetric: false`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseRelationType(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, "relation", result.Entity)
		assert.Equal(t, 1, result.Schema)
		assert.Equal(t, "scio://relations/implements", result.URI)
		assert.Equal(t, 1, result.Version)
		assert.True(t, result.Created.Equal(time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC)))
		assert.True(t, result.LastUpdate.Equal(time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC)))
		assert.Equal(t, "scio://relations/implemented-by", result.InverseOf)
		assert.Equal(t, []string{"context", "domain", "concept"}, result.AllowedSourceEntities)
		assert.Equal(t, []string{"concept"}, result.AllowedTargetEntities)
		assert.False(t, result.Transitive)
		assert.False(t, result.Symmetric)
	})

	t.Run("transitive and symmetric", func(t *testing.T) {
		// given
		meta := `entity: relation
schema: 1
uri: scio://relations/related-to
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
allowed-source-entities: []
allowed-target-entities: []
transitive: true
symmetric: true`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseRelationType(content)
		// then
		require.NoError(t, err)
		assert.True(t, result.Transitive)
		assert.True(t, result.Symmetric)
	})

	t.Run("missing inverse-of is valid", func(t *testing.T) {
		// given
		meta := `entity: relation
schema: 1
uri: scio://relations/owns
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
allowed-source-entities: []
allowed-target-entities: []
transitive: false
symmetric: false`
		content := entityContent(meta, "")
		// when
		result, err := model.ParseRelationType(content)
		// then
		require.NoError(t, err)
		assert.Empty(t, result.InverseOf)
	})

	t.Run("body is extracted", func(t *testing.T) {
		// given
		meta := `entity: relation
schema: 1
uri: scio://relations/implements
version: 1
created: 2026-01-01T00:00:00Z
last-update: 2026-01-01T00:00:00Z
allowed-source-entities: []
allowed-target-entities: []
transitive: false
symmetric: false`
		body := "Indicates that an entity implements a policy or specification.\n"
		content := entityContent(meta, body)
		// when
		result, err := model.ParseRelationType(content)
		// then
		require.NoError(t, err)
		assert.Equal(t, body, result.Body)
	})

	t.Run("missing frontmatter", func(t *testing.T) {
		tests := []struct {
			name  string
			input string
		}{
			{name: "empty string", input: ""},
			{name: "no delimiters", input: "entity: relation\nschema: 1"},
			{name: "only opening delimiter", input: "---\nentity: relation\n"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				input := tc.input
				// when
				result, err := model.ParseRelationType(input)
				// then
				assert.ErrorContains(t, err, "failed to parse relation file")
				assert.Nil(t, result)
			})
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		// given
		content := entityContent("entity: [\nbad yaml", "")
		// when
		result, err := model.ParseRelationType(content)
		// then
		assert.ErrorContains(t, err, "failed to unmarshal relation metadata")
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
			{name: "concept entity", entityType: "concept"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				meta := "entity: " + tc.entityType + "\nschema: 1\nuri: scio://relations/x\nversion: 1\ncreated: 2026-01-01T00:00:00Z\nlast-update: 2026-01-01T00:00:00Z\nallowed-source-entities: []\nallowed-target-entities: []\ntransitive: false\nsymmetric: false"
				content := entityContent(meta, "")
				// when
				result, err := model.ParseRelationType(content)
				// then
				assert.ErrorContains(t, err, "invalid entity type")
				assert.ErrorContains(t, err, tc.entityType)
				assert.Nil(t, result)
			})
		}
	})

	t.Run("parses the output of EncodeRelationType", func(t *testing.T) {
		// given
		original := &model.RelationType{
			Entity:                "relation",
			Schema:                1,
			URI:                   "scio://relations/implements",
			Version:               2,
			Created:               time.Date(2026, 2, 15, 10, 0, 0, 0, time.UTC),
			LastUpdate:            time.Date(2026, 2, 19, 14, 30, 0, 0, time.UTC),
			InverseOf:             "scio://relations/implemented-by",
			AllowedSourceEntities: []string{"context", "domain", "concept"},
			AllowedTargetEntities: []string{"concept"},
			Transitive:            false,
			Symmetric:             false,
			Body:                  "Indicates that an entity implements a specification.\n",
		}
		encoded, err := model.EncodeRelationType(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseRelationType(encoded)
		// then
		require.NoError(t, err)
		assert.Equal(t, original.Entity, result.Entity)
		assert.Equal(t, original.Schema, result.Schema)
		assert.Equal(t, original.URI, result.URI)
		assert.Equal(t, original.Version, result.Version)
		assert.True(t, original.Created.Equal(result.Created))
		assert.True(t, original.LastUpdate.Equal(result.LastUpdate))
		assert.Equal(t, original.InverseOf, result.InverseOf)
		assert.Equal(t, original.AllowedSourceEntities, result.AllowedSourceEntities)
		assert.Equal(t, original.AllowedTargetEntities, result.AllowedTargetEntities)
		assert.Equal(t, original.Transitive, result.Transitive)
		assert.Equal(t, original.Symmetric, result.Symmetric)
		assert.Equal(t, original.Body, result.Body)
	})

	t.Run("parses the defaults EncodeRelationType writes for nil lists", func(t *testing.T) {
		// given
		original := &model.RelationType{
			Entity:     "relation",
			Schema:     1,
			URI:        "scio://relations/x",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		encoded, err := model.EncodeRelationType(original)
		require.NoError(t, err)
		// when
		result, err := model.ParseRelationType(encoded)
		// then
		require.NoError(t, err)
		assert.Equal(t, []string{"context", "domain", "concept"}, result.AllowedSourceEntities)
		assert.Equal(t, []string{"context", "domain", "concept"}, result.AllowedTargetEntities)
	})
}

func TestEncodeRelationType(t *testing.T) {
	t.Run("nil allowed-source-entities defaults to all entity types", func(t *testing.T) {
		// given
		relation := &model.RelationType{
			Entity:                "relation",
			Schema:                1,
			URI:                   "scio://relations/implements",
			Version:               1,
			Created:               time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:            time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			AllowedSourceEntities: nil,
			AllowedTargetEntities: []string{},
		}
		// when
		result, err := model.EncodeRelationType(relation)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "- context")
		assert.Contains(t, result, "- domain")
		assert.Contains(t, result, "- concept")
	})

	t.Run("nil allowed-target-entities defaults to all entity types", func(t *testing.T) {
		// given
		relation := &model.RelationType{
			Entity:                "relation",
			Schema:                1,
			URI:                   "scio://relations/implements",
			Version:               1,
			Created:               time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:            time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			AllowedSourceEntities: []string{},
			AllowedTargetEntities: nil,
		}
		// when
		result, err := model.EncodeRelationType(relation)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "- context")
		assert.Contains(t, result, "- domain")
		assert.Contains(t, result, "- concept")
	})

	t.Run("does not modify the original", func(t *testing.T) {
		// given
		relation := &model.RelationType{
			Entity:     "relation",
			Schema:     1,
			URI:        "scio://relations/x",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		_, err := model.EncodeRelationType(relation)
		// then
		assert.NoError(t, err)
		assert.Nil(t, relation.AllowedSourceEntities)
		assert.Nil(t, relation.AllowedTargetEntities)
	})

	t.Run("explicit lists are kept", func(t *testing.T) {
		// given
		relation := &model.RelationType{
			Entity:                "relation",
			Schema:                1,
			URI:                   "scio://relations/implements",
			Version:               1,
			Created:               time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:            time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			AllowedSourceEntities: []string{"concept"},
			AllowedTargetEntities: []string{"concept"},
		}
		// when
		result, err := model.EncodeRelationType(relation)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "- concept")
		assert.NotContains(t, result, "- context")
		assert.NotContains(t, result, "- domain")
	})

	t.Run("empty inverse-of is left out", func(t *testing.T) {
		// given
		relation := &model.RelationType{
			Entity:                "relation",
			Schema:                1,
			URI:                   "scio://relations/owns",
			Version:               1,
			Created:               time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:            time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			InverseOf:             "",
			AllowedSourceEntities: []string{},
			AllowedTargetEntities: []string{},
		}
		// when
		result, err := model.EncodeRelationType(relation)
		// then
		assert.NoError(t, err)
		assert.NotContains(t, result, "inverse-of")
	})

	t.Run("inverse-of is written when set", func(t *testing.T) {
		// given
		relation := &model.RelationType{
			Entity:                "relation",
			Schema:                1,
			URI:                   "scio://relations/implements",
			Version:               1,
			Created:               time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:            time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			InverseOf:             "scio://relations/implemented-by",
			AllowedSourceEntities: []string{},
			AllowedTargetEntities: []string{},
		}
		// when
		result, err := model.EncodeRelationType(relation)
		// then
		assert.NoError(t, err)
		assert.Contains(t, result, "scio://relations/implemented-by")
	})

	t.Run("body is written after the frontmatter", func(t *testing.T) {
		// given
		body := "Indicates that an entity implements a specification.\n"
		relation := &model.RelationType{
			Entity:                "relation",
			Schema:                1,
			URI:                   "scio://relations/implements",
			Version:               1,
			Created:               time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate:            time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			AllowedSourceEntities: []string{},
			AllowedTargetEntities: []string{},
			Body:                  body,
		}
		// when
		result, err := model.EncodeRelationType(relation)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasSuffix(result, body))
	})

	t.Run("output starts with the frontmatter delimiter", func(t *testing.T) {
		// given
		relation := &model.RelationType{
			Entity:     "relation",
			Schema:     1,
			URI:        "scio://relations/x",
			Version:    1,
			Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			LastUpdate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		// when
		result, err := model.EncodeRelationType(relation)
		// then
		assert.NoError(t, err)
		assert.True(t, strings.HasPrefix(result, "---\n"))
	})
}

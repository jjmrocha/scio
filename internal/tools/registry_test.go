package tools_test

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/resources"
	"github.com/jjmrocha/scio/internal/tools"
)

const (
	tagPattern      = `^scio://(contexts/[a-z0-9][a-z0-9-]*/)?tags/[a-z0-9][a-z0-9-]*$`
	relationPattern = `^scio://(contexts/[a-z0-9][a-z0-9-]*/)?relations/[a-z0-9][a-z0-9-]*$`
)

// fixedNow is 10:30:00.5 in a zone one hour ahead of UTC, so a tag file must show 09:30:00 UTC.
var fixedNow = time.Date(2026, 12, 19, 10, 30, 0, 500_000_000, time.FixedZone("UTC+1", 60*60))

func TestTagCreate(t *testing.T) {
	t.Run("valid call returns the tag file and wakes the worker", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		arguments := validArguments()
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.False(t, result.IsError)
		expected := "---\n" +
			"entity: tag\n" +
			"schema: 1\n" +
			"uri: scio://tags/critical\n" +
			"version: 1\n" +
			"created: 2026-12-19T09:30:00Z\n" +
			"last-update: 2026-12-19T09:30:00Z\n" +
			"allowed-entities:\n" +
			"    - concept\n" +
			"broader: []\n" +
			"narrower: []\n" +
			"\n" +
			"---\n" +
			"Marks the rules that must never break.\n"
		assert.Equal(t, expected, mustResultText(t, result))
		assert.Equal(t, int32(1), server.wakeCount.Load())
	})

	t.Run("created tag can be read and is listed", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		created := mustCreateTag(t, server, "scio://tags/critical")
		// when
		result, err := server.session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags/critical"})
		// then
		require.NoError(t, err)
		require.Len(t, result.Contents, 1)
		assert.Equal(t, created, result.Contents[0].Text)
		assert.JSONEq(t, `[{"uri":"scio://tags/critical"}]`, mustReadTagList(t, server))
	})

	t.Run("uppercase address is converted to lowercase", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		// when
		created := mustCreateTag(t, server, "scio://tags/Critical")
		// then
		assert.Equal(t, "scio://tags/critical", mustParseTag(t, created).URI)
		assert.JSONEq(t, `[{"uri":"scio://tags/critical"}]`, mustReadTagList(t, server))
	})

	t.Run("tag inside a context is listed only in that context", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		// when
		created := mustCreateTag(t, server, "scio://contexts/shop/tags/critical")
		// then
		assert.Equal(t, "scio://contexts/shop/tags/critical", mustParseTag(t, created).URI)
		assert.Equal(t, created, mustReadText(t, server, "scio://contexts/shop/tags/critical"))
		assert.JSONEq(t, `[{"uri":"scio://contexts/shop/tags/critical"}]`, mustReadText(t, server, "scio://contexts/shop/tags"))
		assert.JSONEq(t, `[]`, mustReadTagList(t, server))
	})

	t.Run("same slug can exist globally and inside a context", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		global := mustCreateTag(t, server, "scio://tags/critical")
		// when
		local := mustCreateTag(t, server, "scio://contexts/shop/tags/critical")
		// then
		assert.Equal(t, global, mustReadText(t, server, "scio://tags/critical"))
		assert.Equal(t, local, mustReadText(t, server, "scio://contexts/shop/tags/critical"))
	})

	t.Run("missing context records nothing", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		arguments := validArguments()
		arguments["uri"] = "scio://contexts/shop/tags/critical"
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		toolErr := mustToolError(t, result)
		assert.Equal(t, "PARENT_NOT_FOUND", toolErr.ErrorCode)
		assert.Equal(t, map[string]any{
			"parent_type": "context",
			"parent_uri":  "scio://contexts/shop",
			"child_uri":   "scio://contexts/shop/tags/critical",
		}, toolErr.Details)
		assert.JSONEq(t, `[]`, mustReadTagList(t, server))
		assert.Equal(t, int32(0), server.wakeCount.Load())
	})

	t.Run("cleans the allowed entity types", func(t *testing.T) {
		tests := []struct {
			name     string
			values   any
			expected []string
		}{
			{name: "one type", values: []string{"concept"}, expected: []string{"concept"}},
			{name: "uppercase values", values: []string{"Concept", "DOMAIN"}, expected: []string{"domain", "concept"}},
			{name: "repeated values", values: []string{"concept", "concept", "domain"}, expected: []string{"domain", "concept"}},
			{name: "reverse order", values: []string{"concept", "domain", "context"}, expected: []string{"context", "domain", "concept"}},
			{name: "empty list allows all types", values: []string{}, expected: []string{"context", "domain", "concept"}},
			{name: "null allows all types", values: nil, expected: []string{"context", "domain", "concept"}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				arguments := validArguments()
				arguments["allowed-entities"] = tc.values
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.Equal(t, tc.expected, mustParseTag(t, mustResultText(t, result)).AllowedEntities)
			})
		}
	})

	t.Run("turns the description into the body", func(t *testing.T) {
		oneMiB := strings.Repeat("a", 1<<20)

		tests := []struct {
			name        string
			description string
			expected    string
		}{
			{name: "adds a final newline", description: "Marks the rules that must never break.", expected: "Marks the rules that must never break.\n"},
			{name: "keeps an existing final newline", description: "Marks the rules.\n\nSee the policy.\n", expected: "Marks the rules.\n\nSee the policy.\n"},
			{name: "accepts exactly 1 MiB", description: oneMiB, expected: oneMiB + "\n"},
			{
				name:        "keeps lines that look like a header",
				description: "---\nentity: concept\nversion: 99\n---\nAfter the lines.",
				expected:    "---\nentity: concept\nversion: 99\n---\nAfter the lines.\n",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				arguments := validArguments()
				arguments["description"] = tc.description
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError)
				tag := mustParseTag(t, mustResultText(t, result))
				assert.Equal(t, tc.expected, tag.Body)
				assert.Equal(t, 1, tag.Version)
			})
		}
	})

	t.Run("bad input records nothing", func(t *testing.T) {
		tests := []struct {
			name            string
			argument        string
			value           any
			expectedCode    string
			expectedDetails map[string]any
		}{
			{
				name:            "relation type address",
				argument:        "uri",
				value:           "scio://relations/implements",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://relations/implements", "expected_pattern": tagPattern},
			},
			{
				name:            "concept address",
				argument:        "uri",
				value:           "scio://contexts/shop/domains/rules/concepts/discount",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://contexts/shop/domains/rules/concepts/discount", "expected_pattern": tagPattern},
			},
			{
				name:            "plain word instead of an address",
				argument:        "uri",
				value:           "critical",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "critical", "expected_pattern": tagPattern},
			},
			{
				name:            "slug with an underscore",
				argument:        "uri",
				value:           "scio://tags/business_rule",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://tags/business_rule", "expected_pattern": tagPattern},
			},
			{
				name:            "blank description",
				argument:        "description",
				value:           "  \n\t",
				expectedCode:    "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "description", "value": "  \n\t", "constraint": "must not be blank"},
			},
			{
				name:            "description one byte over 1 MiB",
				argument:        "description",
				value:           strings.Repeat("a", 1<<20+1),
				expectedCode:    "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "description", "value": float64(1<<20 + 1), "constraint": "must be at most 1048576 bytes"},
			},
			{
				name:         "unknown entity type",
				argument:     "allowed-entities",
				value:        []string{"concept", "Policy"},
				expectedCode: "VALIDATION_FAILED",
				expectedDetails: map[string]any{
					"field": "allowed-entities", "value": "Policy", "constraint": "each value must be context, domain or concept",
				},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				arguments := validArguments()
				arguments[tc.argument] = tc.value
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, tc.expectedCode, toolErr.ErrorCode)
				assert.Equal(t, tc.expectedDetails, toolErr.Details)
				assert.JSONEq(t, `[]`, mustReadTagList(t, server))
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})
		}
	})

	t.Run("second create of the same tag", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		created := mustCreateTag(t, server, "scio://tags/critical")
		arguments := map[string]any{
			"uri":              "scio://tags/critical",
			"description":      "Another meaning.",
			"allowed-entities": []string{"domain"},
		}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		toolErr := mustToolError(t, result)
		assert.Equal(t, "ALREADY_EXISTS", toolErr.ErrorCode)
		assert.Equal(t, map[string]any{"entity_type": "tag", "uri": "scio://tags/critical"}, toolErr.Details)
		assert.Equal(t, created, mustReadText(t, server, "scio://tags/critical"))
		assert.Equal(t, int32(1), server.wakeCount.Load())
	})

	t.Run("missing address", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		arguments := validArguments()
		delete(arguments, "uri")
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), `missing properties: ["uri"]`)
		assert.Equal(t, int32(0), server.wakeCount.Load())
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		server := mustServer(t, idx)
		require.NoError(t, idx.Close())
		arguments := validArguments()
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), "database is closed")
		assert.Equal(t, int32(0), server.wakeCount.Load())
	})
}

func TestRelationCreate(t *testing.T) {
	t.Run("valid call returns the relation type file and wakes the worker", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		arguments := relationArguments("scio://relations/implements")
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "relation_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.False(t, result.IsError)
		expected := "---\n" +
			"entity: relation\n" +
			"schema: 1\n" +
			"uri: scio://relations/implements\n" +
			"version: 1\n" +
			"created: 2026-12-19T09:30:00Z\n" +
			"last-update: 2026-12-19T09:30:00Z\n" +
			"allowed-source-entities:\n" +
			"    - concept\n" +
			"allowed-target-entities:\n" +
			"    - domain\n" +
			"    - concept\n" +
			"transitive: true\n" +
			"symmetric: false\n" +
			"\n" +
			"---\n" +
			"A business rule implements a policy.\n"
		assert.Equal(t, expected, mustResultText(t, result))
		assert.Equal(t, int32(1), server.wakeCount.Load())
	})

	t.Run("created relation type is listed only in its own scope", func(t *testing.T) {
		tests := []struct {
			name            string
			address         string
			expectedGlobal  string
			expectedContext string
		}{
			{
				name:            "global",
				address:         "scio://relations/implements",
				expectedGlobal:  `[{"uri":"scio://relations/implements"}]`,
				expectedContext: `[]`,
			},
			{
				name:            "inside a context",
				address:         "scio://contexts/shop/relations/implements",
				expectedGlobal:  `[]`,
				expectedContext: `[{"uri":"scio://contexts/shop/relations/implements"}]`,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
				// when
				created := mustCallTool(t, server, "relation_create", relationArguments(tc.address))
				// then
				assert.Equal(t, tc.address, mustParseRelationType(t, created).URI)
				assert.Equal(t, created, mustReadText(t, server, tc.address))
				assert.JSONEq(t, tc.expectedGlobal, mustReadText(t, server, "scio://relations"))
				assert.JSONEq(t, tc.expectedContext, mustReadText(t, server, "scio://contexts/shop/relations"))
			})
		}
	})

	t.Run("same slug can exist globally and inside a context", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		global := mustCallTool(t, server, "relation_create", relationArguments("scio://relations/implements"))
		// when
		local := mustCallTool(t, server, "relation_create", relationArguments("scio://contexts/shop/relations/implements"))
		// then
		assert.Equal(t, global, mustReadText(t, server, "scio://relations/implements"))
		assert.Equal(t, local, mustReadText(t, server, "scio://contexts/shop/relations/implements"))
	})

	t.Run("cleans the input", func(t *testing.T) {
		all := []string{"context", "domain", "concept"}

		tests := []struct {
			name            string
			argument        string
			value           any
			expectedSources []string
			expectedTargets []string
		}{
			{name: "uppercase address", argument: "uri", value: "scio://relations/Implements", expectedSources: []string{"concept"}, expectedTargets: []string{"domain", "concept"}},
			{name: "uppercase and repeated sources", argument: "allowed-source-entities", value: []string{"Domain", "CONTEXT", "domain"}, expectedSources: []string{"context", "domain"}, expectedTargets: []string{"domain", "concept"}},
			{name: "empty sources allow all types", argument: "allowed-source-entities", value: []string{}, expectedSources: all, expectedTargets: []string{"domain", "concept"}},
			{name: "null sources allow all types", argument: "allowed-source-entities", value: nil, expectedSources: all, expectedTargets: []string{"domain", "concept"}},
			{name: "empty targets allow all types", argument: "allowed-target-entities", value: []string{}, expectedSources: []string{"concept"}, expectedTargets: all},
			{name: "null targets allow all types", argument: "allowed-target-entities", value: nil, expectedSources: []string{"concept"}, expectedTargets: all},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				arguments := relationArguments("scio://relations/implements")
				arguments[tc.argument] = tc.value
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "relation_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				relation := mustParseRelationType(t, mustResultText(t, result))
				assert.Equal(t, "scio://relations/implements", relation.URI)
				assert.Equal(t, tc.expectedSources, relation.AllowedSourceEntities)
				assert.Equal(t, tc.expectedTargets, relation.AllowedTargetEntities)
			})
		}
	})

	t.Run("keeps transitive and symmetric apart", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		arguments := relationArguments("scio://relations/related-to")
		arguments["transitive"] = false
		arguments["symmetric"] = true
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "relation_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		relation := mustParseRelationType(t, mustResultText(t, result))
		assert.False(t, relation.Transitive)
		assert.True(t, relation.Symmetric)
	})

	t.Run("bad input records nothing", func(t *testing.T) {
		tests := []struct {
			name            string
			argument        string
			value           any
			expectedCode    string
			expectedDetails map[string]any
		}{
			{
				name:            "tag address",
				argument:        "uri",
				value:           "scio://tags/critical",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://tags/critical", "expected_pattern": relationPattern},
			},
			{
				name:            "plain word instead of an address",
				argument:        "uri",
				value:           "implements",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "implements", "expected_pattern": relationPattern},
			},
			{
				name:            "blank description",
				argument:        "description",
				value:           "  \n\t",
				expectedCode:    "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "description", "value": "  \n\t", "constraint": "must not be blank"},
			},
			{
				name:            "description one byte over 1 MiB",
				argument:        "description",
				value:           strings.Repeat("a", 1<<20+1),
				expectedCode:    "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "description", "value": float64(1<<20 + 1), "constraint": "must be at most 1048576 bytes"},
			},
			{
				name:         "unknown source type",
				argument:     "allowed-source-entities",
				value:        []string{"concept", "Policy"},
				expectedCode: "VALIDATION_FAILED",
				expectedDetails: map[string]any{
					"field": "allowed-source-entities", "value": "Policy", "constraint": "each value must be context, domain or concept",
				},
			},
			{
				name:         "unknown target type",
				argument:     "allowed-target-entities",
				value:        []string{"tag"},
				expectedCode: "VALIDATION_FAILED",
				expectedDetails: map[string]any{
					"field": "allowed-target-entities", "value": "tag", "constraint": "each value must be context, domain or concept",
				},
			},
			{
				name:         "missing context",
				argument:     "uri",
				value:        "scio://contexts/shop/relations/implements",
				expectedCode: "PARENT_NOT_FOUND",
				expectedDetails: map[string]any{
					"parent_type": "context",
					"parent_uri":  "scio://contexts/shop",
					"child_uri":   "scio://contexts/shop/relations/implements",
				},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				arguments := relationArguments("scio://relations/implements")
				arguments[tc.argument] = tc.value
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "relation_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, tc.expectedCode, toolErr.ErrorCode)
				assert.Equal(t, tc.expectedDetails, toolErr.Details)
				assert.JSONEq(t, `[]`, mustReadText(t, server, "scio://relations"))
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})
		}
	})

	t.Run("second create of the same relation type", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		created := mustCallTool(t, server, "relation_create", relationArguments("scio://relations/implements"))
		arguments := relationArguments("scio://relations/implements")
		arguments["description"] = "Another meaning."
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "relation_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		toolErr := mustToolError(t, result)
		assert.Equal(t, "ALREADY_EXISTS", toolErr.ErrorCode)
		assert.Equal(t, map[string]any{"entity_type": "relation", "uri": "scio://relations/implements"}, toolErr.Details)
		assert.Equal(t, created, mustReadText(t, server, "scio://relations/implements"))
		assert.Equal(t, int32(1), server.wakeCount.Load())
	})

	t.Run("every parameter is required", func(t *testing.T) {
		for argument := range relationArguments("scio://relations/implements") {
			t.Run(argument, func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				arguments := relationArguments("scio://relations/implements")
				delete(arguments, argument)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "relation_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Contains(t, mustResultText(t, result), `missing properties: ["`+argument+`"]`)
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})
		}
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		server := mustServer(t, idx)
		require.NoError(t, idx.Close())
		arguments := relationArguments("scio://relations/implements")
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "relation_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), "database is closed")
		assert.Equal(t, int32(0), server.wakeCount.Load())
	})
}

func TestEntityCreate(t *testing.T) {
	for _, tc := range entityToolCases() {
		t.Run(tc.tool, func(t *testing.T) {
			t.Run("valid call returns the file and wakes the worker", func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				mustCreateParents(t, server, tc)
				before := server.wakeCount.Load()
				arguments := entityArguments(tc.address, tc.name)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.False(t, result.IsError)
				assert.Equal(t, tc.expectedFile, mustResultText(t, result))
				assert.Equal(t, before+1, server.wakeCount.Load())
			})

			t.Run("created entity can be read and is listed with its name", func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				mustCreateParents(t, server, tc)
				created := mustCallTool(t, server, tc.tool, entityArguments(tc.address, tc.name))
				// when
				result := mustReadText(t, server, tc.address)
				// then
				assert.Equal(t, created, result)
				assert.JSONEq(t, mustListJSON(t, tc.address, tc.name), mustReadText(t, server, tc.collection))
			})

			t.Run("address is converted to lowercase and the name keeps its case", func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				mustCreateParents(t, server, tc)
				arguments := entityArguments(strings.ToUpper(tc.address), "E-Commerce Platform")
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.Contains(t, mustResultText(t, result), "\nuri: "+tc.address+"\nname: E-Commerce Platform\n")
				assert.JSONEq(t, mustListJSON(t, tc.address, "E-Commerce Platform"), mustReadText(t, server, tc.collection))
			})

			t.Run("name of exactly 200 multi-byte characters is accepted", func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				mustCreateParents(t, server, tc)
				name := strings.Repeat("é", 200)
				arguments := entityArguments(tc.address, name)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.JSONEq(t, mustListJSON(t, tc.address, name), mustReadText(t, server, tc.collection))
			})

			t.Run("bad input records nothing", func(t *testing.T) {
				badInputs := []struct {
					name            string
					argument        string
					value           any
					expectedCode    string
					expectedDetails map[string]any
				}{
					{
						name:            "address of another entity type",
						argument:        "uri",
						value:           tc.otherAddress,
						expectedCode:    "INVALID_URI_FORMAT",
						expectedDetails: map[string]any{"uri": tc.otherAddress, "expected_pattern": tc.pattern},
					},
					{
						name:            "plain word instead of an address",
						argument:        "uri",
						value:           "shop",
						expectedCode:    "INVALID_URI_FORMAT",
						expectedDetails: map[string]any{"uri": "shop", "expected_pattern": tc.pattern},
					},
					{
						name:            "blank name",
						argument:        "name",
						value:           " \t",
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": "name", "value": " \t", "constraint": "must not be blank"},
					},
					{
						name:            "name with a line feed",
						argument:        "name",
						value:           "Online\nShop",
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": "name", "value": "Online\nShop", "constraint": "must be a single line"},
					},
					{
						name:            "name with a carriage return",
						argument:        "name",
						value:           "Online\rShop",
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": "name", "value": "Online\rShop", "constraint": "must be a single line"},
					},
					{
						name:            "name of 201 characters",
						argument:        "name",
						value:           strings.Repeat("é", 201),
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": "name", "value": float64(201), "constraint": "must be at most 200 characters"},
					},
					{
						name:            "blank description",
						argument:        "description",
						value:           "  \n\t",
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": "description", "value": "  \n\t", "constraint": "must not be blank"},
					},
					{
						name:         "description one byte over 1 MiB",
						argument:     "description",
						value:        strings.Repeat("a", 1<<20+1),
						expectedCode: "VALIDATION_FAILED",
						expectedDetails: map[string]any{
							"field": "description", "value": float64(1<<20 + 1), "constraint": "must be at most 1048576 bytes",
						},
					},
				}

				for _, bad := range badInputs {
					t.Run(bad.name, func(t *testing.T) {
						// given
						server := mustServer(t, mustIndex(t))
						mustCreateParents(t, server, tc)
						before := server.wakeCount.Load()
						arguments := entityArguments(tc.address, tc.name)
						arguments[bad.argument] = bad.value
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						assert.True(t, result.IsError)
						toolErr := mustToolError(t, result)
						assert.Equal(t, bad.expectedCode, toolErr.ErrorCode)
						assert.Equal(t, bad.expectedDetails, toolErr.Details)
						assert.JSONEq(t, `[]`, mustReadText(t, server, tc.collection))
						assert.Equal(t, before, server.wakeCount.Load())
					})
				}
			})

			t.Run("second create of the same address", func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				mustCreateParents(t, server, tc)
				created := mustCallTool(t, server, tc.tool, entityArguments(tc.address, tc.name))
				before := server.wakeCount.Load()
				arguments := entityArguments(tc.address, "Another Name")
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, "ALREADY_EXISTS", toolErr.ErrorCode)
				assert.Equal(t, map[string]any{"entity_type": tc.entityType, "uri": tc.address}, toolErr.Details)
				assert.Equal(t, created, mustReadText(t, server, tc.address))
				assert.Equal(t, before, server.wakeCount.Load())
			})

			if tc.expectedParentDetails != nil {
				t.Run("missing parent records nothing", func(t *testing.T) {
					// given
					server := mustServer(t, mustIndex(t))
					mustCreateParents(t, server, entityToolCase{parents: tc.parents[:len(tc.parents)-1]})
					before := server.wakeCount.Load()
					arguments := entityArguments(tc.address, tc.name)
					// when
					result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
					// then
					require.NoError(t, err)
					assert.True(t, result.IsError)
					toolErr := mustToolError(t, result)
					assert.Equal(t, "PARENT_NOT_FOUND", toolErr.ErrorCode)
					assert.Equal(t, tc.expectedParentDetails, toolErr.Details)
					assert.Equal(t, before, server.wakeCount.Load())
				})
			}
		})
	}
}

func TestRegister(t *testing.T) {
	// given
	server := mustServer(t, mustIndex(t))
	// when
	result, err := server.session.ListTools(t.Context(), nil)
	// then
	require.NoError(t, err)
	expectedTitles := map[string]string{
		"tag_create":      "Create Tag",
		"relation_create": "Create Relation Type",
		"context_create":  "Create Context",
		"domain_create":   "Create Domain",
		"concept_create":  "Create Concept",
		"tag_update":      "Update Tag",
		"relation_update": "Update Relation Type",
		"context_update":  "Update Context",
		"domain_update":   "Update Domain",
		"concept_update":  "Update Concept",

		"tag_delete":      "Delete Tag",
		"relation_delete": "Delete Relation Type",
		"context_delete":  "Delete Context",
		"domain_delete":   "Delete Domain",
		"concept_delete":  "Delete Concept",

		"concept_add_source":    "Add Source",
		"concept_remove_source": "Remove Source",

		"context_add_tag":    "Add Tag to Context",
		"context_remove_tag": "Remove Tag from Context",
		"domain_add_tag":     "Add Tag to Domain",
		"domain_remove_tag":  "Remove Tag from Domain",
		"concept_add_tag":    "Add Tag to Concept",
		"concept_remove_tag": "Remove Tag from Concept",

		"context_add_relation":    "Add Relation to Context",
		"context_remove_relation": "Remove Relation from Context",
		"domain_add_relation":     "Add Relation to Domain",
		"domain_remove_relation":  "Remove Relation from Domain",
		"concept_add_relation":    "Add Relation to Concept",
		"concept_remove_relation": "Remove Relation from Concept",

		"find_by_name":     "Find by Name",
		"find_by_tag":      "Find by Tag",
		"find_by_relation": "Find by Relation",
	}
	readOnly := map[string]bool{"find_by_name": true, "find_by_tag": true, "find_by_relation": true}
	destructive := map[string]bool{
		"tag_delete":              true,
		"relation_delete":         true,
		"context_delete":          true,
		"domain_delete":           true,
		"concept_delete":          true,
		"concept_remove_source":   true,
		"context_remove_tag":      true,
		"domain_remove_tag":       true,
		"concept_remove_tag":      true,
		"context_remove_relation": true,
		"domain_remove_relation":  true,
		"concept_remove_relation": true,
	}
	require.Len(t, result.Tools, len(expectedTitles))
	for _, tool := range result.Tools {
		assert.Equal(t, expectedTitles[tool.Name], tool.Title, tool.Name)
		require.NotNil(t, tool.Annotations, tool.Name)
		assert.Equal(t, new(destructive[tool.Name]), tool.Annotations.DestructiveHint, tool.Name)
		assert.Equal(t, new(false), tool.Annotations.OpenWorldHint, tool.Name)
		assert.Equal(t, readOnly[tool.Name], tool.Annotations.ReadOnlyHint, tool.Name)
	}
}

type toolCall struct {
	tool    string
	address string
	name    string
}

type entityToolCase struct {
	tool                  string
	entityType            string
	address               string
	name                  string
	collection            string
	otherAddress          string
	pattern               string
	parents               []toolCall
	expectedFile          string
	expectedParentDetails map[string]any
}

func entityToolCases() []entityToolCase {
	shop := toolCall{tool: "context_create", address: "scio://contexts/shop", name: "Shop"}
	pricing := toolCall{tool: "domain_create", address: "scio://contexts/shop/domains/pricing", name: "Pricing"}

	return []entityToolCase{
		{
			tool:         "context_create",
			entityType:   "context",
			address:      "scio://contexts/shop",
			name:         "Shop",
			collection:   "scio://contexts",
			otherAddress: "scio://contexts/shop/domains/pricing",
			pattern:      `^scio://contexts/[a-z0-9][a-z0-9-]*$`,
			expectedFile: "---\n" +
				"entity: context\n" +
				"schema: 1\n" +
				"uri: scio://contexts/shop\n" +
				"name: Shop\n" +
				"version: 1\n" +
				"created: 2026-12-19T09:30:00Z\n" +
				"last-update: 2026-12-19T09:30:00Z\n" +
				"tags: []\n" +
				"relations: []\n" +
				"\n" +
				"---\n" +
				"Holds what the team knows about this subject.\n",
		},
		{
			tool:         "domain_create",
			entityType:   "domain",
			address:      "scio://contexts/shop/domains/pricing",
			name:         "Pricing",
			collection:   "scio://contexts/shop/domains",
			otherAddress: "scio://contexts/shop",
			pattern:      `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*$`,
			parents:      []toolCall{shop},
			expectedFile: "---\n" +
				"entity: domain\n" +
				"schema: 1\n" +
				"uri: scio://contexts/shop/domains/pricing\n" +
				"name: Pricing\n" +
				"version: 1\n" +
				"created: 2026-12-19T09:30:00Z\n" +
				"last-update: 2026-12-19T09:30:00Z\n" +
				"tags: []\n" +
				"relations: []\n" +
				"\n" +
				"---\n" +
				"Holds what the team knows about this subject.\n",
			expectedParentDetails: map[string]any{
				"parent_type": "context",
				"parent_uri":  "scio://contexts/shop",
				"child_uri":   "scio://contexts/shop/domains/pricing",
			},
		},
		{
			tool:         "concept_create",
			entityType:   "concept",
			address:      "scio://contexts/shop/domains/pricing/concepts/discount",
			name:         "Discount Calculation",
			collection:   "scio://contexts/shop/domains/pricing/concepts",
			otherAddress: "scio://contexts/shop/domains/pricing",
			pattern:      `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*/concepts/[a-z0-9][a-z0-9-]*$`,
			parents:      []toolCall{shop, pricing},
			expectedFile: "---\n" +
				"entity: concept\n" +
				"schema: 1\n" +
				"uri: scio://contexts/shop/domains/pricing/concepts/discount\n" +
				"name: Discount Calculation\n" +
				"version: 1\n" +
				"created: 2026-12-19T09:30:00Z\n" +
				"last-update: 2026-12-19T09:30:00Z\n" +
				"tags: []\n" +
				"relations: []\n" +
				"sources: []\n" +
				"\n" +
				"---\n" +
				"Holds what the team knows about this subject.\n",
			expectedParentDetails: map[string]any{
				"parent_type": "domain",
				"parent_uri":  "scio://contexts/shop/domains/pricing",
				"child_uri":   "scio://contexts/shop/domains/pricing/concepts/discount",
			},
		},
	}
}

func entityArguments(address, name string) map[string]any {
	return map[string]any{
		"uri":         address,
		"name":        name,
		"description": "Holds what the team knows about this subject.",
	}
}

func mustCreateParents(t testing.TB, server *testServer, tc entityToolCase) {
	t.Helper()
	for _, parent := range tc.parents {
		mustCallTool(t, server, parent.tool, entityArguments(parent.address, parent.name))
	}
}

func mustCallTool(t testing.TB, server *testServer, tool string, arguments map[string]any) string {
	t.Helper()
	result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: unexpected error: %v", tool, err)
	}
	text := mustResultText(t, result)
	if result.IsError {
		t.Fatalf("%s: unexpected error result: %s", tool, text)
	}
	return text
}

func mustListJSON(t testing.TB, address, name string) string {
	t.Helper()
	data, err := json.Marshal([]map[string]string{{"uri": address, "name": name}})
	if err != nil {
		t.Fatalf("encoding the expected list: unexpected error: %v", err)
	}
	return string(data)
}

type testServer struct {
	session   *mcp.ClientSession
	rootDir   string
	wakeCount *atomic.Int32
}

type toolError struct {
	ErrorCode string         `json:"error_code"`
	Details   map[string]any `json:"details"`
}

func validArguments() map[string]any {
	return map[string]any{
		"uri":              "scio://tags/critical",
		"description":      "Marks the rules that must never break.",
		"allowed-entities": []string{"concept"},
	}
}

func relationArguments(address string) map[string]any {
	return map[string]any{
		"uri":                     address,
		"description":             "A business rule implements a policy.",
		"allowed-source-entities": []string{"concept"},
		"allowed-target-entities": []string{"concept", "domain"},
		"transitive":              true,
		"symmetric":               false,
	}
}

func mustIndex(t testing.TB) *index.Index {
	t.Helper()
	idx, err := index.Open(":memory:")
	if err != nil {
		t.Fatalf("index.Open: unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = idx.Close() })
	return idx
}

func mustServer(t testing.TB, idx *index.Index) *testServer {
	t.Helper()
	wakeCount := &atomic.Int32{}
	server := mcp.NewServer(&mcp.Implementation{Name: "scio-test", Version: "v0"}, nil)
	rootDir := t.TempDir()
	resources.Register(server, idx, rootDir)
	tools.Register(server, idx, rootDir, func() { wakeCount.Add(1) }, func() time.Time { return fixedNow })
	serverTransport, clientTransport := mcp.NewInMemoryTransports()

	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect: unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
	session, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect: unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	return &testServer{session: session, rootDir: rootDir, wakeCount: wakeCount}
}

func mustCreateTag(t testing.TB, server *testServer, rawURI string) string {
	t.Helper()
	arguments := validArguments()
	arguments["uri"] = rawURI
	result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
	if err != nil {
		t.Fatalf("tag_create: unexpected error: %v", err)
	}
	text := mustResultText(t, result)
	if result.IsError {
		t.Fatalf("tag_create: unexpected error result: %s", text)
	}
	return text
}

func mustResultText(t testing.TB, result *mcp.CallToolResult) string {
	t.Helper()
	if len(result.Content) != 1 {
		t.Fatalf("expected one content item, got %d", len(result.Content))
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected text content, got %T", result.Content[0])
	}
	return text.Text
}

func mustToolError(t testing.TB, result *mcp.CallToolResult) toolError {
	t.Helper()
	var toolErr toolError
	if err := json.Unmarshal([]byte(mustResultText(t, result)), &toolErr); err != nil {
		t.Fatalf("decoding the error result: unexpected error: %v", err)
	}
	return toolErr
}

func mustParseTag(t testing.TB, content string) *model.Tag {
	t.Helper()
	tag, err := model.ParseTag(content)
	if err != nil {
		t.Fatalf("model.ParseTag: unexpected error: %v", err)
	}
	return tag
}

func mustParseRelationType(t testing.TB, content string) *model.RelationType {
	t.Helper()
	relation, err := model.ParseRelationType(content)
	if err != nil {
		t.Fatalf("model.ParseRelationType: unexpected error: %v", err)
	}
	return relation
}

func mustReadText(t testing.TB, server *testServer, rawURI string) string {
	t.Helper()
	result, err := server.session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: rawURI})
	if err != nil {
		t.Fatalf("reading %s: unexpected error: %v", rawURI, err)
	}
	if len(result.Contents) != 1 {
		t.Fatalf("reading %s: expected one content item, got %d", rawURI, len(result.Contents))
	}
	return result.Contents[0].Text
}

func mustReadTagList(t testing.TB, server *testServer) string {
	t.Helper()
	return mustReadText(t, server, "scio://tags")
}

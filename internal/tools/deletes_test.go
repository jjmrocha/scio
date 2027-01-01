package tools_test

import (
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/model"
)

func TestDelete(t *testing.T) {
	for _, tc := range deleteCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("deletes the entity", func(t *testing.T) {
				// given
				server := mustDeleteServer(t, tc)
				before := server.wakeCount.Load()
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: deleteArguments(tc.upper, 1)})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.JSONEq(t, `{"uri":"`+tc.address+`","deleted":true,"action":"deleted"}`, mustResultText(t, result))
				assert.Equal(t, before+1, server.wakeCount.Load())
				_, err = server.session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: tc.address})
				assert.Error(t, err)
				assert.NotContains(t, mustReadText(t, server, tc.collection), `"`+tc.address+`"`)
			})

			t.Run("second delete does not find it", func(t *testing.T) {
				// given
				server := mustDeleteServer(t, tc)
				mustCallTool(t, server, tc.tool, deleteArguments(tc.address, 1))
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: deleteArguments(tc.address, 1)})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Equal(t, "NOT_FOUND", mustToolError(t, result).ErrorCode)
			})

			t.Run("address can be used again", func(t *testing.T) {
				// given
				server := mustDeleteServer(t, tc)
				mustCallTool(t, server, tc.tool, deleteArguments(tc.address, 1))
				// when
				created := mustCallTool(t, server, tc.createTool, tc.create)
				// then
				assert.Equal(t, created, mustReadText(t, server, tc.address))
			})

			t.Run("failure changes nothing", func(t *testing.T) {
				tests := []struct {
					name            string
					arguments       map[string]any
					expectedCode    string
					expectedDetails map[string]any
				}{
					{
						name: "address of another entity type", arguments: deleteArguments("scio://contexts/shop", 1), expectedCode: "INVALID_URI_FORMAT",
						expectedDetails: map[string]any{"uri": "scio://contexts/shop", "expected_pattern": tc.pattern},
					},
					{
						name: "unknown address", arguments: deleteArguments(tc.address+"-2", 1), expectedCode: "NOT_FOUND",
						expectedDetails: map[string]any{"entity_type": tc.entityType, "uri": tc.address + "-2"},
					},
					{
						name: "other version", arguments: deleteArguments(tc.address, 2), expectedCode: "VERSION_CONFLICT",
						expectedDetails: map[string]any{"expected_version": float64(2), "current_version": float64(1), "entity_uri": tc.address},
					},
				}

				for _, failure := range tests {
					t.Run(failure.name, func(t *testing.T) {
						// given
						server := mustDeleteServer(t, tc)
						before := server.wakeCount.Load()
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: failure.arguments})
						// then
						require.NoError(t, err)
						assert.True(t, result.IsError)
						toolErr := mustToolError(t, result)
						assert.Equal(t, failure.expectedCode, toolErr.ErrorCode)
						assert.Equal(t, failure.expectedDetails, toolErr.Details)
						assert.Contains(t, mustReadText(t, server, tc.collection), `"`+tc.address+`"`)
						assert.Equal(t, before, server.wakeCount.Load())
					})
				}
			})

			t.Run("version is required", func(t *testing.T) {
				// given
				server := mustDeleteServer(t, tc)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: map[string]any{"uri": tc.address}})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Contains(t, mustResultText(t, result), `missing properties: ["expected_version"]`)
			})

			t.Run("newer schema", func(t *testing.T) {
				// given
				idx := mustIndex(t)
				server := mustServer(t, idx)
				mustAddTagFiles(t, idx, server, map[string]string{tc.address: "---\nentity: " + tc.entityType + "\nschema: 2\nversion: 1\n---\n"})
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: deleteArguments(tc.address, 1)})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Equal(t, "SCHEMA_UNSUPPORTED", mustToolError(t, result).ErrorCode)
			})
		})
	}

	t.Run("tag in use, until it is removed from each entity", func(t *testing.T) {
		// given
		server := mustTagSearchServer(t)
		before := server.wakeCount.Load()
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_delete", Arguments: deleteArguments("scio://tags/critical", 1)})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		toolErr := mustToolError(t, result)
		assert.Equal(t, "TAG_IN_USE", toolErr.ErrorCode)
		assert.Equal(t, map[string]any{
			"tag_uri": "scio://tags/critical", "reference_count": float64(2), "example_references": []any{"scio://contexts/shop", discountURI},
		}, toolErr.Details)
		assert.Equal(t, before, server.wakeCount.Load())
		mustCallTool(t, server, "context_remove_tag", map[string]any{"uri": "scio://contexts/shop", "tag": "scio://tags/critical", "expected_version": 3})
		mustCallTool(t, server, "concept_remove_tag", map[string]any{"uri": discountURI, "tag": "scio://tags/critical", "expected_version": 2})
		mustCallTool(t, server, "tag_delete", deleteArguments("scio://tags/critical", 1))
	})

	t.Run("relation type in use", func(t *testing.T) {
		// given
		server := mustRelationSearchServer(t)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "relation_delete", Arguments: deleteArguments(implementsURI, 1)})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		toolErr := mustToolError(t, result)
		assert.Equal(t, "RELATION_IN_USE", toolErr.ErrorCode)
		assert.Equal(t, map[string]any{
			"relation_uri": implementsURI, "reference_count": float64(3),
			"example_references": []any{"scio://contexts/shop", "scio://contexts/shop/domains/pricing", discountURI},
		}, toolErr.Details)
	})

	t.Run("no entity gets a tag that is deleted at the same time", func(t *testing.T) {
		// given
		const count = 8
		server := mustServer(t, mustIndex(t))
		mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		address := func(i int) string { return fmt.Sprintf("scio://tags/tag-%d", i) }
		for i := range count {
			mustCallTool(t, server, "tag_create", map[string]any{"uri": address(i), "description": "A tag.", "allowed-entities": []string{}})
		}
		call := func(tool string, arguments map[string]any, done chan<- bool) {
			result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
			done <- err == nil && !result.IsError
		}
		added := make([]chan bool, count)
		deleted := make([]chan bool, count)
		// when
		for i := range count {
			added[i], deleted[i] = make(chan bool, 1), make(chan bool, 1)
			go call("context_add_tag", tagArguments("scio://contexts/shop", map[string]any{"tag": address(i)}), added[i])
			go call("tag_delete", deleteArguments(address(i), 1), deleted[i])
		}
		// then
		var expected []string
		for i := range count {
			wasAdded, wasDeleted := <-added[i], <-deleted[i]
			assert.NotEqual(t, wasAdded, wasDeleted, address(i))
			if wasAdded {
				expected = append(expected, address(i))
			}
		}
		shop, err := model.ParseContext(mustReadText(t, server, "scio://contexts/shop"))
		require.NoError(t, err)
		assert.ElementsMatch(t, expected, shop.Tags)
	})
}

type deleteCase struct {
	name       string
	entityType string
	tool       string
	address    string
	upper      string
	pattern    string
	collection string
	createTool string
	create     map[string]any
}

func deleteCases() []deleteCase {
	tag := func(address string) map[string]any {
		return map[string]any{"uri": address, "description": "A tag.", "allowed-entities": []string{}}
	}

	return []deleteCase{
		{
			name: "global tag", entityType: "tag", tool: "tag_delete", address: "scio://tags/old", upper: "scio://tags/OLD",
			pattern: tagPattern, collection: "scio://tags", createTool: "tag_create", create: tag("scio://tags/old"),
		},
		{
			name: "tag of a context", entityType: "tag", tool: "tag_delete", address: "scio://contexts/shop/tags/old", upper: "scio://contexts/SHOP/tags/old",
			pattern: tagPattern, collection: "scio://contexts/shop/tags", createTool: "tag_create", create: tag("scio://contexts/shop/tags/old"),
		},
		{
			name: "global relation type", entityType: "relation", tool: "relation_delete", address: "scio://relations/old", upper: "scio://relations/OLD",
			pattern: relationPattern, collection: "scio://relations", createTool: "relation_create", create: relationArguments("scio://relations/old"),
		},
		{
			name: "relation type of a context", entityType: "relation", tool: "relation_delete", address: "scio://contexts/shop/relations/old", upper: "scio://contexts/SHOP/relations/old",
			pattern: relationPattern, collection: "scio://contexts/shop/relations", createTool: "relation_create", create: relationArguments("scio://contexts/shop/relations/old"),
		},
	}
}

func deleteArguments(address string, version int) map[string]any {
	return map[string]any{"uri": address, "expected_version": version}
}

func mustDeleteServer(t testing.TB, tc deleteCase) *testServer {
	t.Helper()
	server := mustServer(t, mustIndex(t))
	mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
	mustCallTool(t, server, tc.createTool, tc.create)
	return server
}

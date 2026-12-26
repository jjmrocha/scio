package tools_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindByName(t *testing.T) {
	const scopePattern = `^scio://contexts/[a-z0-9][a-z0-9-]*(/domains/[a-z0-9][a-z0-9-]*)?$`

	const shopItem = `{"entity":"context","uri":"scio://contexts/shop","name":"Shop & Rules"}`
	const domainItem = `{"entity":"domain","uri":"scio://contexts/shop/domains/pricing","name":"Pricing Rules"}`
	const bankItem = `{"entity":"context","uri":"scio://contexts/bank","name":"Bank Rules"}`

	t.Run("returns the matches as JSON", func(t *testing.T) {
		tests := []struct {
			name      string
			arguments map[string]any
			expected  string
		}{
			{name: "everywhere", arguments: map[string]any{"query": "bank"}, expected: `[` + bankItem + `]`},
			{name: "spaces around the query", arguments: map[string]any{"query": " \tbank\n"}, expected: `[` + bankItem + `]`},
			{name: "null options", arguments: map[string]any{"query": "bank", "limit": nil, "uri": nil}, expected: `[` + bankItem + `]`},
			{name: "inside a context, uppercase address", arguments: map[string]any{"query": "shop &", "uri": "scio://contexts/SHOP"}, expected: `[` + shopItem + `]`},
			{name: "inside a domain", arguments: map[string]any{"query": "rules", "uri": "scio://contexts/shop/domains/pricing"}, expected: `[` + domainItem + `]`},
			{name: "no match gives an empty list", arguments: map[string]any{"query": "xyz"}, expected: `[]`},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustSearchServer(t)
				before := server.wakeCount.Load()
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_name", Arguments: tc.arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.JSONEq(t, tc.expected, mustResultText(t, result))
				assert.Equal(t, before, server.wakeCount.Load())
			})
		}
	})

	t.Run("limits the number of results", func(t *testing.T) {
		tests := []struct {
			name      string
			arguments map[string]any
			expected  int
		}{
			{name: "default", arguments: map[string]any{"query": "store"}, expected: 10},
			{name: "one", arguments: map[string]any{"query": "store", "limit": 1}, expected: 1},
			{name: "more than there are", arguments: map[string]any{"query": "store", "limit": 100}, expected: 12},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				for i := range 12 {
					mustCallTool(t, server, "context_create", entityArguments(fmt.Sprintf("scio://contexts/store-%d", i), "Store"))
				}
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_name", Arguments: tc.arguments})
				// then
				require.NoError(t, err)
				var items []map[string]string
				require.NoError(t, json.Unmarshal([]byte(mustResultText(t, result)), &items))
				assert.Len(t, items, tc.expected)
			})
		}
	})

	t.Run("finds an entity by its new name right after a rename", func(t *testing.T) {
		// given
		server := mustSearchServer(t)
		mustCallTool(t, server, "context_update", map[string]any{"uri": "scio://contexts/bank", "name": "Treasury", "expected_version": 1})
		arguments := map[string]any{"query": "treasury"}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_name", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.JSONEq(t, `[{"entity":"context","uri":"scio://contexts/bank","name":"Treasury"}]`, mustResultText(t, result))
	})

	t.Run("accepts a query of 32 multi-byte characters", func(t *testing.T) {
		// given
		server := mustSearchServer(t)
		arguments := map[string]any{"query": strings.Repeat("é", 32)}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_name", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.JSONEq(t, `[]`, mustResultText(t, result))
	})

	t.Run("bad input", func(t *testing.T) {
		tests := []struct {
			name            string
			arguments       map[string]any
			expectedCode    string
			expectedDetails map[string]any
		}{
			{
				name: "blank query", arguments: map[string]any{"query": " \t"}, expectedCode: "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "query", "value": " \t", "constraint": "must not be blank"},
			},
			{
				name: "query of 33 characters", arguments: map[string]any{"query": strings.Repeat("a", 33)}, expectedCode: "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "query", "value": float64(33), "constraint": "must be at most 32 characters"},
			},
			{
				name: "limit of zero", arguments: map[string]any{"query": "rules", "limit": 0}, expectedCode: "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "limit", "value": float64(0), "constraint": "must be at least 1"},
			},
			{
				name: "concept address", arguments: map[string]any{"query": "rules", "uri": discountURI}, expectedCode: "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": discountURI, "expected_pattern": scopePattern},
			},
			{
				name: "empty address", arguments: map[string]any{"query": "rules", "uri": ""}, expectedCode: "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "", "expected_pattern": scopePattern},
			},
			{
				name: "unknown context", arguments: map[string]any{"query": "rules", "uri": "scio://contexts/other"}, expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{"entity_type": "context", "uri": "scio://contexts/other"},
			},
			{
				name: "unknown domain", arguments: map[string]any{"query": "rules", "uri": "scio://contexts/shop/domains/other"}, expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{"entity_type": "domain", "uri": "scio://contexts/shop/domains/other"},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustSearchServer(t)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_name", Arguments: tc.arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, tc.expectedCode, toolErr.ErrorCode)
				assert.Equal(t, tc.expectedDetails, toolErr.Details)
			})
		}
	})

	t.Run("missing query", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_name", Arguments: map[string]any{}})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), `missing properties: ["query"]`)
	})
}

func mustSearchServer(t testing.TB) *testServer {
	t.Helper()
	server := mustServer(t, mustIndex(t))
	mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop & Rules"))
	mustCallTool(t, server, "domain_create", entityArguments("scio://contexts/shop/domains/pricing", "Pricing Rules"))
	mustCallTool(t, server, "context_create", entityArguments("scio://contexts/bank", "Bank Rules"))
	return server
}

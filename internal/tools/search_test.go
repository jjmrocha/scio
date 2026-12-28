package tools_test

import (
	"encoding/json"
	"fmt"
	"maps"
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

func TestFindByTag(t *testing.T) {
	const tagPattern = `^scio://(contexts/[a-z0-9][a-z0-9-]*/)?tags/[a-z0-9][a-z0-9-]*$`
	const scopePattern = `^scio://contexts/[a-z0-9][a-z0-9-]*(/domains/[a-z0-9][a-z0-9-]*)?$`

	const shopItem = `{"entity":"context","uri":"scio://contexts/shop","name":"Shop","matched_tags":["scio://tags/critical"]}`
	const shopBothItem = `{"entity":"context","uri":"scio://contexts/shop","name":"Shop","matched_tags":["scio://tags/critical","scio://tags/rule"]}`
	const discountItem = `{"entity":"concept","uri":"scio://contexts/shop/domains/pricing/concepts/discount","name":"Discount","matched_tags":["scio://tags/critical"]}`

	t.Run("returns the matches as JSON", func(t *testing.T) {
		tests := []struct {
			name      string
			arguments map[string]any
			expected  string
		}{
			{name: "any tag", arguments: map[string]any{"tags": []string{"scio://tags/critical", "scio://tags/rule"}}, expected: `[` + shopBothItem + `,` + discountItem + `]`},
			{name: "null options", arguments: map[string]any{"tags": []string{"scio://tags/critical"}, "match_all": nil, "uri": nil}, expected: `[` + shopItem + `,` + discountItem + `]`},
			{name: "every tag", arguments: map[string]any{"tags": []string{"scio://tags/critical", "scio://tags/rule"}, "match_all": true}, expected: `[` + shopBothItem + `]`},
			{name: "inside a domain, uppercase addresses", arguments: map[string]any{"tags": []string{"scio://tags/CRITICAL"}, "uri": "scio://contexts/shop/domains/PRICING"}, expected: `[` + discountItem + `]`},
			{name: "no match gives an empty list", arguments: map[string]any{"tags": []string{"scio://tags/unused"}}, expected: `[]`},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustTagSearchServer(t)
				before := server.wakeCount.Load()
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_tag", Arguments: tc.arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.JSONEq(t, tc.expected, mustResultText(t, result))
				assert.Equal(t, before, server.wakeCount.Load())
			})
		}
	})

	t.Run("forgets a removed tag", func(t *testing.T) {
		// given
		server := mustTagSearchServer(t)
		mustCallTool(t, server, "context_remove_tag", map[string]any{"uri": "scio://contexts/shop", "tag": "scio://tags/critical", "expected_version": 3})
		arguments := map[string]any{"tags": []string{"scio://tags/critical"}}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_tag", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.JSONEq(t, `[`+discountItem+`]`, mustResultText(t, result))
	})

	t.Run("still finds an entity after another change", func(t *testing.T) {
		tests := []struct {
			name       string
			uri        string
			entityType string
			tool       string
			arguments  map[string]any
		}{
			{name: "context update", uri: "scio://contexts/shop", entityType: "context", tool: "context_update", arguments: map[string]any{"description": "New."}},
			{name: "domain update", uri: "scio://contexts/shop/domains/pricing", entityType: "domain", tool: "domain_update", arguments: map[string]any{"description": "New."}},
			{name: "concept update", uri: discountURI, entityType: "concept", tool: "concept_update", arguments: map[string]any{"description": "New."}},
			{name: "added source", uri: discountURI, entityType: "concept", tool: "concept_add_source", arguments: map[string]any{"type": "url", "href": "https://example.com/discounts"}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustTagSearchServer(t)
				mustCallTool(t, server, tc.entityType+"_add_tag", map[string]any{"uri": tc.uri, "tag": "scio://tags/unused"})
				versions := map[string]int{"context": 4, "domain": 2, "concept": 3}
				arguments := map[string]any{"uri": tc.uri, "expected_version": versions[tc.entityType]}
				maps.Copy(arguments, tc.arguments)
				mustCallTool(t, server, tc.tool, arguments)
				search := map[string]any{"tags": []string{"scio://tags/unused"}}
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_tag", Arguments: search})
				// then
				require.NoError(t, err)
				var items []struct{ URI string }
				require.NoError(t, json.Unmarshal([]byte(mustResultText(t, result)), &items))
				require.Len(t, items, 1)
				assert.Equal(t, tc.uri, items[0].URI)
			})
		}
	})

	t.Run("bad input", func(t *testing.T) {
		tests := []struct {
			name            string
			arguments       map[string]any
			expectedCode    string
			expectedDetails map[string]any
		}{
			{
				name: "no tags", arguments: map[string]any{"tags": []string{}}, expectedCode: "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "tags", "value": []any{}, "constraint": "must have at least one tag"},
			},
			{
				name: "second tag is not a tag address", arguments: map[string]any{"tags": []string{"scio://tags/critical", "critical"}}, expectedCode: "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "critical", "expected_pattern": tagPattern},
			},
			{
				name: "concept as area", arguments: map[string]any{"tags": []string{"scio://tags/critical"}, "uri": discountURI}, expectedCode: "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": discountURI, "expected_pattern": scopePattern},
			},
			{
				name: "unknown tag", arguments: map[string]any{"tags": []string{"scio://tags/critical", "scio://tags/other"}}, expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{"entity_type": "tag", "uri": "scio://tags/other"},
			},
			{
				name: "unknown domain", arguments: map[string]any{"tags": []string{"scio://tags/critical"}, "uri": "scio://contexts/shop/domains/other"}, expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{"entity_type": "domain", "uri": "scio://contexts/shop/domains/other"},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustTagSearchServer(t)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_tag", Arguments: tc.arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, tc.expectedCode, toolErr.ErrorCode)
				assert.Equal(t, tc.expectedDetails, toolErr.Details)
			})
		}
	})

	t.Run("missing tags", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_tag", Arguments: map[string]any{}})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), `missing properties: ["tags"]`)
	})
}

func TestFindByRelation(t *testing.T) {
	const pricingURI = "scio://contexts/shop/domains/pricing"
	const scopePattern = `^scio://contexts/[a-z0-9][a-z0-9-]*(/domains/[a-z0-9][a-z0-9-]*)?$`

	const shopItem = `{"entity":"context","uri":"scio://contexts/shop","name":"Shop"}`
	const pricingItem = `{"entity":"domain","uri":"scio://contexts/shop/domains/pricing","name":"Pricing"}`
	const discountItem = `{"entity":"concept","uri":"scio://contexts/shop/domains/pricing/concepts/discount","name":"Discount"}`

	t.Run("returns the matches as JSON", func(t *testing.T) {
		tests := []struct {
			name      string
			arguments map[string]any
			expected  string
		}{
			{name: "everywhere, null area", arguments: map[string]any{"uri": nil}, expected: `[` + shopItem + `,` + pricingItem + `,` + discountItem + `]`},
			{
				name:      "inside a domain, uppercase addresses",
				arguments: map[string]any{"relation": "scio://relations/IMPLEMENTS", "target": "scio://contexts/PAYMENTS", "uri": "scio://contexts/shop/domains/PRICING"},
				expected:  `[` + pricingItem + `,` + discountItem + `]`,
			},
			{name: "no match gives an empty list", arguments: map[string]any{"target": pricingURI}, expected: `[]`},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustRelationSearchServer(t)
				before := server.wakeCount.Load()
				arguments := relationSearchArguments(tc.arguments)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_relation", Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.JSONEq(t, tc.expected, mustResultText(t, result))
				assert.Equal(t, before, server.wakeCount.Load())
			})
		}
	})

	t.Run("follows later changes of an entity", func(t *testing.T) {
		all := `[` + shopItem + `,` + pricingItem + `,` + discountItem + `]`

		tests := []struct {
			name      string
			tool      string
			arguments map[string]any
			expected  string
		}{
			{name: "context update", tool: "context_update", arguments: map[string]any{"uri": "scio://contexts/shop", "description": "New.", "expected_version": 4}, expected: all},
			{name: "domain update", tool: "domain_update", arguments: map[string]any{"uri": pricingURI, "description": "New.", "expected_version": 2}, expected: all},
			{name: "concept update", tool: "concept_update", arguments: map[string]any{"uri": discountURI, "description": "New.", "expected_version": 3}, expected: all},
			{name: "added source", tool: "concept_add_source", arguments: map[string]any{"uri": discountURI, "type": "url", "href": "https://example.com/discounts"}, expected: all},
			{name: "added tag", tool: "domain_add_tag", arguments: map[string]any{"uri": pricingURI, "tag": "scio://tags/unused"}, expected: all},
			{
				name: "removed relation", tool: "domain_remove_relation",
				arguments: map[string]any{"uri": pricingURI, "relation": implementsURI, "target": paymentsURI, "expected_version": 2},
				expected:  `[` + shopItem + `,` + discountItem + `]`,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustRelationSearchServer(t)
				mustCallTool(t, server, tc.tool, tc.arguments)
				arguments := relationSearchArguments(nil)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_relation", Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.JSONEq(t, tc.expected, mustResultText(t, result))
			})
		}
	})

	t.Run("bad input", func(t *testing.T) {
		tests := []struct {
			name            string
			arguments       map[string]any
			expectedCode    string
			expectedDetails map[string]any
		}{
			{
				name: "tag as relation type", arguments: map[string]any{"relation": "scio://tags/critical"}, expectedCode: "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://tags/critical", "expected_pattern": relationPattern},
			},
			{
				name: "tag as target", arguments: map[string]any{"target": "scio://tags/critical"}, expectedCode: "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://tags/critical", "expected_pattern": targetPattern},
			},
			{
				name: "concept as area", arguments: map[string]any{"uri": discountURI}, expectedCode: "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": discountURI, "expected_pattern": scopePattern},
			},
			{
				name: "unknown relation type", arguments: map[string]any{"relation": "scio://relations/other"}, expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{"entity_type": "relation", "uri": "scio://relations/other"},
			},
			{
				name: "unknown target", arguments: map[string]any{"target": discountURI + "-2"}, expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{"entity_type": "concept", "uri": discountURI + "-2"},
			},
			{
				name: "unknown area", arguments: map[string]any{"uri": "scio://contexts/other"}, expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{"entity_type": "context", "uri": "scio://contexts/other"},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustRelationSearchServer(t)
				arguments := relationSearchArguments(tc.arguments)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "find_by_relation", Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, tc.expectedCode, toolErr.ErrorCode)
				assert.Equal(t, tc.expectedDetails, toolErr.Details)
			})
		}
	})
}

func relationSearchArguments(changes map[string]any) map[string]any {
	arguments := map[string]any{"relation": implementsURI, "target": paymentsURI}
	maps.Copy(arguments, changes)
	return arguments
}

func mustRelationSearchServer(t testing.TB) *testServer {
	t.Helper()
	server := mustTagSearchServer(t)
	mustCallTool(t, server, "context_create", entityArguments(paymentsURI, "Payments"))
	relation := relationArguments(implementsURI)
	relation["allowed-source-entities"] = []string{}
	relation["allowed-target-entities"] = []string{}
	mustCallTool(t, server, "relation_create", relation)
	for tool, address := range map[string]string{
		"context_add_relation": "scio://contexts/shop",
		"domain_add_relation":  "scio://contexts/shop/domains/pricing",
		"concept_add_relation": discountURI,
	} {
		mustCallTool(t, server, tool, relationLinkArguments(address, nil))
	}
	return server
}

func mustTagSearchServer(t testing.TB) *testServer {
	t.Helper()
	server := mustServer(t, mustIndex(t))
	for _, tag := range []string{"scio://tags/critical", "scio://tags/rule", "scio://tags/unused"} {
		mustCallTool(t, server, "tag_create", map[string]any{"uri": tag, "description": "A tag.", "allowed-entities": []string{}})
	}
	mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
	mustCallTool(t, server, "domain_create", entityArguments("scio://contexts/shop/domains/pricing", "Pricing"))
	mustCallTool(t, server, "concept_create", entityArguments(discountURI, "Discount"))
	mustCallTool(t, server, "context_add_tag", map[string]any{"uri": "scio://contexts/shop", "tag": "scio://tags/critical"})
	mustCallTool(t, server, "context_add_tag", map[string]any{"uri": "scio://contexts/shop", "tag": "scio://tags/rule"})
	mustCallTool(t, server, "concept_add_tag", map[string]any{"uri": discountURI, "tag": "scio://tags/critical"})
	return server
}

func mustSearchServer(t testing.TB) *testServer {
	t.Helper()
	server := mustServer(t, mustIndex(t))
	mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop & Rules"))
	mustCallTool(t, server, "domain_create", entityArguments("scio://contexts/shop/domains/pricing", "Pricing Rules"))
	mustCallTool(t, server, "context_create", entityArguments("scio://contexts/bank", "Bank Rules"))
	return server
}

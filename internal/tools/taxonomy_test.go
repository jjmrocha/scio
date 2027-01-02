package tools_test

import (
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/outputs"
)

const ruleURI = "scio://tags/rule"

func TestTagCreateBroader(t *testing.T) {
	t.Run("links the new tag and each tag above it", func(t *testing.T) {
		const shopRule, shopPricing = "scio://contexts/shop/tags/rule", "scio://contexts/shop/tags/pricing"

		tests := []struct {
			name     string
			address  string
			broader  []string
			expected []string
		}{
			{name: "no list", address: "scio://tags/pricing"},
			{name: "one tag", address: "scio://tags/pricing", broader: []string{ruleURI}, expected: []string{ruleURI}},
			{name: "two tags, one in uppercase", address: "scio://tags/pricing", broader: []string{"scio://tags/policy", "scio://tags/RULE"}, expected: []string{"scio://tags/policy", ruleURI}},
			{name: "global tag and tag of the same context", address: shopPricing, broader: []string{ruleURI, shopRule}, expected: []string{ruleURI, shopRule}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				files := taxonomyFiles()
				server := mustTaxonomyServer(t, files)
				arguments := validArguments()
				arguments["uri"] = tc.address
				arguments["broader"] = tc.broader
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				created := mustParseTag(t, mustResultText(t, result))
				assert.ElementsMatch(t, tc.expected, created.Broader)
				assert.Equal(t, 1, created.Version)
				assert.Equal(t, mustResultText(t, result), mustReadText(t, server, tc.address))
				assert.Equal(t, int32(1), server.wakeCount.Load())
				for _, address := range tc.expected {
					expected := updatedFile(t, mustReplace(t, files[address], "    - scio://tags/present\n---", "    - scio://tags/present\n    - "+tc.address+"\n\n---"))
					assert.Equal(t, expected, mustReadText(t, server, address))
					delete(files, address)
				}
				for address, content := range files {
					assert.Equal(t, content, mustReadText(t, server, address))
				}
			})
		}
	})

	t.Run("link that is already in the file above is not repeated", func(t *testing.T) {
		// given
		server := mustTaxonomyServer(t, taxonomyFiles())
		arguments := validArguments()
		arguments["uri"] = "scio://tags/present"
		arguments["broader"] = []string{ruleURI}
		// when
		mustCallTool(t, server, "tag_create", arguments)
		// then
		assert.Equal(t, []string{"scio://tags/present"}, mustParseTag(t, mustReadText(t, server, ruleURI)).Narrower)
	})

	t.Run("reports every wrong tag and changes nothing", func(t *testing.T) {
		tests := []struct {
			name     string
			address  string
			broader  []string
			expected []any
		}{
			{
				name: "global tag", address: "scio://tags/pricing",
				broader: []string{ruleURI, "rule", "scio://relations/implements", "scio://tags/unknown", "scio://contexts/shop/tags/rule", "scio://tags/Pricing", "scio://tags/newer", "scio://tags/Rule"},
				expected: []any{
					failedItem("broader", "rule", `"rule" is not a valid address: it must match `+tagPattern),
					failedItem("broader", "scio://relations/implements", `"scio://relations/implements" is not a valid address: it must match `+tagPattern),
					failedItem("broader", "scio://tags/unknown", "the tag scio://tags/unknown does not exist"),
					failedItem("broader", "scio://contexts/shop/tags/rule", "scio://contexts/shop/tags/rule belongs to a context, but scio://tags/pricing is global"),
					failedItem("broader", "scio://tags/Pricing", "invalid broader: must not be the tag itself"),
					failedItem("broader", "scio://tags/newer", "the file has schema 2, but the server supports only schema 1"),
					failedItem("broader", "scio://tags/Rule", "the list has this tag more than once"),
				},
			},
			{
				name: "tag of a context", address: "scio://contexts/shop/tags/pricing", broader: []string{ruleURI, "scio://contexts/bank/tags/rule"},
				expected: []any{
					failedItem("broader", "scio://contexts/bank/tags/rule", "scio://contexts/bank/tags/rule belongs to another context than scio://contexts/shop/tags/pricing"),
				},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				files := taxonomyFiles()
				server := mustTaxonomyServer(t, files)
				arguments := validArguments()
				arguments["uri"] = tc.address
				arguments["broader"] = tc.broader
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, outputs.ErrBatchValidationFailed, toolErr.ErrorCode)
				assert.Equal(t, map[string]any{"entity_uri": tc.address, "failed_items": tc.expected}, toolErr.Details)
				assert.Equal(t, int32(0), server.wakeCount.Load())
				_, err = server.session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: tc.address})
				assert.Error(t, err)
				for address, content := range files {
					assert.Equal(t, content, mustReadText(t, server, address))
				}
			})
		}
	})

	t.Run("address and context are checked before the list", func(t *testing.T) {
		for address, expected := range map[string]string{ruleURI: "ALREADY_EXISTS", "scio://contexts/unknown/tags/pricing": "PARENT_NOT_FOUND"} {
			t.Run(expected, func(t *testing.T) {
				// given
				server := mustTaxonomyServer(t, taxonomyFiles())
				arguments := validArguments()
				arguments["uri"] = address
				arguments["broader"] = []string{"scio://tags/unknown"}
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Equal(t, expected, mustToolError(t, result).ErrorCode)
			})
		}
	})

	t.Run("broken file above gives a plain message", func(t *testing.T) {
		// given
		files := taxonomyFiles()
		files[ruleURI] = "just text\n"
		server := mustTaxonomyServer(t, files)
		arguments := validArguments()
		arguments["broader"] = []string{"scio://tags/unknown", ruleURI}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), "failed to parse tag file")
		assert.NotContains(t, mustResultText(t, result), outputs.ErrBatchValidationFailed)
	})

	t.Run("no link is lost when tags are created at the same time", func(t *testing.T) {
		// given
		const count = 8
		server := mustTaxonomyServer(t, taxonomyFiles())
		expected := []string{"scio://tags/present"}
		done := make(chan string, count)
		// when
		for i := range count {
			arguments := validArguments()
			arguments["uri"] = fmt.Sprintf("scio://tags/below-%d", i)
			arguments["broader"] = []string{ruleURI}
			expected = append(expected, fmt.Sprintf("scio://tags/below-%d", i))
			go sendOutcome(t, server, "tag_create", arguments, done)
		}
		// then
		for range count {
			assert.Empty(t, <-done)
		}
		rule := mustParseTag(t, mustReadText(t, server, ruleURI))
		assert.ElementsMatch(t, expected, rule.Narrower)
		assert.Equal(t, 4+count, rule.Version)
	})
}

// taxonomyFiles has tags at version 4 that already have one tag below them, and the contexts shop and bank.
func taxonomyFiles() map[string]string {
	files := map[string]string{
		"scio://contexts/shop": updateHeader("context", "scio://contexts/shop", "name: Shop\n") + "---\nShop.\n",
		"scio://contexts/bank": updateHeader("context", "scio://contexts/bank", "name: Bank\n") + "---\nBank.\n",
		"scio://tags/newer":    "---\nentity: tag\nschema: 2\nuri: scio://tags/newer\nversion: 4\n---\n",
	}
	for _, address := range []string{ruleURI, "scio://tags/policy", "scio://contexts/shop/tags/rule", "scio://contexts/bank/tags/rule"} {
		files[address] = updateHeader("tag", address, "") +
			"allowed-entities:\n    - concept\nbroader:\n    - scio://tags/top\nnarrower:\n    - scio://tags/present\n---\nThe text.\n"
	}
	return files
}

func mustTaxonomyServer(t testing.TB, files map[string]string) *testServer {
	t.Helper()
	idx := mustIndex(t)
	server := mustServer(t, idx)
	mustAddTagFiles(t, idx, server, files)
	return server
}

package tools_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/outbox"
	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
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

func TestConceptDelete(t *testing.T) {
	toPolicy := model.RelationRef{Type: implementsURI, Target: policyURI}
	openToPolicy := model.RelationRef{Type: "scio://relations/open", Target: "scio://contexts/payments/domains/rules/concepts/POLICY"}
	toPayments := model.RelationRef{Type: "scio://relations/open", Target: paymentsURI}

	t.Run("removes the concept and the relations to it", func(t *testing.T) {
		// given
		files := map[string]string{policyURI: policyFile(1)}
		for _, tc := range tagCases() {
			files[tc.address] = tc.relationFile(t, toPolicy, toPayments, openToPolicy)
		}
		server := mustPolicyServer(t, files)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_delete", Arguments: deleteArguments(strings.Replace(policyURI, "policy", "Policy", 1), 3)})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.JSONEq(t, `{"uri":"`+policyURI+`","deleted":true,"action":"deleted","updated_entities":["scio://contexts/shop","scio://contexts/shop/domains/pricing","`+discountURI+`"]}`, mustResultText(t, result))
		assert.Equal(t, int32(1), server.wakeCount.Load())
		for _, tc := range tagCases() {
			assert.Equal(t, updatedFile(t, tc.relationFile(t, toPayments)), mustReadText(t, server, tc.address))
		}
		_, err = server.session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: policyURI})
		assert.Error(t, err)
		found := mustCallTool(t, server, "find_by_relation", map[string]any{"relation": "scio://relations/open", "target": paymentsURI})
		for _, tc := range tagCases() {
			assert.Contains(t, found, `"`+tc.address+`"`)
		}
	})

	t.Run("concept that only points to itself", func(t *testing.T) {
		// given
		server := mustPolicyServer(t, map[string]string{
			policyURI: mustReplace(t, policyFile(1), "version: 3\n", "version: 3\nrelations:\n    - type: "+implementsURI+"\n      target: "+policyURI+"\n"),
		})
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_delete", Arguments: deleteArguments(policyURI, 3)})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.JSONEq(t, `{"uri":"`+policyURI+`","deleted":true,"action":"deleted","updated_entities":[]}`, mustResultText(t, result))
	})

	t.Run("failure changes nothing", func(t *testing.T) {
		tests := []struct {
			name            string
			schema          int
			arguments       map[string]any
			expectedCode    string
			expectedDetails map[string]any
		}{
			{
				name: "domain address", schema: 1, arguments: deleteArguments("scio://contexts/shop/domains/pricing", 3), expectedCode: "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://contexts/shop/domains/pricing", "expected_pattern": conceptPattern},
			},
			{
				name: "unknown concept", schema: 1, arguments: deleteArguments(policyURI+"-2", 3), expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{"entity_type": "concept", "uri": policyURI + "-2"},
			},
			{
				name: "other version", schema: 1, arguments: deleteArguments(policyURI, 2), expectedCode: "VERSION_CONFLICT",
				expectedDetails: map[string]any{"expected_version": float64(2), "current_version": float64(3), "entity_uri": policyURI},
			},
			{
				name: "newer schema", schema: 2, arguments: deleteArguments(policyURI, 3), expectedCode: "SCHEMA_UNSUPPORTED",
				expectedDetails: map[string]any{"schema": float64(2), "supported_versions": []any{float64(1)}},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				shop := tagCases()[0].relationFile(t, toPolicy)
				server := mustPolicyServer(t, map[string]string{policyURI: policyFile(tc.schema), "scio://contexts/shop": shop})
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_delete", Arguments: tc.arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, tc.expectedCode, toolErr.ErrorCode)
				assert.Equal(t, tc.expectedDetails, toolErr.Details)
				assert.Equal(t, policyFile(tc.schema), mustReadText(t, server, policyURI))
				assert.Equal(t, shop, mustReadText(t, server, "scio://contexts/shop"))
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})
		}
	})

	t.Run("names the other entity that cannot be changed", func(t *testing.T) {
		tests := []struct {
			name     string
			file     string
			expected string
		}{
			{name: "newer schema", file: mustReplace(t, tagCases()[0].relationFile(t, toPolicy), "schema: 1\n", "schema: 2\n"), expected: "the file has schema 2, but the server supports only schema 1"},
			{name: "broken header", file: "just text\n", expected: "failed to parse context file"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				idx := mustIndex(t)
				server := mustServer(t, idx)
				mustAddTagFiles(t, idx, server, map[string]string{policyURI: policyFile(1)})
				shop, err := uri.Parse("scio://contexts/shop")
				require.NoError(t, err)
				require.NoError(t, storage.SaveFile(server.rootDir, shop, []byte(tc.file)))
				require.NoError(t, idx.AddEntities([]storage.EntityFile{{URI: shop, Name: "Shop", Path: storage.FilePath(shop), Relations: []model.RelationRef{toPolicy}}}))
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_delete", Arguments: deleteArguments(policyURI, 3)})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				text := mustResultText(t, result)
				assert.True(t, strings.HasPrefix(text, "scio://contexts/shop has a relation to "+policyURI+" and cannot be changed: "+tc.expected), text)
				assert.Equal(t, policyFile(1), mustReadText(t, server, policyURI))
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})
		}
	})

	t.Run("no relation to a concept that is deleted at the same time remains", func(t *testing.T) {
		// given
		const count = 8
		server := mustRelationSearchServer(t)
		address := func(i int) string { return fmt.Sprintf("scio://contexts/shop/domains/pricing/concepts/target-%d", i) }
		for i := range count {
			mustCallTool(t, server, "concept_create", entityArguments(address(i), "Target"))
		}
		added, deleted := make(chan string, count), make(chan string, count)
		// when
		for i := range count {
			go sendOutcome(t, server, "context_add_relation", relationLinkArguments("scio://contexts/shop", map[string]any{"target": address(i)}), added)
			go sendOutcome(t, server, "concept_delete", deleteArguments(address(i), 1), deleted)
		}
		// then
		for range count {
			assert.Empty(t, <-deleted)
			assert.Contains(t, []string{"", "TARGET_NOT_FOUND"}, <-added)
		}
		shop, err := model.ParseContext(mustReadText(t, server, "scio://contexts/shop"))
		require.NoError(t, err)
		assert.Equal(t, []model.RelationRef{{Type: implementsURI, Target: paymentsURI}}, shop.Relations)
	})
}

func TestDomainDelete(t *testing.T) {
	const limitURI, neighbourURI = rulesURI + "/concepts/limit", rulesURI + "-2"
	link := func(target string) model.RelationRef { return model.RelationRef{Type: implementsURI, Target: target} }
	concept := func(address string) string { return mustReplace(t, policyFile(1), policyURI, address) }
	confirmed := func(version int) map[string]any {
		arguments := deleteArguments(rulesURI, version)
		arguments["confirm"] = true
		return arguments
	}

	t.Run("removes the domain, its concepts and the relations to them", func(t *testing.T) {
		// given
		files := map[string]string{
			rulesURI: domainFile(rulesURI, 1), policyURI: policyFile(1), limitURI: concept(limitURI),
			neighbourURI: domainFile(neighbourURI, 1), neighbourURI + "/concepts/policy": concept(neighbourURI + "/concepts/policy"),
		}
		kept := []model.RelationRef{link(paymentsURI), link(neighbourURI + "/concepts/policy")}
		for _, tc := range tagCases() {
			files[tc.address] = tc.relationFile(t, link(rulesURI), kept[0], link("scio://contexts/payments/domains/RULES/concepts/POLICY"), link(limitURI), kept[1])
		}
		server := mustPolicyServer(t, files)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "domain_delete", Arguments: confirmed(3)})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.JSONEq(t, `{"uri":"`+rulesURI+`","deleted":true,"action":"deleted","deleted_count":2,"updated_entities":["scio://contexts/shop","scio://contexts/shop/domains/pricing","`+discountURI+`"]}`, mustResultText(t, result))
		assert.Equal(t, int32(1), server.wakeCount.Load())
		for _, tc := range tagCases() {
			assert.Equal(t, updatedFile(t, tc.relationFile(t, kept...)), mustReadText(t, server, tc.address))
		}
		for _, address := range []string{rulesURI, policyURI, limitURI} {
			_, err = server.session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: address})
			assert.Error(t, err, address)
		}
		assert.Equal(t, files[neighbourURI], mustReadText(t, server, neighbourURI))
		assert.Equal(t, files[neighbourURI+"/concepts/policy"], mustReadText(t, server, neighbourURI+"/concepts/policy"))
	})

	t.Run("empty domain needs no confirmation", func(t *testing.T) {
		// given
		server := mustPolicyServer(t, map[string]string{rulesURI: domainFile(rulesURI, 1)})
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "domain_delete", Arguments: deleteArguments(strings.Replace(rulesURI, "rules", "Rules", 1), 3)})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.JSONEq(t, `{"uri":"`+rulesURI+`","deleted":true,"action":"deleted","deleted_count":0,"updated_entities":[]}`, mustResultText(t, result))
	})

	t.Run("concept with a broken file does not block the delete", func(t *testing.T) {
		// given
		server := mustPolicyServer(t, map[string]string{rulesURI: domainFile(rulesURI, 1), policyURI: policyFile(1)})
		u, err := uri.Parse(policyURI)
		require.NoError(t, err)
		require.NoError(t, storage.SaveFile(server.rootDir, u, []byte("just text\n")))
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "domain_delete", Arguments: confirmed(3)})
		// then
		require.NoError(t, err)
		assert.False(t, result.IsError, mustResultText(t, result))
	})

	t.Run("failure changes nothing", func(t *testing.T) {
		tests := []struct {
			name            string
			schema          int
			arguments       map[string]any
			expectedCode    string
			expectedDetails map[string]any
		}{
			{
				name: "concepts without confirmation", schema: 1, arguments: deleteArguments(rulesURI, 3), expectedCode: "CONFIRMATION_REQUIRED",
				expectedDetails: map[string]any{"entity_uri": rulesURI, "child_concepts": float64(1)},
			},
			{
				name: "other version, also without confirmation", schema: 1, arguments: deleteArguments(rulesURI, 2), expectedCode: "VERSION_CONFLICT",
				expectedDetails: map[string]any{"expected_version": float64(2), "current_version": float64(3), "entity_uri": rulesURI},
			},
			{
				name: "other version with confirmation", schema: 1, arguments: confirmed(4), expectedCode: "VERSION_CONFLICT",
				expectedDetails: map[string]any{"expected_version": float64(4), "current_version": float64(3), "entity_uri": rulesURI},
			},
			{
				name: "concept address", schema: 1, arguments: deleteArguments(policyURI, 3), expectedCode: "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": policyURI, "expected_pattern": tagCases()[1].pattern},
			},
			{
				name: "unknown domain", schema: 1, arguments: deleteArguments(neighbourURI, 3), expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{"entity_type": "domain", "uri": neighbourURI},
			},
			{
				name: "newer schema", schema: 2, arguments: confirmed(3), expectedCode: "SCHEMA_UNSUPPORTED",
				expectedDetails: map[string]any{"schema": float64(2), "supported_versions": []any{float64(1)}},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				files := map[string]string{
					rulesURI: domainFile(rulesURI, tc.schema), policyURI: policyFile(1),
					"scio://contexts/shop": tagCases()[0].relationFile(t, link(policyURI)),
				}
				server := mustPolicyServer(t, files)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "domain_delete", Arguments: tc.arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, tc.expectedCode, toolErr.ErrorCode)
				assert.Equal(t, tc.expectedDetails, toolErr.Details)
				for address, content := range files {
					assert.Equal(t, content, mustReadText(t, server, address))
				}
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})
		}
	})

	t.Run("old concept files go away when the domain is created again before the worker runs", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		server := mustServer(t, idx)
		mustCallTool(t, server, "context_create", entityArguments(paymentsURI, "Payments"))
		mustCallTool(t, server, "domain_create", entityArguments(rulesURI, "Rules"))
		mustCallTool(t, server, "concept_create", entityArguments(policyURI, "Policy"))
		apply := func(file index.PendingFile) error { return outbox.Apply(server.rootDir, file) }
		require.NoError(t, idx.FlushOutbox(t.Context(), apply))
		mustCallTool(t, server, "domain_delete", confirmed(1))
		mustCallTool(t, server, "domain_create", entityArguments(rulesURI, "New Rules"))
		// when
		err := idx.FlushOutbox(t.Context(), apply)
		// then
		assert.NoError(t, err)
		entries, err := os.ReadDir(filepath.Join(server.rootDir, "contexts", "payments", "domains", "rules"))
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "domain.md", entries[0].Name())
	})

	t.Run("no concept that is created at the same time remains without its domain", func(t *testing.T) {
		// given
		const count = 8
		server := mustServer(t, mustIndex(t))
		mustCallTool(t, server, "context_create", entityArguments(paymentsURI, "Payments"))
		mustCallTool(t, server, "domain_create", entityArguments(rulesURI, "Rules"))
		created, deleted := make(chan string, count), make(chan string, 1)
		// when
		for i := range count {
			go sendOutcome(t, server, "concept_create", entityArguments(fmt.Sprintf("%s/concepts/rule-%d", rulesURI, i), "Rule"), created)
		}
		go sendOutcome(t, server, "domain_delete", confirmed(1), deleted)
		// then
		assert.Empty(t, <-deleted)
		for range count {
			assert.Contains(t, []string{"", "PARENT_NOT_FOUND"}, <-created)
		}
		assert.JSONEq(t, `[]`, mustCallTool(t, server, "find_by_name", map[string]any{"query": "Rule"}))
	})
}

func TestContextDelete(t *testing.T) {
	const localTag = paymentsURI + "/tags/local"
	toPolicy := model.RelationRef{Type: implementsURI, Target: policyURI}
	payments := strings.Replace(mustReplace(t, domainFile(rulesURI, 1), rulesURI, paymentsURI), "entity: domain", "entity: context", 1)
	confirmed := func(version int) map[string]any {
		arguments := deleteArguments(paymentsURI, version)
		arguments["confirm"] = true
		return arguments
	}
	// full has the domains cards and rules, the concepts fee and policy, one tag and one relation type.
	full := func(t *testing.T, shopTag string) map[string]string {
		t.Helper()
		shop := tagCases()[0]
		return map[string]string{
			paymentsURI: payments, rulesURI: domainFile(rulesURI, 1), policyURI: policyFile(1),
			localTag:                           "---\nentity: tag\nschema: 1\nuri: " + localTag + "\nversion: 1\n---\n",
			paymentsURI + "/relations/settles": relationTypeFile(paymentsURI+"/relations/settles", 1, "", ""),
			shop.address:                       mustReplace(t, shop.relationFile(t, toPolicy, model.RelationRef{Type: implementsURI, Target: discountURI}), "scio://tags/critical", shopTag),
		}
	}

	t.Run("asks for a confirmation, then removes everything inside and the relations to it", func(t *testing.T) {
		// given
		files := full(t, "scio://tags/critical")
		server := mustPolicyServer(t, files)
		unconfirmed, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_delete", Arguments: deleteArguments(paymentsURI, 3)})
		require.NoError(t, err)
		require.True(t, unconfirmed.IsError)
		toolErr := mustToolError(t, unconfirmed)
		assert.Equal(t, "CONFIRMATION_REQUIRED", toolErr.ErrorCode)
		assert.Equal(t, map[string]any{
			"entity_uri": paymentsURI, "child_domains": float64(2), "child_concepts": float64(2), "child_tags": float64(1), "child_relations": float64(1),
		}, toolErr.Details)
		for address, content := range files {
			assert.Equal(t, content, mustReadText(t, server, address))
		}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_delete", Arguments: confirmed(3)})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.JSONEq(t, `{"uri":"`+paymentsURI+`","deleted":true,"action":"deleted","deleted_count":6,"updated_entities":["scio://contexts/shop"]}`, mustResultText(t, result))
		assert.Equal(t, int32(1), server.wakeCount.Load())
		shop := tagCases()[0]
		assert.Equal(t, updatedFile(t, shop.relationFile(t, model.RelationRef{Type: implementsURI, Target: discountURI})), mustReadText(t, server, shop.address))
		for _, address := range []string{paymentsURI, rulesURI, policyURI, localTag, paymentsURI + "/relations/settles"} {
			_, err = server.session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: address})
			assert.Error(t, err, address)
		}
	})

	t.Run("tag of the context in a file of another context stays there", func(t *testing.T) {
		// given
		files := full(t, localTag)
		files["scio://contexts/shop"] = mustReplace(t, files["scio://contexts/shop"], policyURI, "scio://contexts/shop/domains/pricing")
		server := mustPolicyServer(t, files)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_delete", Arguments: confirmed(3)})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.Contains(t, mustResultText(t, result), `"updated_entities":[]`)
		assert.Equal(t, files["scio://contexts/shop"], mustReadText(t, server, "scio://contexts/shop"))
	})

	t.Run("empty context needs no confirmation, but one with only a tag does", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		mustCallTool(t, server, "context_create", entityArguments("scio://contexts/empty", "Empty"))
		mustCallTool(t, server, "context_create", entityArguments(paymentsURI, "Payments"))
		mustCallTool(t, server, "tag_create", map[string]any{"uri": localTag, "description": "A tag.", "allowed-entities": []string{}})
		withTag, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_delete", Arguments: deleteArguments(paymentsURI, 1)})
		require.NoError(t, err)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_delete", Arguments: deleteArguments("scio://contexts/empty", 1)})
		// then
		require.NoError(t, err)
		require.True(t, withTag.IsError)
		assert.Equal(t, "CONFIRMATION_REQUIRED", mustToolError(t, withTag).ErrorCode)
		assert.JSONEq(t, `{"uri":"scio://contexts/empty","deleted":true,"action":"deleted","deleted_count":0,"updated_entities":[]}`, mustResultText(t, result))
	})

	t.Run("failure changes nothing", func(t *testing.T) {
		tests := []struct {
			name         string
			schema       string
			arguments    map[string]any
			expectedCode string
		}{
			{name: "other version", schema: "schema: 1\n", arguments: confirmed(2), expectedCode: "VERSION_CONFLICT"},
			{name: "newer schema", schema: "schema: 2\n", arguments: confirmed(3), expectedCode: "SCHEMA_UNSUPPORTED"},
			{name: "domain address", schema: "schema: 1\n", arguments: deleteArguments(rulesURI, 3), expectedCode: "INVALID_URI_FORMAT"},
			{name: "unknown context", schema: "schema: 1\n", arguments: deleteArguments(paymentsURI+"-2", 3), expectedCode: "NOT_FOUND"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				files := full(t, "scio://tags/critical")
				files[paymentsURI] = mustReplace(t, payments, "schema: 1\n", tc.schema)
				server := mustPolicyServer(t, files)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_delete", Arguments: tc.arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Equal(t, tc.expectedCode, mustToolError(t, result).ErrorCode)
				for address, content := range files {
					assert.Equal(t, content, mustReadText(t, server, address))
				}
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})
		}
	})

	t.Run("nothing that is created at the same time remains without its context", func(t *testing.T) {
		// given
		const count = 6
		idx := mustIndex(t)
		server := mustServer(t, idx)
		mustCallTool(t, server, "context_create", entityArguments(paymentsURI, "Payments"))
		created, deleted := make(chan string, 2*count), make(chan string, 1)
		// when
		for i := range count {
			go sendOutcome(t, server, "domain_create", entityArguments(fmt.Sprintf("%s/domains/rule-%d", paymentsURI, i), "Rule"), created)
			go sendOutcome(t, server, "tag_create", map[string]any{"uri": fmt.Sprintf("%s/tags/rule-%d", paymentsURI, i), "description": "A tag.", "allowed-entities": []string{}}, created)
		}
		go sendOutcome(t, server, "context_delete", confirmed(1), deleted)
		// then
		assert.Empty(t, <-deleted)
		for range 2 * count {
			assert.Contains(t, []string{"", "PARENT_NOT_FOUND"}, <-created)
		}
		for _, raw := range []string{"scio://contexts", paymentsURI + "/domains", paymentsURI + "/tags"} {
			collection, err := uri.ParseCollection(raw)
			require.NoError(t, err)
			remaining, err := idx.ListEntities(collection)
			assert.NoError(t, err)
			assert.Empty(t, remaining, raw)
		}
	})
}

// sendOutcome sends an empty text for a success, and otherwise the error code or the plain error text.
// It always sends, and never stops the test, because it runs in a goroutine.
func sendOutcome(t testing.TB, server *testServer, tool string, arguments map[string]any, done chan<- string) {
	t.Helper()
	result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		done <- err.Error()
		return
	}
	if !result.IsError {
		done <- ""
		return
	}
	text, err := json.Marshal(result.Content[0])
	if err != nil {
		done <- err.Error()
		return
	}
	var content struct{ Text string }
	var toolErr toolError
	if json.Unmarshal(text, &content) != nil || json.Unmarshal([]byte(content.Text), &toolErr) != nil {
		done <- string(text)
		return
	}
	done <- toolErr.ErrorCode
}

const rulesURI = "scio://contexts/payments/domains/rules"

func domainFile(address string, schema int) string {
	return fmt.Sprintf("---\nentity: domain\nschema: %d\nuri: %s\nname: Rules\nversion: 3\n---\nText.\n", schema, address)
}

const policyURI = "scio://contexts/payments/domains/rules/concepts/policy"

func policyFile(schema int) string {
	return fmt.Sprintf("---\nentity: concept\nschema: %d\nuri: %s\nname: Policy\nversion: 3\n---\nText.\n", schema, policyURI)
}

// mustPolicyServer records the relations of the files in the index, as the first-start scan does.
func mustPolicyServer(t testing.TB, files map[string]string) *testServer {
	t.Helper()
	all := relationFiles("context")
	for address, content := range all {
		if !strings.Contains(content, "\nuri: ") {
			all[address] = mustReplace(t, content, "---\nentity", "---\nuri: "+address+"\nname: The Name\nentity")
		}
	}
	maps.Copy(all, files)
	idx := mustIndex(t)
	server := mustServer(t, idx)
	for address, content := range all {
		u, err := uri.Parse(address)
		if err != nil {
			t.Fatalf("uri.Parse(%q): unexpected error: %v", address, err)
		}
		fileName := storage.FileName(server.rootDir, u)
		if err := os.MkdirAll(filepath.Dir(fileName), 0o750); err != nil {
			t.Fatalf("creating the folder of %s: unexpected error: %v", address, err)
		}
		if err := os.WriteFile(fileName, []byte(content), 0o600); err != nil {
			t.Fatalf("writing %s: unexpected error: %v", address, err)
		}
	}
	entities, err := storage.ScanEntities(server.rootDir)
	if err != nil {
		t.Fatalf("ScanEntities: unexpected error: %v", err)
	}
	if err := idx.AddEntities(entities); err != nil {
		t.Fatalf("AddEntities: unexpected error: %v", err)
	}
	return server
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

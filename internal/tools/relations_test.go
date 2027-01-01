package tools_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/model"
)

const (
	paymentsURI   = "scio://contexts/payments"
	implementsURI = "scio://relations/implements"
)

func TestAddRelation(t *testing.T) {
	present := model.RelationRef{Type: "scio://relations/present", Target: paymentsURI}

	for _, tc := range tagCases() {
		t.Run(tc.entityType, func(t *testing.T) {
			tool := tc.entityType + "_add_relation"

			t.Run("adds the relation at the end and changes nothing else", func(t *testing.T) {
				tests := []struct {
					name      string
					before    []model.RelationRef
					arguments map[string]any
					expected  []model.RelationRef
				}{
					{name: "global type to an empty list", expected: []model.RelationRef{{Type: implementsURI, Target: paymentsURI}}},
					{
						name: "type of the same context to another context, with the current version", before: []model.RelationRef{present},
						arguments: map[string]any{"relation": "scio://contexts/shop/relations/implements", "expected_version": 4},
						expected:  []model.RelationRef{present, {Type: "scio://contexts/shop/relations/implements", Target: paymentsURI}},
					},
					{
						name: "same type to another target", before: []model.RelationRef{present},
						arguments: map[string]any{"relation": present.Type, "target": "scio://contexts/payments/domains/cards"},
						expected:  []model.RelationRef{present, {Type: present.Type, Target: "scio://contexts/payments/domains/cards"}},
					},
					{
						name:      "uppercase addresses, null version",
						arguments: map[string]any{"relation": "scio://relations/Implements", "target": "scio://contexts/Payments", "expected_version": nil},
						expected:  []model.RelationRef{{Type: implementsURI, Target: paymentsURI}},
					},
					{
						name: "type file with empty type lists, to a concept", arguments: map[string]any{"relation": "scio://relations/open", "target": "scio://contexts/payments/domains/cards/concepts/fee"},
						expected: []model.RelationRef{{Type: "scio://relations/open", Target: "scio://contexts/payments/domains/cards/concepts/fee"}},
					},
				}

				for _, add := range tests {
					t.Run(add.name, func(t *testing.T) {
						// given
						server := mustRelationServer(t, tc, tc.relationFile(t, add.before...))
						arguments := relationLinkArguments(tc.address, add.arguments)
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						require.False(t, result.IsError, mustResultText(t, result))
						assert.JSONEq(t, `{"uri":"`+tc.address+`","version":5,"action":"relation added"}`, mustResultText(t, result))
						assert.Equal(t, updatedFile(t, tc.relationFile(t, add.expected...)), mustReadText(t, server, tc.address))
						assert.Equal(t, int32(1), server.wakeCount.Load())
					})
				}
			})

			t.Run("failure records nothing", func(t *testing.T) {
				other := "scio://contexts/bank/relations/implements"
				missing := "scio://contexts/payments/domains/missing"

				failures := append(commonRelationFailures(tc),
					tagFailure{
						name:            "relation address of another kind",
						arguments:       map[string]any{"relation": "scio://tags/critical"},
						expectedCode:    "INVALID_URI_FORMAT",
						expectedDetails: map[string]any{"uri": "scio://tags/critical", "expected_pattern": relationPattern},
					},
					tagFailure{
						name:            "tag as target",
						arguments:       map[string]any{"target": "scio://tags/critical"},
						expectedCode:    "INVALID_URI_FORMAT",
						expectedDetails: map[string]any{"uri": "scio://tags/critical", "expected_pattern": targetPattern},
					},
					tagFailure{
						name:            "relation type as target",
						arguments:       map[string]any{"target": implementsURI},
						expectedCode:    "INVALID_URI_FORMAT",
						expectedDetails: map[string]any{"uri": implementsURI, "expected_pattern": targetPattern},
					},
					tagFailure{
						name:            "target that is not an address",
						arguments:       map[string]any{"target": "payments"},
						expectedCode:    "INVALID_URI_FORMAT",
						expectedDetails: map[string]any{"uri": "payments", "expected_pattern": targetPattern},
					},
					tagFailure{
						name:            "the entity itself, in uppercase",
						arguments:       map[string]any{"target": strings.Replace(tc.address, "shop", "SHOP", 1)},
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": "target", "value": strings.Replace(tc.address, "shop", "SHOP", 1), "constraint": "must not be the entity itself"},
					},
					tagFailure{
						name:            "relation type of another context",
						arguments:       map[string]any{"relation": other},
						expectedCode:    "SCOPE_VIOLATION",
						expectedDetails: map[string]any{"tag_or_relation_uri": other, "entity_uri": tc.address},
					},
					tagFailure{
						name:            "relation already there",
						arguments:       map[string]any{"relation": present.Type},
						expectedCode:    "DUPLICATE_RELATION",
						expectedDetails: map[string]any{"relation_uri": present.Type, "target_uri": paymentsURI, "entity_uri": tc.address},
					},
					tagFailure{
						name:            "unknown relation type",
						arguments:       map[string]any{"relation": "scio://relations/unknown"},
						expectedCode:    "RELATION_TYPE_NOT_FOUND",
						expectedDetails: map[string]any{"relation_uri": "scio://relations/unknown", "entity_uri": tc.address},
					},
					tagFailure{
						name:            "relation type file with a newer schema",
						arguments:       map[string]any{"relation": "scio://relations/newer"},
						expectedCode:    "SCHEMA_UNSUPPORTED",
						expectedDetails: map[string]any{"schema": float64(2), "supported_versions": []any{float64(1)}},
					},
					tagFailure{
						name:            "unknown target",
						arguments:       map[string]any{"target": missing},
						expectedCode:    "TARGET_NOT_FOUND",
						expectedDetails: map[string]any{"relation_uri": implementsURI, "target_uri": missing, "source_uri": tc.address},
					},
					tagFailure{
						name:         "relation type that cannot start here",
						arguments:    map[string]any{"relation": "scio://relations/other-sources"},
						expectedCode: "TYPE_MISMATCH",
						expectedDetails: map[string]any{
							"relation_uri": "scio://relations/other-sources", "constraint_type": "allowed-source-entities",
							"expected_types": otherTypes(tc.entityType), "actual_type": tc.entityType, "entity_uri": tc.address,
						},
					},
					tagFailure{
						name:         "relation type that cannot point to the target",
						arguments:    map[string]any{"target": "scio://contexts/payments/domains/cards"},
						expectedCode: "TYPE_MISMATCH",
						expectedDetails: map[string]any{
							"relation_uri": implementsURI, "constraint_type": "allowed-target-entities", "expected_types": []any{"context"},
							"actual_type": "domain", "target_uri": "scio://contexts/payments/domains/cards", "entity_uri": tc.address,
						},
					},
				)

				for _, failure := range failures {
					t.Run(failure.name, func(t *testing.T) {
						// given
						file := tc.relationFile(t, present)
						server := mustRelationServer(t, tc, file)
						arguments := relationLinkArguments(tc.address, failure.arguments)
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						assert.True(t, result.IsError)
						toolErr := mustToolError(t, result)
						assert.Equal(t, failure.expectedCode, toolErr.ErrorCode)
						assert.Equal(t, failure.expectedDetails, toolErr.Details)
						assert.Equal(t, file, mustReadText(t, server, tc.address))
						assert.Equal(t, int32(0), server.wakeCount.Load())
					})
				}
			})
		})
	}

	t.Run("adds at the same time without a version keep every relation and the tags", func(t *testing.T) {
		// given
		const count = 8
		server := mustTagSearchServer(t)
		arguments := relationArguments(implementsURI)
		arguments["allowed-source-entities"] = []string{}
		arguments["allowed-target-entities"] = []string{}
		mustCallTool(t, server, "relation_create", arguments)
		var expected []model.RelationRef
		for i := range count {
			target := fmt.Sprintf("scio://contexts/target-%d", i)
			expected = append(expected, model.RelationRef{Type: implementsURI, Target: target})
			mustCallTool(t, server, "context_create", entityArguments(target, "Target"))
		}
		texts := make(chan string, count)
		// when
		for _, ref := range expected {
			go func() {
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{
					Name: "context_add_relation", Arguments: relationLinkArguments("scio://contexts/shop", map[string]any{"target": ref.Target}),
				})
				if err != nil || result.IsError {
					texts <- fmt.Sprintf("failed: %v %v", err, result)
					return
				}
				texts <- ""
			}()
		}
		// then
		for range count {
			assert.Empty(t, <-texts)
		}
		shop, err := model.ParseContext(mustReadText(t, server, "scio://contexts/shop"))
		require.NoError(t, err)
		assert.ElementsMatch(t, expected, shop.Relations)
		found := mustCallTool(t, server, "find_by_tag", map[string]any{"tags": []string{"scio://tags/rule"}})
		assert.Contains(t, found, `"scio://contexts/shop"`)
	})
}

func TestCreateWithRelations(t *testing.T) {
	const cardsURI = "scio://contexts/payments/domains/cards"
	const missingURI = "scio://contexts/payments/domains/missing"

	for _, tc := range tagCases() {
		t.Run(tc.entityType, func(t *testing.T) {
			tool := tc.entityType + "_create"

			t.Run("creates the entity with its relations in order", func(t *testing.T) {
				tests := []struct {
					name      string
					relations any
					expected  string
				}{
					{name: "null", expected: "relations: []\n"},
					{name: "empty list", relations: []any{}, expected: "relations: []\n"},
					{
						name:      "one type to two targets, and one in uppercase",
						relations: []any{relationItem("scio://relations/open", cardsURI), relationItem("scio://relations/open", paymentsURI), relationItem("scio://relations/IMPLEMENTS", "scio://contexts/PAYMENTS")},
						expected: "relations:\n    - type: scio://relations/open\n      target: " + cardsURI +
							"\n    - type: scio://relations/open\n      target: " + paymentsURI +
							"\n    - type: " + implementsURI + "\n      target: " + paymentsURI + "\n",
					},
				}

				for _, create := range tests {
					t.Run(create.name, func(t *testing.T) {
						// given
						server := mustEmptyRelationServer(t, tc)
						arguments := entityArguments(tc.address, "The Name")
						arguments["relations"] = create.relations
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						require.False(t, result.IsError, mustResultText(t, result))
						assert.Contains(t, mustResultText(t, result), "\nversion: 1\n")
						assert.Contains(t, mustResultText(t, result), "\ntags: []\n"+create.expected)
						assert.Equal(t, mustResultText(t, result), mustReadText(t, server, tc.address))
						assert.Equal(t, int32(1), server.wakeCount.Load())
					})
				}
			})

			t.Run("new entity is found by its relation", func(t *testing.T) {
				// given
				server := mustEmptyRelationServer(t, tc)
				arguments := entityArguments(tc.address, "The Name")
				arguments["relations"] = []any{relationItem(implementsURI, paymentsURI)}
				mustCallTool(t, server, tool, arguments)
				// when
				result := mustCallTool(t, server, "find_by_relation", relationSearchArguments(nil))
				// then
				assert.JSONEq(t, `[{"entity":"`+tc.entityType+`","uri":"`+tc.address+`","name":"The Name"}]`, result)
			})

			t.Run("reports every wrong address and creates nothing", func(t *testing.T) {
				// given
				server := mustEmptyRelationServer(t, tc)
				arguments := entityArguments(tc.address, "The Name")
				arguments["relations"] = []any{
					relationItem(implementsURI, paymentsURI),
					relationItem("implements", "payments"),
					relationItem("scio://relations/unknown", missingURI),
					relationItem("scio://contexts/bank/relations/implements", paymentsURI),
					relationItem("scio://relations/newer", paymentsURI),
					relationItem("scio://relations/other-sources", paymentsURI),
					relationItem("scio://relations/open", tc.address),
					relationItem("scio://relations/open", "scio://tags/critical"),
					relationItem(implementsURI, cardsURI),
					relationItem("scio://relations/Implements", paymentsURI),
				}
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, "BATCH_VALIDATION_FAILED", toolErr.ErrorCode)
				assert.Equal(t, map[string]any{
					"entity_uri": tc.address,
					"failed_items": []any{
						failedItem("relation_type", "implements", `"implements" is not a valid address: it must match `+relationPattern),
						failedItem("relation_target", "payments", `"payments" is not a valid address: it must match `+targetPattern),
						failedItem("relation_type", "scio://relations/unknown", "the relation type scio://relations/unknown does not exist"),
						failedItem("relation_target", missingURI, "the target "+missingURI+" does not exist"),
						failedItem("relation_type", "scio://contexts/bank/relations/implements", "scio://contexts/bank/relations/implements belongs to another context than "+tc.address),
						failedItem("relation_type", "scio://relations/newer", "the file has schema 2, but the server supports only schema 1"),
						failedItem("relation_type", "scio://relations/other-sources", "the relation type scio://relations/other-sources cannot start from a "+tc.entityType),
						failedItem("relation_target", tc.address, "invalid target: must not be the entity itself"),
						failedItem("relation_target", "scio://tags/critical", `"scio://tags/critical" is not a valid address: it must match `+targetPattern),
						failedItem("relation_target", cardsURI, "the relation type scio://relations/implements cannot point to a domain"),
						failedItem("relation_target", paymentsURI, "the list has this relation more than once"),
					},
				}, toolErr.Details)
				assert.Equal(t, int32(0), server.wakeCount.Load())
				assert.JSONEq(t, `[]`, mustCallTool(t, server, "find_by_name", map[string]any{"query": "The Name"}))
			})
		})
	}

	t.Run("relation type of the same context", func(t *testing.T) {
		// given
		server := mustEmptyRelationServer(t, tagCases()[2])
		arguments := entityArguments(discountURI, "Discount")
		arguments["relations"] = []any{relationItem("scio://contexts/shop/relations/implements", paymentsURI)}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.Contains(t, mustResultText(t, result), "\n    - type: scio://contexts/shop/relations/implements\n      target: "+paymentsURI+"\n")
	})

	t.Run("wrong tags, relations and sources are in one error, in this order", func(t *testing.T) {
		// given
		server := mustEmptyRelationServer(t, tagCases()[2])
		arguments := entityArguments(discountURI, "Discount")
		arguments["sources"] = []any{sourceItem("page", "docs/b.md")}
		arguments["relations"] = []any{relationItem("scio://relations/unknown", paymentsURI)}
		arguments["tags"] = []string{"scio://tags/unknown"}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Equal(t, []any{
			failedItem("tag", "scio://tags/unknown", "the tag scio://tags/unknown does not exist"),
			failedItem("relation_type", "scio://relations/unknown", "the relation type scio://relations/unknown does not exist"),
			failedItem("source", "docs/b.md", "invalid type: must be file or url"),
		}, mustToolError(t, result).Details["failed_items"])
	})

	t.Run("relation without a target", func(t *testing.T) {
		// given
		server := mustEmptyRelationServer(t, tagCases()[0])
		arguments := entityArguments("scio://contexts/shop", "Shop")
		arguments["relations"] = []any{map[string]any{"type": implementsURI}}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), `missing properties: ["target"]`)
	})

	t.Run("relation type with a broken header", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		server := mustServer(t, idx)
		mustAddTagFiles(t, idx, server, map[string]string{implementsURI: "just text\n", paymentsURI: "---\nentity: context\n---\n"})
		arguments := entityArguments("scio://contexts/shop", "Shop")
		arguments["relations"] = []any{relationItem(implementsURI, paymentsURI)}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), "failed to parse relation file")
		assert.NotContains(t, mustResultText(t, result), "BATCH_VALIDATION_FAILED")
		assert.Equal(t, int32(0), server.wakeCount.Load())
	})
}

func relationItem(relationType, target string) map[string]any {
	return map[string]any{"type": relationType, "target": target}
}

func TestRemoveRelation(t *testing.T) {
	first := model.RelationRef{Type: implementsURI, Target: paymentsURI}
	second := model.RelationRef{Type: implementsURI, Target: "scio://contexts/payments/domains/cards"}
	third := model.RelationRef{Type: "scio://relations/open", Target: paymentsURI}

	for _, tc := range tagCases() {
		t.Run(tc.entityType, func(t *testing.T) {
			tool := tc.entityType + "_remove_relation"

			t.Run("removes the relation and changes nothing else", func(t *testing.T) {
				tests := []struct {
					name     string
					before   []model.RelationRef
					remove   model.RelationRef
					expected []model.RelationRef
				}{
					{name: "keeps the same type and the same target", before: []model.RelationRef{first, second, third}, remove: first, expected: []model.RelationRef{second, third}},
					{name: "last one leaves an empty list", before: []model.RelationRef{first}, remove: first},
					{name: "uppercase addresses", before: []model.RelationRef{first}, remove: model.RelationRef{Type: "scio://relations/IMPLEMENTS", Target: "scio://contexts/PAYMENTS"}},
					{name: "type and target that do not exist", before: []model.RelationRef{{Type: "Uses", Target: "nowhere"}}, remove: model.RelationRef{Type: "Uses", Target: "nowhere"}},
					{name: "to the entity itself", before: []model.RelationRef{{Type: implementsURI, Target: tc.address}}, remove: model.RelationRef{Type: implementsURI, Target: tc.address}},
					{name: "listed twice", before: []model.RelationRef{first, third, first}, remove: first, expected: []model.RelationRef{third}},
				}

				for _, remove := range tests {
					t.Run(remove.name, func(t *testing.T) {
						// given
						server := mustRelationServer(t, tc, tc.relationFile(t, remove.before...))
						arguments := map[string]any{"uri": tc.address, "relation": remove.remove.Type, "target": remove.remove.Target, "expected_version": 4}
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						require.False(t, result.IsError, mustResultText(t, result))
						assert.JSONEq(t, `{"uri":"`+tc.address+`","version":5,"action":"relation removed"}`, mustResultText(t, result))
						assert.Equal(t, updatedFile(t, tc.relationFile(t, remove.expected...)), mustReadText(t, server, tc.address))
						assert.Equal(t, int32(1), server.wakeCount.Load())
					})
				}
			})

			t.Run("failure records nothing", func(t *testing.T) {
				failures := append(commonRelationFailures(tc),
					tagFailure{
						name:            "other target",
						arguments:       map[string]any{"target": second.Target},
						expectedCode:    "NOT_FOUND",
						expectedDetails: map[string]any{"entity_type": "relation", "uri": implementsURI, "target_uri": second.Target, "entity_uri": tc.address},
					},
					tagFailure{
						name:            "other type",
						arguments:       map[string]any{"relation": third.Type},
						expectedCode:    "NOT_FOUND",
						expectedDetails: map[string]any{"entity_type": "relation", "uri": third.Type, "target_uri": paymentsURI, "entity_uri": tc.address},
					},
				)

				for _, failure := range failures {
					t.Run(failure.name, func(t *testing.T) {
						// given
						file := tc.relationFile(t, first)
						server := mustRelationServer(t, tc, file)
						arguments := relationLinkArguments(tc.address, map[string]any{"expected_version": 4})
						maps.Copy(arguments, failure.arguments)
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						assert.True(t, result.IsError)
						toolErr := mustToolError(t, result)
						assert.Equal(t, failure.expectedCode, toolErr.ErrorCode)
						assert.Equal(t, failure.expectedDetails, toolErr.Details)
						assert.Equal(t, file, mustReadText(t, server, tc.address))
						assert.Equal(t, int32(0), server.wakeCount.Load())
					})
				}
			})

			t.Run("version is required", func(t *testing.T) {
				// given
				server := mustRelationServer(t, tc, tc.relationFile(t, first))
				arguments := relationLinkArguments(tc.address, nil)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Contains(t, mustResultText(t, result), `missing properties: ["expected_version"]`)
			})
		})
	}
}

const targetPattern = `^scio://contexts/[a-z0-9][a-z0-9-]*(/domains/[a-z0-9][a-z0-9-]*(/concepts/[a-z0-9][a-z0-9-]*)?)?$`

func (tc tagCase) relationFile(t testing.TB, refs ...model.RelationRef) string {
	t.Helper()
	var list strings.Builder
	for _, ref := range refs {
		list.WriteString("    - type: " + ref.Type + "\n      target: " + ref.Target + "\n")
	}
	block := "relations: []\n"
	if len(refs) > 0 {
		block = "relations:\n" + list.String()
	}
	return mustReplace(t, tc.file("scio://tags/critical"),
		"relations:\n    - type: scio://relations/implements\n      target: scio://contexts/payments\n", block)
}

func commonRelationFailures(tc tagCase) []tagFailure {
	unknown := tc.address + "-2"

	return []tagFailure{
		{
			name:            "address of another entity type",
			arguments:       map[string]any{"uri": tc.otherAddress},
			expectedCode:    "INVALID_URI_FORMAT",
			expectedDetails: map[string]any{"uri": tc.otherAddress, "expected_pattern": tc.pattern},
		},
		{
			name:            "unknown entity",
			arguments:       map[string]any{"uri": unknown},
			expectedCode:    "NOT_FOUND",
			expectedDetails: map[string]any{"entity_type": tc.entityType, "uri": unknown},
		},
		{
			name:            "older version",
			arguments:       map[string]any{"expected_version": 3},
			expectedCode:    "VERSION_CONFLICT",
			expectedDetails: map[string]any{"expected_version": float64(3), "current_version": float64(4), "entity_uri": tc.address},
		},
	}
}

func relationLinkArguments(address string, changes map[string]any) map[string]any {
	arguments := map[string]any{"uri": address, "relation": implementsURI, "target": paymentsURI}
	maps.Copy(arguments, changes)
	return arguments
}

func relationTypeFile(address string, schema int, sources, targets string) string {
	return fmt.Sprintf("---\nentity: relation\nschema: %d\nuri: %s\nversion: 1\nallowed-source-entities: [%s]\nallowed-target-entities: [%s]\n---\nA relation type.\n",
		schema, address, sources, targets)
}

func mustRelationServer(t testing.TB, tc tagCase, file string) *testServer {
	t.Helper()
	idx := mustIndex(t)
	server := mustServer(t, idx)
	files := relationFiles(tc.entityType)
	files[tc.address] = file
	mustAddTagFiles(t, idx, server, files)
	return server
}

// mustEmptyRelationServer has the entities of mustRelationServer and the parents of the entity, but not the entity.
func mustEmptyRelationServer(t testing.TB, tc tagCase) *testServer {
	t.Helper()
	idx := mustIndex(t)
	server := mustServer(t, idx)
	files := relationFiles(tc.entityType)
	if tc.entityType != "context" {
		files["scio://contexts/shop"] = "---\nentity: context\n---\n"
	}
	if tc.entityType == "concept" {
		files["scio://contexts/shop/domains/pricing"] = "---\nentity: domain\n---\n"
	}
	mustAddTagFiles(t, idx, server, files)
	return server
}

func relationFiles(entityType string) map[string]string {
	others := strings.ReplaceAll(strings.Trim(fmt.Sprint(otherTypes(entityType)), "[]"), " ", ", ")
	return map[string]string{
		implementsURI: relationTypeFile(implementsURI, 1, entityType, "context"),
		"scio://contexts/shop/relations/implements":           relationTypeFile("scio://contexts/shop/relations/implements", 1, entityType, "context"),
		"scio://contexts/bank/relations/implements":           relationTypeFile("scio://contexts/bank/relations/implements", 1, entityType, "context"),
		"scio://relations/open":                               relationTypeFile("scio://relations/open", 1, "", ""),
		"scio://relations/present":                            relationTypeFile("scio://relations/present", 1, "", ""),
		"scio://relations/newer":                              relationTypeFile("scio://relations/newer", 2, "", ""),
		"scio://relations/other-sources":                      relationTypeFile("scio://relations/other-sources", 1, others, "context"),
		paymentsURI:                                           "---\nentity: context\n---\n",
		"scio://contexts/payments/domains/cards":              "---\nentity: domain\n---\n",
		"scio://contexts/payments/domains/cards/concepts/fee": "---\nentity: concept\n---\n",
	}
}

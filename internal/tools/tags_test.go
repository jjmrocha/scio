package tools_test

import (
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
	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
)

func TestAddTag(t *testing.T) {
	for _, tc := range tagCases() {
		t.Run(tc.entityType, func(t *testing.T) {
			tool := tc.entityType + "_add_tag"

			t.Run("adds the tag at the end and changes nothing else", func(t *testing.T) {
				tests := []struct {
					name      string
					before    []string
					arguments map[string]any
					expected  []string
				}{
					{name: "global tag to an empty list", expected: []string{"scio://tags/critical"}},
					{
						name: "tag of the same context, with the current version", before: []string{"scio://tags/critical"},
						arguments: map[string]any{"tag": "scio://contexts/shop/tags/critical", "expected_version": 4},
						expected:  []string{"scio://tags/critical", "scio://contexts/shop/tags/critical"},
					},
					{
						name: "uppercase address, null version", arguments: map[string]any{"tag": "scio://tags/Critical", "expected_version": nil},
						expected: []string{"scio://tags/critical"},
					},
					{
						name: "tag file with an empty type list", arguments: map[string]any{"tag": "scio://tags/open"},
						expected: []string{"scio://tags/open"},
					},
				}

				for _, add := range tests {
					t.Run(add.name, func(t *testing.T) {
						// given
						server := mustTagServer(t, tc.address, tc.file(add.before...), tc.entityType)
						arguments := tagArguments(tc.address, add.arguments)
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						require.False(t, result.IsError, mustResultText(t, result))
						assert.JSONEq(t, `{"uri":"`+tc.address+`","version":5,"action":"tag added"}`, mustResultText(t, result))
						assert.Equal(t, updatedFile(t, tc.file(add.expected...)), mustReadText(t, server, tc.address))
						assert.Equal(t, int32(1), server.wakeCount.Load())
					})
				}
			})

			t.Run("failure records nothing", func(t *testing.T) {
				other := "scio://contexts/bank/tags/critical"

				failures := append(commonTagFailures(tc),
					tagFailure{
						name:            "tag address of another kind",
						arguments:       map[string]any{"tag": "scio://relations/implements"},
						expectedCode:    "INVALID_URI_FORMAT",
						expectedDetails: map[string]any{"uri": "scio://relations/implements", "expected_pattern": tagPattern},
					},
					tagFailure{
						name:            "tag of another context",
						arguments:       map[string]any{"tag": other},
						expectedCode:    "SCOPE_VIOLATION",
						expectedDetails: map[string]any{"tag_or_relation_uri": other, "entity_uri": tc.address},
					},
					tagFailure{
						name:            "unknown tag",
						arguments:       map[string]any{"tag": "scio://tags/unknown"},
						expectedCode:    "TAG_NOT_FOUND",
						expectedDetails: map[string]any{"tag_uri": "scio://tags/unknown", "entity_uri": tc.address},
					},
					tagFailure{
						name:         "tag that does not allow the type",
						arguments:    map[string]any{"tag": "scio://tags/restricted"},
						expectedCode: "TYPE_MISMATCH",
						expectedDetails: map[string]any{
							"tag_uri": "scio://tags/restricted", "expected_types": otherTypes(tc.entityType),
							"actual_type": tc.entityType, "entity_uri": tc.address,
						},
					},
					tagFailure{
						name:            "tag file with a newer schema",
						arguments:       map[string]any{"tag": "scio://tags/newer"},
						expectedCode:    "SCHEMA_UNSUPPORTED",
						expectedDetails: map[string]any{"schema": float64(2), "supported_versions": []any{float64(1)}},
					},
					tagFailure{
						name:            "tag already there",
						arguments:       map[string]any{"tag": "scio://tags/present"},
						expectedCode:    "DUPLICATE_TAG",
						expectedDetails: map[string]any{"tag_uri": "scio://tags/present", "entity_uri": tc.address},
					},
				)

				for _, failure := range failures {
					t.Run(failure.name, func(t *testing.T) {
						// given
						file := tc.file("scio://tags/present")
						server := mustTagServer(t, tc.address, file, tc.entityType)
						arguments := tagArguments(tc.address, failure.arguments)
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

			t.Run("entity file with a newer schema is refused without a version", func(t *testing.T) {
				// given
				server := mustTagServer(t, tc.address, mustReplace(t, tc.file(), "schema: 1\n", "schema: 2\n"), tc.entityType)
				arguments := tagArguments(tc.address, nil)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Equal(t, "SCHEMA_UNSUPPORTED", mustToolError(t, result).ErrorCode)
			})
		})
	}

	t.Run("tag with a broken header", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		server := mustServer(t, idx)
		mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		mustAddFile(t, idx, server, "scio://tags/critical", "just text\n")
		arguments := tagArguments("scio://contexts/shop", nil)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_add_tag", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), "failed to parse tag file")
		assert.Equal(t, int32(1), server.wakeCount.Load())
	})

	t.Run("tag whose file is still pending can be used and is not changed", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		arguments := validArguments()
		arguments["allowed-entities"] = []string{"context"}
		tag := mustCallTool(t, server, "tag_create", arguments)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{
			Name: "context_add_tag", Arguments: tagArguments("scio://contexts/shop", nil),
		})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.Equal(t, tag, mustReadText(t, server, "scio://tags/critical"))
	})

	t.Run("adds at the same time without a version keep every tag", func(t *testing.T) {
		// given
		const count = 8
		server := mustServer(t, mustIndex(t))
		mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		var expected []string
		for i := range count {
			address := fmt.Sprintf("scio://tags/tag-%d", i)
			expected = append(expected, address)
			mustCallTool(t, server, "tag_create", map[string]any{"uri": address, "description": "A tag.", "allowed-entities": []string{}})
		}
		texts := make(chan string, count)
		// when
		for _, address := range expected {
			go func() {
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{
					Name: "context_add_tag", Arguments: tagArguments("scio://contexts/shop", map[string]any{"tag": address}),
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
		assert.ElementsMatch(t, expected, shop.Tags)
	})
}

func TestCreateWithTags(t *testing.T) {
	for _, tc := range tagCases() {
		t.Run(tc.entityType, func(t *testing.T) {
			tool := tc.entityType + "_create"

			t.Run("creates the entity with its tags in order", func(t *testing.T) {
				tests := []struct {
					name     string
					tags     []string
					expected string
				}{
					{name: "null", expected: "tags: []\n"},
					{name: "empty list", tags: []string{}, expected: "tags: []\n"},
					{name: "two tags, one in uppercase", tags: []string{"scio://tags/open", "scio://tags/CRITICAL"}, expected: "tags:\n    - scio://tags/open\n    - scio://tags/critical\n"},
				}

				for _, create := range tests {
					t.Run(create.name, func(t *testing.T) {
						// given
						server := mustEmptyTagServer(t, tc)
						arguments := entityArguments(tc.address, "The Name")
						arguments["tags"] = create.tags
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						require.False(t, result.IsError, mustResultText(t, result))
						assert.Contains(t, mustResultText(t, result), "\nversion: 1\n")
						assert.Contains(t, mustResultText(t, result), "\n"+create.expected+"relations: []\n")
						assert.Equal(t, mustResultText(t, result), mustReadText(t, server, tc.address))
						assert.Equal(t, int32(1), server.wakeCount.Load())
					})
				}
			})

			t.Run("new entity is found by its tag", func(t *testing.T) {
				// given
				server := mustEmptyTagServer(t, tc)
				arguments := entityArguments(tc.address, "The Name")
				arguments["tags"] = []string{"scio://tags/critical"}
				mustCallTool(t, server, tool, arguments)
				// when
				result := mustCallTool(t, server, "find_by_tag", map[string]any{"tags": []string{"scio://tags/critical"}})
				// then
				assert.JSONEq(t, `[{"entity":"`+tc.entityType+`","uri":"`+tc.address+`","name":"The Name","matched_tags":["scio://tags/critical"]}]`, result)
			})

			t.Run("reports every wrong tag and creates nothing", func(t *testing.T) {
				// given
				server := mustEmptyTagServer(t, tc)
				arguments := entityArguments(tc.address, "The Name")
				arguments["tags"] = []string{
					"scio://tags/critical", "critical", "scio://relations/implements", "scio://tags/unknown", "scio://contexts/bank/tags/critical",
					"scio://tags/restricted", "scio://tags/newer", "scio://tags/Critical",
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
						failedItem("tag", "critical", `"critical" is not a valid address: it must match `+tagPattern),
						failedItem("tag", "scio://relations/implements", `"scio://relations/implements" is not a valid address: it must match `+tagPattern),
						failedItem("tag", "scio://tags/unknown", "the tag scio://tags/unknown does not exist"),
						failedItem("tag", "scio://contexts/bank/tags/critical", "scio://contexts/bank/tags/critical belongs to another context than "+tc.address),
						failedItem("tag", "scio://tags/restricted", "the tag scio://tags/restricted cannot be used on a "+tc.entityType),
						failedItem("tag", "scio://tags/newer", "the file has schema 2, but the server supports only schema 1"),
						failedItem("tag", "scio://tags/Critical", "the list has this tag more than once"),
					},
				}, toolErr.Details)
				assert.Equal(t, int32(0), server.wakeCount.Load())
				assert.JSONEq(t, `[]`, mustCallTool(t, server, "find_by_name", map[string]any{"query": "The Name"}))
			})

			t.Run("taken address is reported before a wrong tag", func(t *testing.T) {
				// given
				server := mustEmptyTagServer(t, tc)
				arguments := entityArguments(tc.address, "The Name")
				mustCallTool(t, server, tool, arguments)
				arguments["tags"] = []string{"scio://tags/unknown"}
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Equal(t, "ALREADY_EXISTS", mustToolError(t, result).ErrorCode)
			})
		})
	}

	t.Run("tag of the same context", func(t *testing.T) {
		// given
		server := mustEmptyTagServer(t, tagCases()[2])
		arguments := entityArguments(discountURI, "Discount")
		arguments["tags"] = []string{"scio://contexts/shop/tags/critical"}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.Contains(t, mustResultText(t, result), "\ntags:\n    - scio://contexts/shop/tags/critical\n")
	})

	t.Run("wrong tags and sources are in one error, tags first", func(t *testing.T) {
		// given
		server := mustEmptyTagServer(t, tagCases()[2])
		arguments := entityArguments(discountURI, "Discount")
		arguments["sources"] = []any{sourceItem("page", "docs/b.md")}
		arguments["tags"] = []string{"scio://tags/unknown"}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Equal(t, []any{
			failedItem("tag", "scio://tags/unknown", "the tag scio://tags/unknown does not exist"),
			failedItem("source", "docs/b.md", "invalid type: must be file or url"),
		}, mustToolError(t, result).Details["failed_items"])
	})

	t.Run("missing parent is reported before wrong items", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		arguments := entityArguments(discountURI, "Discount")
		arguments["sources"] = []any{sourceItem("page", "docs/b.md")}
		arguments["tags"] = []string{"scio://tags/unknown"}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Equal(t, "PARENT_NOT_FOUND", mustToolError(t, result).ErrorCode)
	})

	t.Run("tag with a broken header", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		server := mustServer(t, idx)
		mustAddTagFiles(t, idx, server, map[string]string{"scio://tags/critical": "just text\n"})
		arguments := entityArguments("scio://contexts/shop", "Shop")
		arguments["tags"] = []string{"scio://tags/critical"}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), "failed to parse tag file")
		assert.NotContains(t, mustResultText(t, result), "BATCH_VALIDATION_FAILED")
		assert.Equal(t, int32(0), server.wakeCount.Load())
	})
}

func failedItem(itemType, address, reason string) any {
	return map[string]any{"type": itemType, "uri": address, "reason": reason}
}

func TestRemoveTag(t *testing.T) {
	for _, tc := range tagCases() {
		t.Run(tc.entityType, func(t *testing.T) {
			tool := tc.entityType + "_remove_tag"

			t.Run("removes the tag and changes nothing else", func(t *testing.T) {
				tests := []struct {
					name     string
					before   []string
					tag      string
					expected []string
				}{
					{name: "first of two", before: []string{"scio://tags/critical", "scio://tags/open"}, tag: "scio://tags/critical", expected: []string{"scio://tags/open"}},
					{name: "last one leaves an empty list", before: []string{"scio://tags/critical"}, tag: "scio://tags/critical"},
					{name: "uppercase address", before: []string{"scio://tags/critical"}, tag: "scio://tags/CRITICAL"},
					{name: "tag that no longer exists", before: []string{"scio://tags/unknown"}, tag: "scio://tags/unknown"},
					{name: "tag of another context", before: []string{"scio://contexts/bank/tags/a"}, tag: "scio://contexts/bank/tags/a"},
					{name: "text that is not an address", before: []string{"Critical"}, tag: "Critical"},
					{
						name: "tag listed twice", before: []string{"scio://tags/critical", "scio://tags/open", "scio://tags/critical"},
						tag: "scio://tags/critical", expected: []string{"scio://tags/open"},
					},
				}

				for _, remove := range tests {
					t.Run(remove.name, func(t *testing.T) {
						// given
						server := mustTagServer(t, tc.address, tc.file(remove.before...), tc.entityType)
						arguments := tagArguments(tc.address, map[string]any{"tag": remove.tag, "expected_version": 4})
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						require.False(t, result.IsError, mustResultText(t, result))
						assert.JSONEq(t, `{"uri":"`+tc.address+`","version":5,"action":"tag removed"}`, mustResultText(t, result))
						assert.Equal(t, updatedFile(t, tc.file(remove.expected...)), mustReadText(t, server, tc.address))
						assert.Equal(t, int32(1), server.wakeCount.Load())
					})
				}
			})

			t.Run("failure records nothing", func(t *testing.T) {
				failures := append(commonTagFailures(tc), tagFailure{
					name:            "tag not there",
					arguments:       map[string]any{"tag": "scio://tags/critical"},
					expectedCode:    "NOT_FOUND",
					expectedDetails: map[string]any{"entity_type": "tag", "uri": "scio://tags/critical", "entity_uri": tc.address},
				})

				for _, failure := range failures {
					t.Run(failure.name, func(t *testing.T) {
						// given
						file := tc.file("scio://tags/present")
						server := mustTagServer(t, tc.address, file, tc.entityType)
						arguments := tagArguments(tc.address, map[string]any{"expected_version": 4})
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
				server := mustTagServer(t, tc.address, tc.file("scio://tags/critical"), tc.entityType)
				arguments := tagArguments(tc.address, nil)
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

type tagCase struct {
	entityType   string
	address      string
	otherAddress string
	pattern      string
	lastField    string
}

type tagFailure struct {
	name            string
	arguments       map[string]any
	expectedCode    string
	expectedDetails map[string]any
}

func tagCases() []tagCase {
	return []tagCase{
		{
			entityType:   "context",
			address:      "scio://contexts/shop",
			otherAddress: "scio://contexts/shop/domains/pricing",
			pattern:      `^scio://contexts/[a-z0-9][a-z0-9-]*$`,
		},
		{
			entityType:   "domain",
			address:      "scio://contexts/shop/domains/pricing",
			otherAddress: "scio://contexts/shop",
			pattern:      `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*$`,
		},
		{
			entityType:   "concept",
			address:      discountURI,
			otherAddress: "scio://contexts/shop/domains/pricing",
			pattern:      conceptPattern,
			lastField:    "sources:\n" + fileSource,
		},
	}
}

func (tc tagCase) file(tags ...string) string {
	list := "tags: []\n"
	if len(tags) > 0 {
		list = "tags:\n    - " + strings.Join(tags, "\n    - ") + "\n"
	}
	return updateHeader(tc.entityType, tc.address, "name: The Name\n") + list +
		"relations:\n    - type: scio://relations/implements\n      target: scio://contexts/payments\n" +
		tc.lastField + "\n---\nThe text.\n"
}

func updatedFile(t testing.TB, file string) string {
	t.Helper()
	file = mustReplace(t, file, "version: 4\n", "version: 5\n")
	return mustReplace(t, file, "last-update: 2026-02-16T10:00:00Z\n", "last-update: 2026-12-19T09:30:00Z\n")
}

func commonTagFailures(tc tagCase) []tagFailure {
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
			arguments:       map[string]any{"tag": "scio://tags/present", "expected_version": 3},
			expectedCode:    "VERSION_CONFLICT",
			expectedDetails: map[string]any{"expected_version": float64(3), "current_version": float64(4), "entity_uri": tc.address},
		},
	}
}

func tagArguments(address string, changes map[string]any) map[string]any {
	arguments := map[string]any{"uri": address, "tag": "scio://tags/critical"}
	maps.Copy(arguments, changes)
	return arguments
}

func otherTypes(entityType string) []any {
	var others []any
	for _, other := range []string{"context", "domain", "concept"} {
		if other != entityType {
			others = append(others, other)
		}
	}
	return others
}

func tagFile(address string, schema int, allowed string) string {
	return fmt.Sprintf("---\nentity: tag\nschema: %d\nuri: %s\nversion: 1\nallowed-entities: [%s]\n---\nA tag.\n", schema, address, allowed)
}

func mustTagServer(t testing.TB, address, file, entityType string) *testServer {
	t.Helper()
	idx := mustIndex(t)
	server := mustServer(t, idx)
	mustAddFile(t, idx, server, address, file)

	mustAddTagFiles(t, idx, server, tagFiles(entityType))
	return server
}

func tagFiles(entityType string) map[string]string {
	restricted := strings.Trim(fmt.Sprint(otherTypes(entityType)), "[]")
	return map[string]string{
		"scio://tags/critical":               tagFile("scio://tags/critical", 1, entityType),
		"scio://contexts/shop/tags/critical": tagFile("scio://contexts/shop/tags/critical", 1, entityType),
		"scio://contexts/bank/tags/critical": tagFile("scio://contexts/bank/tags/critical", 1, entityType),
		"scio://tags/open":                   tagFile("scio://tags/open", 1, ""),
		"scio://tags/present":                tagFile("scio://tags/present", 1, entityType),
		"scio://tags/newer":                  tagFile("scio://tags/newer", 2, entityType),
		"scio://tags/restricted":             tagFile("scio://tags/restricted", 1, strings.ReplaceAll(restricted, " ", ", ")),
	}
}

// mustEmptyTagServer has the tags of mustTagServer and the parents of the entity, but not the entity.
func mustEmptyTagServer(t testing.TB, tc tagCase) *testServer {
	t.Helper()
	idx := mustIndex(t)
	server := mustServer(t, idx)
	files := tagFiles(tc.entityType)
	if tc.entityType != "context" {
		files["scio://contexts/shop"] = "---\nentity: context\n---\n"
	}
	if tc.entityType == "concept" {
		files["scio://contexts/shop/domains/pricing"] = "---\nentity: domain\n---\n"
	}
	mustAddTagFiles(t, idx, server, files)
	return server
}

// mustAddTagFiles writes the files directly, because storage.SaveFile flushes each one to disk.
func mustAddTagFiles(t testing.TB, idx *index.Index, server *testServer, tags map[string]string) {
	t.Helper()
	var files []storage.EntityFile
	for address, content := range tags {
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
		files = append(files, storage.EntityFile{URI: u, Path: storage.FilePath(u)})
	}
	if err := idx.AddEntities(files); err != nil {
		t.Fatalf("AddEntities: unexpected error: %v", err)
	}
}

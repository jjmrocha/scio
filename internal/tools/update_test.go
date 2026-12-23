package tools_test

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
)

func TestUpdate(t *testing.T) {
	for _, tc := range updateCases() {
		t.Run(tc.tool, func(t *testing.T) {
			t.Run("changes only the given values", func(t *testing.T) {
				for _, change := range tc.changes {
					t.Run(change.name, func(t *testing.T) {
						// given
						idx := mustIndex(t)
						server := mustServer(t, idx)
						mustAddFile(t, idx, server, tc.address, tc.file)
						arguments := updateArguments(tc.address, change.arguments)
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						require.False(t, result.IsError, mustResultText(t, result))
						expected := mustReplace(t, tc.file, "version: 4\n", "version: 5\n")
						expected = mustReplace(t, expected, "last-update: 2026-02-16T10:00:00Z\n", "last-update: 2026-12-19T09:30:00Z\n")
						for _, replacement := range change.replacements {
							expected = mustReplace(t, expected, replacement.old, replacement.new)
						}
						assert.Equal(t, expected, mustResultText(t, result))
						assert.Equal(t, expected, mustReadText(t, server, tc.address))
						assert.Equal(t, int32(1), server.wakeCount.Load())
					})
				}
			})

			t.Run("failure records nothing", func(t *testing.T) {
				failures := []updateFailure{
					{
						name:            "address of another entity type",
						arguments:       map[string]any{"uri": tc.otherAddress, "description": "New text."},
						expectedCode:    "INVALID_URI_FORMAT",
						expectedDetails: map[string]any{"uri": tc.otherAddress, "expected_pattern": tc.pattern},
					},
					{
						name:            "nothing to change",
						arguments:       map[string]any{},
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": tc.parameters, "value": nil, "constraint": "at least one of them must be given"},
					},
					{
						name:            "null description only",
						arguments:       map[string]any{"description": nil},
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": tc.parameters, "value": nil, "constraint": "at least one of them must be given"},
					},
					{
						name:            "blank description",
						arguments:       map[string]any{"description": " \n"},
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": "description", "value": " \n", "constraint": "must not be blank"},
					},
					{
						name:            "description one byte over 1 MiB",
						arguments:       map[string]any{"description": strings.Repeat("a", 1<<20+1)},
						expectedCode:    "VALIDATION_FAILED",
						expectedDetails: map[string]any{"field": "description", "value": float64(1<<20 + 1), "constraint": "must be at most 1048576 bytes"},
					},
					{
						name:            "older version",
						arguments:       map[string]any{"description": "New text.", "expected_version": 3},
						expectedCode:    "VERSION_CONFLICT",
						expectedDetails: map[string]any{"expected_version": float64(3), "current_version": float64(4), "entity_uri": tc.address},
					},
					{
						name:            "version that does not exist yet",
						arguments:       map[string]any{"description": "New text.", "expected_version": 5},
						expectedCode:    "VERSION_CONFLICT",
						expectedDetails: map[string]any{"expected_version": float64(5), "current_version": float64(4), "entity_uri": tc.address},
					},
				}

				for _, failure := range append(failures, tc.failures...) {
					t.Run(failure.name, func(t *testing.T) {
						// given
						idx := mustIndex(t)
						server := mustServer(t, idx)
						mustAddFile(t, idx, server, tc.address, tc.file)
						arguments := updateArguments(tc.address, failure.arguments)
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						assert.True(t, result.IsError)
						toolErr := mustToolError(t, result)
						assert.Equal(t, failure.expectedCode, toolErr.ErrorCode)
						assert.Equal(t, failure.expectedDetails, toolErr.Details)
						assert.Equal(t, tc.file, mustReadText(t, server, tc.address))
						assert.Equal(t, int32(0), server.wakeCount.Load())
					})
				}
			})

			t.Run("unsupported schema", func(t *testing.T) {
				tests := []struct {
					name     string
					header   string
					expected float64
				}{
					{name: "newer schema", header: "schema: 2\n", expected: 2},
					{name: "file without a schema", header: "", expected: 0},
				}

				for _, schema := range tests {
					t.Run(schema.name, func(t *testing.T) {
						// given
						idx := mustIndex(t)
						server := mustServer(t, idx)
						mustAddFile(t, idx, server, tc.address, mustReplace(t, tc.file, "schema: 1\n", schema.header))
						arguments := updateArguments(tc.address, map[string]any{"description": "New text."})
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						assert.True(t, result.IsError)
						toolErr := mustToolError(t, result)
						assert.Equal(t, "SCHEMA_UNSUPPORTED", toolErr.ErrorCode)
						assert.Equal(t, map[string]any{"schema": schema.expected, "supported_versions": []any{float64(1)}}, toolErr.Details)
						assert.Equal(t, int32(0), server.wakeCount.Load())
					})
				}
			})

			t.Run("unknown entity", func(t *testing.T) {
				// given
				server := mustServer(t, mustIndex(t))
				arguments := updateArguments(tc.address, map[string]any{"description": "New text."})
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, "NOT_FOUND", toolErr.ErrorCode)
				assert.Equal(t, map[string]any{"entity_type": tc.entityType, "uri": tc.address}, toolErr.Details)
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})

			t.Run("file with a broken header", func(t *testing.T) {
				// given
				idx := mustIndex(t)
				server := mustServer(t, idx)
				mustAddFile(t, idx, server, tc.address, "just text\n")
				arguments := updateArguments(tc.address, map[string]any{"description": "New text."})
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				assert.Contains(t, mustResultText(t, result), "does not start with YAML frontmatter")
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})

			t.Run("missing required parameter", func(t *testing.T) {
				for _, argument := range []string{"uri", "expected_version"} {
					t.Run(argument, func(t *testing.T) {
						// given
						server := mustServer(t, mustIndex(t))
						arguments := updateArguments(tc.address, map[string]any{"description": "New text."})
						delete(arguments, argument)
						// when
						result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: arguments})
						// then
						require.NoError(t, err)
						assert.True(t, result.IsError)
						assert.Contains(t, mustResultText(t, result), `missing properties: ["`+argument+`"]`)
					})
				}
			})
		})
	}

	t.Run("new name is listed", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		server := mustServer(t, idx)
		mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		arguments := map[string]any{"uri": "scio://contexts/shop", "name": "Online Shop", "expected_version": 1}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "context_update", Arguments: arguments})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.JSONEq(t, mustListJSON(t, "scio://contexts/shop", "Online Shop"), mustReadText(t, server, "scio://contexts"))
	})

	t.Run("uppercase address is converted to lowercase", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		mustCreateTag(t, server, "scio://tags/critical")
		arguments := map[string]any{"uri": "scio://tags/Critical", "description": "New text.", "expected_version": 1}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_update", Arguments: arguments})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError, mustResultText(t, result))
		assert.Equal(t, 2, mustParseTag(t, mustReadText(t, server, "scio://tags/critical")).Version)
	})

	t.Run("repeated update is refused", func(t *testing.T) {
		// given
		server := mustServer(t, mustIndex(t))
		mustCreateTag(t, server, "scio://tags/critical")
		arguments := map[string]any{"uri": "scio://tags/critical", "description": "New text.", "expected_version": 1}
		updated := mustCallTool(t, server, "tag_update", arguments)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_update", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Equal(t, "VERSION_CONFLICT", mustToolError(t, result).ErrorCode)
		assert.Equal(t, updated, mustReadText(t, server, "scio://tags/critical"))
	})

	t.Run("missing file suggests a rebuild", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		server := mustServer(t, idx)
		mustAddFile(t, idx, server, "scio://tags/critical", "")
		require.NoError(t, os.Remove(filepath.Join(server.rootDir, "tags", "critical.md")))
		arguments := map[string]any{"uri": "scio://tags/critical", "description": "New text.", "expected_version": 1}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_update", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), "--rebuild-db")
		assert.Equal(t, int32(0), server.wakeCount.Load())
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		server := mustServer(t, idx)
		require.NoError(t, idx.Close())
		arguments := map[string]any{"uri": "scio://tags/critical", "description": "New text.", "expected_version": 1}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_update", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), "database is closed")
	})
}

type replacement struct {
	old string
	new string
}

type updateChange struct {
	name         string
	arguments    map[string]any
	replacements []replacement
}

type updateFailure struct {
	name            string
	arguments       map[string]any
	expectedCode    string
	expectedDetails map[string]any
}

type updateCase struct {
	tool         string
	entityType   string
	address      string
	otherAddress string
	pattern      string
	parameters   string
	file         string
	changes      []updateChange
	failures     []updateFailure
}

func updateCases() []updateCase {
	const allTypes = "    - context\n    - domain\n    - concept\n"

	newBody := replacement{old: "The old text.\n", new: "The new text.\n"}
	unknownType := func(field string) updateFailure {
		return updateFailure{
			name:         "unknown type in " + field,
			arguments:    map[string]any{field: []string{"policy"}},
			expectedCode: "VALIDATION_FAILED",
			expectedDetails: map[string]any{
				"field": field, "value": "policy", "constraint": "each value must be context, domain or concept",
			},
		}
	}

	cases := []updateCase{
		{
			tool:         "tag_update",
			entityType:   "tag",
			address:      "scio://tags/critical",
			otherAddress: "scio://relations/implements",
			pattern:      tagPattern,
			parameters:   "description, allowed-entities",
			file: updateHeader("tag", "scio://tags/critical", "") +
				"allowed-entities:\n    - concept\n" +
				"broader:\n    - scio://tags/important\n" +
				"narrower:\n    - scio://tags/urgent\n" +
				"\n---\nThe old text.\n",
			changes: []updateChange{
				{name: "description", arguments: map[string]any{"description": "The new text.", "allowed-entities": nil}, replacements: []replacement{newBody}},
				{
					name: "allowed entity types", arguments: map[string]any{"allowed-entities": []string{"Domain", "context"}},
					replacements: []replacement{{old: "entities:\n    - concept\n", new: "entities:\n    - context\n    - domain\n"}},
				},
				{
					name: "empty list allows all types", arguments: map[string]any{"allowed-entities": []string{}},
					replacements: []replacement{{old: "entities:\n    - concept\n", new: "entities:\n" + allTypes}},
				},
			},
			failures: []updateFailure{unknownType("allowed-entities")},
		},
		{
			tool:         "relation_update",
			entityType:   "relation",
			address:      "scio://contexts/shop/relations/implements",
			otherAddress: "scio://tags/critical",
			pattern:      relationPattern,
			parameters:   "description, allowed-source-entities, allowed-target-entities, transitive, symmetric",
			file: updateHeader("relation", "scio://contexts/shop/relations/implements", "") +
				"inverse-of: scio://contexts/shop/relations/implemented-by\n" +
				"allowed-source-entities:\n    - concept\n" +
				"allowed-target-entities:\n    - domain\n" +
				"transitive: true\n" +
				"symmetric: false\n" +
				"\n---\nThe old text.\n",
			changes: []updateChange{
				{name: "description", arguments: map[string]any{"description": "The new text."}, replacements: []replacement{newBody}},
				{
					name: "source types", arguments: map[string]any{"allowed-source-entities": []string{"context"}},
					replacements: []replacement{{old: "source-entities:\n    - concept\n", new: "source-entities:\n    - context\n"}},
				},
				{
					name: "empty source list allows all types", arguments: map[string]any{"allowed-source-entities": []string{}},
					replacements: []replacement{{old: "source-entities:\n    - concept\n", new: "source-entities:\n" + allTypes}},
				},
				{
					name: "target types", arguments: map[string]any{"allowed-target-entities": []string{"concept"}},
					replacements: []replacement{{old: "target-entities:\n    - domain\n", new: "target-entities:\n    - concept\n"}},
				},
				{
					name: "transitive to false", arguments: map[string]any{"transitive": false},
					replacements: []replacement{{old: "transitive: true\n", new: "transitive: false\n"}},
				},
				{
					name: "symmetric to true", arguments: map[string]any{"symmetric": true},
					replacements: []replacement{{old: "symmetric: false\n", new: "symmetric: true\n"}},
				},
			},
			failures: []updateFailure{unknownType("allowed-source-entities"), unknownType("allowed-target-entities")},
		},
	}

	links := "tags:\n    - scio://tags/critical\n" +
		"relations:\n    - type: scio://relations/implements\n      target: scio://contexts/payments\n"

	named := []updateCase{
		{
			tool: "context_update", entityType: "context", address: "scio://contexts/shop",
			otherAddress: "scio://contexts/shop/domains/pricing",
			pattern:      `^scio://contexts/[a-z0-9][a-z0-9-]*$`,
			file:         links,
		},
		{
			tool: "domain_update", entityType: "domain", address: "scio://contexts/shop/domains/pricing",
			otherAddress: "scio://contexts/shop",
			pattern:      `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*$`,
			file:         links,
		},
		{
			tool: "concept_update", entityType: "concept", address: "scio://contexts/shop/domains/pricing/concepts/discount",
			otherAddress: "scio://contexts/shop/domains/pricing",
			pattern:      `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*/concepts/[a-z0-9][a-z0-9-]*$`,
			file:         links + "sources:\n    - type: url\n      href: https://example.com/policy\n",
		},
	}

	for _, tc := range named {
		newName := replacement{old: "name: Old Name\n", new: "name: New Name\n"}
		tc.parameters = "name, description"
		tc.file = updateHeader(tc.entityType, tc.address, "name: Old Name\n") + tc.file + "\n---\nThe old text.\n"
		tc.changes = []updateChange{
			{name: "name", arguments: map[string]any{"name": "New Name", "description": nil}, replacements: []replacement{newName}},
			{name: "description", arguments: map[string]any{"description": "The new text."}, replacements: []replacement{newBody}},
			{
				name: "name and description", arguments: map[string]any{"name": "New Name", "description": "The new text."},
				replacements: []replacement{newName, newBody},
			},
			{name: "same name still raises the version", arguments: map[string]any{"name": "Old Name"}},
		}
		tc.failures = []updateFailure{
			{
				name: "blank name", arguments: map[string]any{"name": ""}, expectedCode: "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "name", "value": "", "constraint": "must not be blank"},
			},
			{
				name: "name of 201 characters", arguments: map[string]any{"name": strings.Repeat("é", 201)}, expectedCode: "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "name", "value": float64(201), "constraint": "must be at most 200 characters"},
			},
		}
		cases = append(cases, tc)
	}

	return cases
}

func updateHeader(entityType, address, nameLine string) string {
	return "---\nentity: " + entityType + "\nschema: 1\nuri: " + address + "\n" + nameLine +
		"version: 4\ncreated: 2026-02-15T10:00:00Z\nlast-update: 2026-02-16T10:00:00Z\n"
}

func updateArguments(address string, changes map[string]any) map[string]any {
	arguments := map[string]any{"uri": address, "expected_version": 4}
	maps.Copy(arguments, changes)
	return arguments
}

func mustReplace(t testing.TB, text, old, replacement string) string {
	t.Helper()
	if strings.Count(text, old) != 1 {
		t.Fatalf("expected %q exactly once in:\n%s", old, text)
	}
	return strings.Replace(text, old, replacement, 1)
}

func mustAddFile(t testing.TB, idx *index.Index, server *testServer, rawURI, content string) {
	t.Helper()
	u, err := uri.Parse(rawURI)
	if err != nil {
		t.Fatalf("uri.Parse(%q): unexpected error: %v", rawURI, err)
	}
	if err := storage.SaveFile(server.rootDir, u, []byte(content)); err != nil {
		t.Fatalf("storage.SaveFile: unexpected error: %v", err)
	}
	if err := idx.AddEntities([]storage.EntityFile{{URI: u, Path: storage.FilePath(u)}}); err != nil {
		t.Fatalf("AddEntities: unexpected error: %v", err)
	}
}

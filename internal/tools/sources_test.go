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

const discountURI = "scio://contexts/shop/domains/pricing/concepts/discount"

const conceptPattern = `^scio://contexts/[a-z0-9][a-z0-9-]*/domains/[a-z0-9][a-z0-9-]*/concepts/[a-z0-9][a-z0-9-]*$`

const (
	fileSource = "    - type: file\n      href: src/pricing/discount.go\n"
	urlSource  = "    - type: url\n      href: https://example.com/policy\n"
)

func TestConceptAddSource(t *testing.T) {
	t.Run("adds the source at the end and changes nothing else", func(t *testing.T) {
		tests := []struct {
			name      string
			before    string
			arguments map[string]any
			expected  string
		}{
			{
				name: "file to an empty list", before: "sources: []\n",
				arguments: map[string]any{"type": "file", "href": "src/pricing/discount.go"},
				expected:  "sources:\n" + fileSource,
			},
			{
				name: "url after a file, with the current version", before: "sources:\n" + fileSource,
				arguments: map[string]any{"type": "url", "href": "https://example.com/policy", "expected_version": 4},
				expected:  "sources:\n" + fileSource + urlSource,
			},
			{
				name: "uppercase type, null version", before: "sources: []\n",
				arguments: map[string]any{"type": "URL", "href": "https://example.com/policy", "expected_version": nil},
				expected:  "sources:\n" + urlSource,
			},
			{
				name: "same path in another case is another source", before: "sources:\n" + fileSource,
				arguments: map[string]any{"type": "file", "href": "src/pricing/Discount.go"},
				expected:  "sources:\n" + fileSource + "    - type: file\n      href: src/pricing/Discount.go\n",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustSourceServer(t, conceptFile(tc.before))
				arguments := sourceArguments(tc.arguments)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_add_source", Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.JSONEq(t, `{"uri":"`+discountURI+`","version":5,"action":"source added"}`, mustResultText(t, result))
				assert.Equal(t, updatedConceptFile(t, tc.expected), mustReadText(t, server, discountURI))
				assert.Equal(t, int32(1), server.wakeCount.Load())
			})
		}
	})

	t.Run("accepts the href", func(t *testing.T) {
		tests := []struct {
			name       string
			sourceType string
			href       string
		}{
			{name: "http address", sourceType: "url", href: "http://example.com"},
			{name: "address with a port, a query and a fragment", sourceType: "url", href: "https://example.com:8080/a?b=1&c=2#d"},
			{name: "file outside the root", sourceType: "file", href: "../src/pricing/discount.go"},
			{name: "file name with spaces and a hash", sourceType: "file", href: "docs/Discount rules #2.md"},
			{name: "exactly 2048 multi-byte characters", sourceType: "file", href: strings.Repeat("é", 2048)},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustSourceServer(t, conceptFile("sources: []\n"))
				arguments := sourceArguments(map[string]any{"type": tc.sourceType, "href": tc.href})
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_add_source", Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.Equal(t, []model.Source{{Type: tc.sourceType, Href: tc.href}}, mustReadSources(t, server))
			})
		}
	})

	t.Run("failure records nothing", func(t *testing.T) {
		const urlFormat = "a full address that starts with http:// or https://"
		const fileFormat = "a relative path, such as docs/architecture.md"

		badFormat := func(name, sourceType, href, format string) sourceFailure {
			return sourceFailure{
				name:            name,
				arguments:       map[string]any{"type": sourceType, "href": href},
				expectedCode:    "INVALID_SOURCE_FORMAT",
				expectedDetails: map[string]any{"source_type": sourceType, "href": href, "expected_format": format},
			}
		}
		badHref := func(name, href string, value any, constraint string) sourceFailure {
			return sourceFailure{
				name:            name,
				arguments:       map[string]any{"href": href},
				expectedCode:    "VALIDATION_FAILED",
				expectedDetails: map[string]any{"field": "href", "value": value, "constraint": constraint},
			}
		}

		tests := append(commonSourceFailures(),
			badHref("blank href", " \t", " \t", "must not be blank"),
			badHref("href with a line feed", "docs/a\n.md", "docs/a\n.md", "must be a single line"),
			badHref("href with a carriage return", "docs/a\r.md", "docs/a\r.md", "must be a single line"),
			badHref("href of 2049 characters", strings.Repeat("é", 2049), float64(2049), "must be at most 2048 characters"),
			badFormat("address without a scheme", "url", "example.com/policy", urlFormat),
			badFormat("address with another scheme", "url", "ftp://example.com/policy", urlFormat),
			badFormat("script address", "url", "javascript:alert(1)", urlFormat),
			badFormat("address without a host", "url", "https:///policy", urlFormat),
			badFormat("absolute path", "file", "/etc/hosts", fileFormat),
			badFormat("absolute path with a backslash", "file", `\\server\docs`, fileFormat),
			badFormat("web address as a file", "file", "https://example.com/policy", fileFormat),
			sourceFailure{
				name:            "source already there",
				arguments:       map[string]any{"type": "File"},
				expectedCode:    "DUPLICATE_SOURCE",
				expectedDetails: map[string]any{"source_type": "file", "href": "src/pricing/discount.go", "entity_uri": discountURI},
			},
			sourceFailure{
				name:            "source already there, with the current version",
				arguments:       map[string]any{"expected_version": 4},
				expectedCode:    "DUPLICATE_SOURCE",
				expectedDetails: map[string]any{"source_type": "file", "href": "src/pricing/discount.go", "entity_uri": discountURI},
			},
		)

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				file := conceptFile("sources:\n" + fileSource)
				server := mustSourceServer(t, file)
				arguments := sourceArguments(tc.arguments)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_add_source", Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, tc.expectedCode, toolErr.ErrorCode)
				assert.Equal(t, tc.expectedDetails, toolErr.Details)
				assert.Equal(t, file, mustReadText(t, server, discountURI))
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})
		}
	})

	t.Run("unsupported schema is refused without a version", func(t *testing.T) {
		// given
		server := mustSourceServer(t, mustReplace(t, conceptFile("sources: []\n"), "schema: 1\n", "schema: 2\n"))
		arguments := sourceArguments(nil)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_add_source", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Equal(t, "SCHEMA_UNSUPPORTED", mustToolError(t, result).ErrorCode)
	})

	t.Run("adds at the same time without a version keep every source", func(t *testing.T) {
		// given
		const count = 8
		server := mustSourceServer(t, conceptFile("sources: []\n"))
		texts := make(chan string, count)
		var expected []model.Source
		// when
		for i := range count {
			href := fmt.Sprintf("docs/%d.md", i)
			expected = append(expected, model.Source{Type: "file", Href: href})
			go func() {
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{
					Name: "concept_add_source", Arguments: sourceArguments(map[string]any{"href": href}),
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
		assert.ElementsMatch(t, expected, mustReadSources(t, server))
	})
}

func TestConceptCreateWithSources(t *testing.T) {
	t.Run("creates the concept with its sources in order", func(t *testing.T) {
		tests := []struct {
			name     string
			sources  any
			expected string
		}{
			{name: "null", sources: nil, expected: "sources: []\n"},
			{name: "empty list", sources: []any{}, expected: "sources: []\n"},
			{
				name:     "file and url, uppercase type",
				sources:  []any{sourceItem("FILE", "src/pricing/discount.go"), sourceItem("url", "https://example.com/policy")},
				expected: "sources:\n" + fileSource + urlSource,
			},
			{
				name:     "same href with another type or case is another source",
				sources:  []any{sourceItem("file", "docs/a.md"), sourceItem("file", "docs/A.md")},
				expected: "sources:\n    - type: file\n      href: docs/a.md\n    - type: file\n      href: docs/A.md\n",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustPricingServer(t)
				before := server.wakeCount.Load()
				arguments := entityArguments(discountURI, "Discount")
				arguments["sources"] = tc.sources
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_create", Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.Contains(t, mustResultText(t, result), "\nversion: 1\n")
				assert.Contains(t, mustResultText(t, result), "\nrelations: []\n"+tc.expected+"\n---\n")
				assert.Equal(t, mustResultText(t, result), mustReadText(t, server, discountURI))
				assert.Equal(t, before+1, server.wakeCount.Load())
			})
		}
	})

	t.Run("reports every wrong source and creates nothing", func(t *testing.T) {
		// given
		server := mustPricingServer(t)
		before := server.wakeCount.Load()
		long := strings.Repeat("é", 2049)
		arguments := entityArguments(discountURI, "Discount")
		arguments["sources"] = []any{
			sourceItem("file", "docs/a.md"),
			sourceItem("page", "docs/b.md"),
			sourceItem("url", "example.com"),
			sourceItem("file", "/etc/hosts"),
			sourceItem("file", " "),
			sourceItem("file", long),
			sourceItem("File", "docs/a.md"),
		}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		toolErr := mustToolError(t, result)
		assert.Equal(t, "BATCH_VALIDATION_FAILED", toolErr.ErrorCode)
		item := func(href, reason string) any { return map[string]any{"type": "source", "uri": href, "reason": reason} }
		assert.Equal(t, map[string]any{
			"entity_uri": discountURI,
			"failed_items": []any{
				item("docs/b.md", "invalid type: must be file or url"),
				item("example.com", `"example.com" is not a valid url source: it must be a full address that starts with http:// or https://`),
				item("/etc/hosts", `"/etc/hosts" is not a valid file source: it must be a relative path, such as docs/architecture.md`),
				item(" ", "invalid href: must not be blank"),
				item(strings.Repeat("é", 100)+"...", "invalid href: must be at most 2048 characters"),
				item("docs/a.md", "the list has this source more than once"),
			},
		}, toolErr.Details)
		assert.JSONEq(t, `[]`, mustReadText(t, server, "scio://contexts/shop/domains/pricing/concepts"))
		assert.Equal(t, before, server.wakeCount.Load())
	})

	t.Run("wrong name is reported before the sources", func(t *testing.T) {
		// given
		server := mustPricingServer(t)
		arguments := entityArguments(discountURI, " ")
		arguments["sources"] = []any{sourceItem("page", "docs/b.md")}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Equal(t, "VALIDATION_FAILED", mustToolError(t, result).ErrorCode)
	})

	t.Run("source without an href", func(t *testing.T) {
		// given
		server := mustPricingServer(t)
		arguments := entityArguments(discountURI, "Discount")
		arguments["sources"] = []any{map[string]any{"type": "file"}}
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), `missing properties: ["href"]`)
	})

	t.Run("source from the create call can be removed", func(t *testing.T) {
		// given
		server := mustPricingServer(t)
		arguments := entityArguments(discountURI, "Discount")
		arguments["sources"] = []any{sourceItem("file", "docs/a.md"), sourceItem("file", "docs/b.md")}
		mustCallTool(t, server, "concept_create", arguments)
		// when
		mustCallTool(t, server, "concept_remove_source", map[string]any{"uri": discountURI, "type": "file", "href": "docs/a.md", "expected_version": 1})
		// then
		assert.Equal(t, []model.Source{{Type: "file", Href: "docs/b.md"}}, mustReadSources(t, server))
	})
}

func sourceItem(sourceType, href string) map[string]any {
	return map[string]any{"type": sourceType, "href": href}
}

func mustPricingServer(t testing.TB) *testServer {
	t.Helper()
	server := mustServer(t, mustIndex(t))
	mustCallTool(t, server, "context_create", entityArguments("scio://contexts/shop", "Shop"))
	mustCallTool(t, server, "domain_create", entityArguments("scio://contexts/shop/domains/pricing", "Pricing"))
	return server
}

func TestConceptRemoveSource(t *testing.T) {
	t.Run("removes the source and changes nothing else", func(t *testing.T) {
		tests := []struct {
			name      string
			before    string
			arguments map[string]any
			expected  string
		}{
			{name: "first of two", before: "sources:\n" + fileSource + urlSource, expected: "sources:\n" + urlSource},
			{name: "last one leaves an empty list", before: "sources:\n" + fileSource, expected: "sources: []\n"},
			{name: "uppercase type", before: "sources:\n" + fileSource, arguments: map[string]any{"type": "FILE"}, expected: "sources: []\n"},
			{name: "source listed twice", before: "sources:\n" + fileSource + urlSource + fileSource, expected: "sources:\n" + urlSource},
			{
				name: "bad href written by hand", before: "sources:\n    - type: url\n      href: example.com\n",
				arguments: map[string]any{"type": "url", "href": "example.com"}, expected: "sources: []\n",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				server := mustSourceServer(t, conceptFile(tc.before))
				arguments := sourceArguments(map[string]any{"expected_version": 4})
				maps.Copy(arguments, tc.arguments)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_remove_source", Arguments: arguments})
				// then
				require.NoError(t, err)
				require.False(t, result.IsError, mustResultText(t, result))
				assert.JSONEq(t, `{"uri":"`+discountURI+`","version":5,"action":"source removed"}`, mustResultText(t, result))
				assert.Equal(t, updatedConceptFile(t, tc.expected), mustReadText(t, server, discountURI))
				assert.Equal(t, int32(1), server.wakeCount.Load())
			})
		}
	})

	t.Run("failure records nothing", func(t *testing.T) {
		missing := func(name, sourceType, href string) sourceFailure {
			return sourceFailure{
				name:         name,
				arguments:    map[string]any{"type": sourceType, "href": href},
				expectedCode: "NOT_FOUND",
				expectedDetails: map[string]any{
					"entity_type": "source", "source_type": sourceType, "href": href, "entity_uri": discountURI,
				},
			}
		}

		tests := append(commonSourceFailures(),
			missing("unknown href", "file", "docs/other.md"),
			missing("same href with the other type", "url", "src/pricing/discount.go"),
			missing("href in another case", "file", "src/pricing/Discount.go"),
			sourceFailure{
				name:            "older version is reported before an unknown source",
				arguments:       map[string]any{"href": "docs/other.md", "expected_version": 3},
				expectedCode:    "VERSION_CONFLICT",
				expectedDetails: map[string]any{"expected_version": float64(3), "current_version": float64(4), "entity_uri": discountURI},
			},
		)

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				file := conceptFile("sources:\n" + fileSource)
				server := mustSourceServer(t, file)
				arguments := sourceArguments(map[string]any{"expected_version": 4})
				maps.Copy(arguments, tc.arguments)
				// when
				result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_remove_source", Arguments: arguments})
				// then
				require.NoError(t, err)
				assert.True(t, result.IsError)
				toolErr := mustToolError(t, result)
				assert.Equal(t, tc.expectedCode, toolErr.ErrorCode)
				assert.Equal(t, tc.expectedDetails, toolErr.Details)
				assert.Equal(t, file, mustReadText(t, server, discountURI))
				assert.Equal(t, int32(0), server.wakeCount.Load())
			})
		}
	})

	t.Run("version is required", func(t *testing.T) {
		// given
		server := mustSourceServer(t, conceptFile("sources:\n"+fileSource))
		arguments := sourceArguments(nil)
		// when
		result, err := server.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "concept_remove_source", Arguments: arguments})
		// then
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, mustResultText(t, result), `missing properties: ["expected_version"]`)
	})
}

type sourceFailure struct {
	name            string
	arguments       map[string]any
	expectedCode    string
	expectedDetails map[string]any
}

func commonSourceFailures() []sourceFailure {
	const domain = "scio://contexts/shop/domains/pricing"
	const unknown = "scio://contexts/shop/domains/pricing/concepts/other"

	return []sourceFailure{
		{
			name:            "address of another entity type",
			arguments:       map[string]any{"uri": domain},
			expectedCode:    "INVALID_URI_FORMAT",
			expectedDetails: map[string]any{"uri": domain, "expected_pattern": conceptPattern},
		},
		{
			name:            "unknown type",
			arguments:       map[string]any{"type": "Book"},
			expectedCode:    "VALIDATION_FAILED",
			expectedDetails: map[string]any{"field": "type", "value": "Book", "constraint": "must be file or url"},
		},
		{
			name:            "unknown concept",
			arguments:       map[string]any{"uri": unknown},
			expectedCode:    "NOT_FOUND",
			expectedDetails: map[string]any{"entity_type": "concept", "uri": unknown},
		},
		{
			name:            "older version",
			arguments:       map[string]any{"expected_version": 3},
			expectedCode:    "VERSION_CONFLICT",
			expectedDetails: map[string]any{"expected_version": float64(3), "current_version": float64(4), "entity_uri": discountURI},
		},
	}
}

func sourceArguments(changes map[string]any) map[string]any {
	arguments := map[string]any{"uri": discountURI, "type": "file", "href": "src/pricing/discount.go"}
	maps.Copy(arguments, changes)
	return arguments
}

func conceptFile(sources string) string {
	return updateHeader("concept", discountURI, "name: Discount\n") +
		"tags:\n    - scio://tags/critical\n" +
		"relations:\n    - type: scio://relations/implements\n      target: scio://contexts/payments\n" +
		sources + "\n---\nThe text.\n"
}

func updatedConceptFile(t testing.TB, sources string) string {
	t.Helper()
	file := mustReplace(t, conceptFile(sources), "version: 4\n", "version: 5\n")
	return mustReplace(t, file, "last-update: 2026-02-16T10:00:00Z\n", "last-update: 2026-12-19T09:30:00Z\n")
}

func mustSourceServer(t testing.TB, file string) *testServer {
	t.Helper()
	idx := mustIndex(t)
	server := mustServer(t, idx)
	mustAddFile(t, idx, server, discountURI, file)
	return server
}

func mustReadSources(t testing.TB, server *testServer) []model.Source {
	t.Helper()
	concept, err := model.ParseConcept(mustReadText(t, server, discountURI))
	if err != nil {
		t.Fatalf("model.ParseConcept: unexpected error: %v", err)
	}
	return concept.Sources
}

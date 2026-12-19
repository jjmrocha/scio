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

const globalTagPattern = `^scio://tags/[a-z0-9][a-z0-9-]*$`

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
				name:            "context tag address",
				argument:        "uri",
				value:           "scio://contexts/shop/tags/local",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://contexts/shop/tags/local", "expected_pattern": globalTagPattern},
			},
			{
				name:            "concept address",
				argument:        "uri",
				value:           "scio://contexts/shop/domains/rules/concepts/discount",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://contexts/shop/domains/rules/concepts/discount", "expected_pattern": globalTagPattern},
			},
			{
				name:            "plain word instead of an address",
				argument:        "uri",
				value:           "critical",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "critical", "expected_pattern": globalTagPattern},
			},
			{
				name:            "slug with an underscore",
				argument:        "uri",
				value:           "scio://tags/business_rule",
				expectedCode:    "INVALID_URI_FORMAT",
				expectedDetails: map[string]any{"uri": "scio://tags/business_rule", "expected_pattern": globalTagPattern},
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

func TestRegister(t *testing.T) {
	// given
	server := mustServer(t, mustIndex(t))
	// when
	result, err := server.session.ListTools(t.Context(), nil)
	// then
	require.NoError(t, err)
	require.Len(t, result.Tools, 1)
	tool := result.Tools[0]
	assert.Equal(t, "tag_create", tool.Name)
	assert.Equal(t, "Create Tag", tool.Title)
	require.NotNil(t, tool.Annotations)
	assert.Equal(t, new(false), tool.Annotations.DestructiveHint)
	assert.Equal(t, new(false), tool.Annotations.OpenWorldHint)
}

type testServer struct {
	session   *mcp.ClientSession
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
	resources.Register(server, idx, t.TempDir())
	tools.Register(server, idx, func() { wakeCount.Add(1) }, func() time.Time { return fixedNow })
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

	return &testServer{session: session, wakeCount: wakeCount}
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

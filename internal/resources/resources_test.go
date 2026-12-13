package resources_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/resources"
	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
)

func TestRegister(t *testing.T) {
	t.Run("reads each kind of entity", func(t *testing.T) {
		tests := []struct {
			name   string
			rawURI string
			path   string
		}{
			{name: "global tag", rawURI: "scio://tags/critical", path: "tags/critical.md"},
			{name: "global relation type", rawURI: "scio://relations/implements", path: "relations/implements.md"},
			{name: "context", rawURI: "scio://contexts/shop", path: "contexts/shop/context.md"},
			{name: "context tag", rawURI: "scio://contexts/shop/tags/local", path: "contexts/shop/tags/local.md"},
			{name: "context relation type", rawURI: "scio://contexts/shop/relations/owns", path: "contexts/shop/relations/owns.md"},
			{name: "domain", rawURI: "scio://contexts/shop/domains/rules", path: "contexts/shop/domains/rules/domain.md"},
			{name: "concept", rawURI: "scio://contexts/shop/domains/rules/concepts/discount", path: "contexts/shop/domains/rules/discount.md"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				root := t.TempDir()
				content := "---\nuri: " + tc.rawURI + "\n---\nBody of " + tc.name + ".\n"
				mustWriteFile(t, root, tc.path, content)
				idx := mustIndex(t, storage.EntityFile{URI: mustParseURI(t, tc.rawURI), Path: tc.path})
				session := mustConnect(t, idx, root)
				// when
				result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: tc.rawURI})
				// then
				require.NoError(t, err)
				require.Len(t, result.Contents, 1)
				assert.Equal(t, content, result.Contents[0].Text)
				assert.Equal(t, tc.rawURI, result.Contents[0].URI)
				assert.Equal(t, "text/markdown", result.Contents[0].MIMEType)
			})
		}
	})

	t.Run("entity whose file is not written yet returns the pending content", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		content := "---\nuri: scio://tags/critical\n---\nNew body.\n"
		idx := mustIndexAt(t, path, storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"})
		mustAddPendingWrite(t, path, "scio://tags/critical", content)
		session := mustConnect(t, idx, t.TempDir())
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags/critical"})
		// then
		require.NoError(t, err)
		require.Len(t, result.Contents, 1)
		assert.Equal(t, content, result.Contents[0].Text)
		assert.Equal(t, "text/markdown", result.Contents[0].MIMEType)
	})

	t.Run("address that is not indexed", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		session := mustConnect(t, idx, t.TempDir())
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags/critical"})
		// then
		assert.ErrorContains(t, err, "Resource not found")
		assert.Nil(t, result)
	})

	t.Run("address that breaks the slug rule", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		session := mustConnect(t, idx, t.TempDir())
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags/Critical"})
		// then
		assert.ErrorContains(t, err, "Resource not found")
		assert.Nil(t, result)
	})

	t.Run("indexed entity whose file was deleted", func(t *testing.T) {
		// given
		idx := mustIndex(t, storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"})
		session := mustConnect(t, idx, t.TempDir())
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags/critical"})
		// then
		assert.ErrorContains(t, err, "--rebuild-db")
		assert.Nil(t, result)
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		session := mustConnect(t, idx, t.TempDir())
		require.NoError(t, idx.Close())
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags/critical"})
		// then
		assert.ErrorContains(t, err, "database is closed")
		assert.Nil(t, result)
	})

	t.Run("lists each collection", func(t *testing.T) {
		idx := mustIndex(t, oneOfEachKind(t)...)
		session := mustConnect(t, idx, t.TempDir())

		tests := []struct {
			name       string
			collection string
			expected   string
		}{
			{name: "global tags", collection: "scio://tags", expected: `[{"uri":"scio://tags/critical"}]`},
			{name: "global relation types", collection: "scio://relations", expected: `[{"uri":"scio://relations/implements"}]`},
			{name: "contexts", collection: "scio://contexts", expected: `[{"uri":"scio://contexts/shop","name":"Shop"}]`},
			{name: "context tags", collection: "scio://contexts/shop/tags", expected: `[{"uri":"scio://contexts/shop/tags/local"}]`},
			{name: "context relation types", collection: "scio://contexts/shop/relations", expected: `[{"uri":"scio://contexts/shop/relations/owns"}]`},
			{name: "domains", collection: "scio://contexts/shop/domains", expected: `[{"uri":"scio://contexts/shop/domains/rules","name":"Rules"}]`},
			{
				name:       "concepts",
				collection: "scio://contexts/shop/domains/rules/concepts",
				expected:   `[{"uri":"scio://contexts/shop/domains/rules/concepts/discount","name":"Discount"}]`,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				params := &mcp.ReadResourceParams{URI: tc.collection}
				// when
				result, err := session.ReadResource(t.Context(), params)
				// then
				require.NoError(t, err)
				require.Len(t, result.Contents, 1)
				assert.JSONEq(t, tc.expected, result.Contents[0].Text)
				assert.Equal(t, tc.collection, result.Contents[0].URI)
				assert.Equal(t, "application/json", result.Contents[0].MIMEType)
			})
		}
	})

	t.Run("existing context without domains gives an empty list", func(t *testing.T) {
		// given
		idx := mustIndex(t, storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"})
		session := mustConnect(t, idx, t.TempDir())
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://contexts/shop/domains"})
		// then
		require.NoError(t, err)
		require.Len(t, result.Contents, 1)
		assert.Equal(t, "[]", result.Contents[0].Text)
	})

	t.Run("collection whose parent does not exist", func(t *testing.T) {
		tests := []struct {
			name       string
			collection string
		}{
			{name: "missing context", collection: "scio://contexts/nope/domains"},
			{name: "missing domain", collection: "scio://contexts/shop/domains/nope/concepts"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				idx := mustIndex(t, storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"})
				session := mustConnect(t, idx, t.TempDir())
				// when
				result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: tc.collection})
				// then
				assert.ErrorContains(t, err, "Resource not found")
				assert.Nil(t, result)
			})
		}
	})

	t.Run("collection that breaks the slug rule", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		session := mustConnect(t, idx, t.TempDir())
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://contexts/Shop/domains"})
		// then
		assert.ErrorContains(t, err, "Resource not found")
		assert.Nil(t, result)
	})

	t.Run("collection on a closed index", func(t *testing.T) {
		// given
		idx := mustIndex(t)
		session := mustConnect(t, idx, t.TempDir())
		require.NoError(t, idx.Close())
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags"})
		// then
		assert.ErrorContains(t, err, "database is closed")
		assert.Nil(t, result)
	})

	t.Run("every entity and collection reaches the right handler", func(t *testing.T) {
		root := t.TempDir()
		entities := oneOfEachKind(t)
		for _, e := range entities {
			mustWriteFile(t, root, e.Path, "---\nuri: "+e.URI.Raw+"\n---\n")
		}
		idx := mustIndex(t, entities...)
		session := mustConnect(t, idx, root)

		tests := []struct {
			address          string
			expectedMIMEType string
		}{
			{address: "scio://tags/critical", expectedMIMEType: "text/markdown"},
			{address: "scio://relations/implements", expectedMIMEType: "text/markdown"},
			{address: "scio://contexts/shop", expectedMIMEType: "text/markdown"},
			{address: "scio://contexts/shop/tags/local", expectedMIMEType: "text/markdown"},
			{address: "scio://contexts/shop/relations/owns", expectedMIMEType: "text/markdown"},
			{address: "scio://contexts/shop/domains/rules", expectedMIMEType: "text/markdown"},
			{address: "scio://contexts/shop/domains/rules/concepts/discount", expectedMIMEType: "text/markdown"},
			{address: "scio://tags", expectedMIMEType: "application/json"},
			{address: "scio://relations", expectedMIMEType: "application/json"},
			{address: "scio://contexts", expectedMIMEType: "application/json"},
			{address: "scio://contexts/shop/tags", expectedMIMEType: "application/json"},
			{address: "scio://contexts/shop/relations", expectedMIMEType: "application/json"},
			{address: "scio://contexts/shop/domains", expectedMIMEType: "application/json"},
			{address: "scio://contexts/shop/domains/rules/concepts", expectedMIMEType: "application/json"},
		}

		for _, tc := range tests {
			t.Run(tc.address, func(t *testing.T) {
				// given
				params := &mcp.ReadResourceParams{URI: tc.address}
				// when
				result, err := session.ReadResource(t.Context(), params)
				// then
				require.NoError(t, err)
				require.Len(t, result.Contents, 1)
				assert.Equal(t, tc.expectedMIMEType, result.Contents[0].MIMEType)
			})
		}
	})
}

func oneOfEachKind(t testing.TB) []storage.EntityFile {
	t.Helper()
	return []storage.EntityFile{
		{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
		{URI: mustParseURI(t, "scio://relations/implements"), Path: "relations/implements.md"},
		{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"},
		{URI: mustParseURI(t, "scio://contexts/shop/tags/local"), Path: "contexts/shop/tags/local.md"},
		{URI: mustParseURI(t, "scio://contexts/shop/relations/owns"), Path: "contexts/shop/relations/owns.md"},
		{URI: mustParseURI(t, "scio://contexts/shop/domains/rules"), Name: "Rules", Path: "contexts/shop/domains/rules/domain.md"},
		{URI: mustParseURI(t, "scio://contexts/shop/domains/rules/concepts/discount"), Name: "Discount", Path: "contexts/shop/domains/rules/discount.md"},
	}
}

func mustIndex(t testing.TB, entities ...storage.EntityFile) *index.Index {
	t.Helper()
	return mustIndexAt(t, ":memory:", entities...)
}

func mustAddPendingWrite(t testing.TB, path, rawURI, content string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open(%q): unexpected error: %v", path, err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec("INSERT INTO outbox (entity_uri, file_path, operation, file_content) VALUES (?, '', 'write', ?)", rawURI, content); err != nil {
		t.Fatalf("adding an outbox entry: unexpected error: %v", err)
	}
}

func mustIndexAt(t testing.TB, path string, entities ...storage.EntityFile) *index.Index {
	t.Helper()
	idx, err := index.Open(path)
	if err != nil {
		t.Fatalf("index.Open: unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = idx.Close() })
	if err := idx.AddEntities(entities); err != nil {
		t.Fatalf("idx.AddEntities: unexpected error: %v", err)
	}
	return idx
}

func mustConnect(t testing.TB, idx *index.Index, rootDir string) *mcp.ClientSession {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "scio-test", Version: "v0"}, nil)
	resources.Register(server, idx, rootDir)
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
	return session
}

func mustParseURI(t testing.TB, raw string) *uri.URI {
	t.Helper()
	u, err := uri.Parse(raw)
	if err != nil {
		t.Fatalf("uri.Parse(%q): unexpected error: %v", raw, err)
	}
	return u
}

func mustWriteFile(t testing.TB, rootDir, relPath, content string) {
	t.Helper()
	fileName := filepath.Join(rootDir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fileName), 0o750); err != nil {
		t.Fatalf("creating the folder for %s: unexpected error: %v", relPath, err)
	}
	if err := os.WriteFile(fileName, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: unexpected error: %v", relPath, err)
	}
}

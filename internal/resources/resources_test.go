package resources_test

import (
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
}

func mustIndex(t testing.TB, entities ...storage.EntityFile) *index.Index {
	t.Helper()
	idx, err := index.Open(":memory:")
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

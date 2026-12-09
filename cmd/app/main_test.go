package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	t.Run("completes the handshake and creates the root folders and index", func(t *testing.T) {
		// given
		root := filepath.Join(t.TempDir(), "knowledge")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
		// when
		result, err := client.Connect(t.Context(), clientTransport, nil)
		// then
		require.NoError(t, err)
		assert.Equal(t, "scio", result.InitializeResult().ServerInfo.Name)
		for _, name := range []string{"tags", "relations", "contexts", "knowledge.db"} {
			_, statErr := os.Stat(filepath.Join(root, name))
			assert.NoError(t, statErr, name)
		}
		require.NoError(t, result.Close())
		assert.NoError(t, <-done)
	})

	t.Run("returns no error when the client disconnects", func(t *testing.T) {
		// given
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), t.TempDir(), serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		closeErr := session.Close()
		// then
		assert.NoError(t, closeErr)
		assert.NoError(t, <-done)
	})

	t.Run("returns no error when the context is cancelled", func(t *testing.T) {
		// given
		ctx, cancel := context.WithCancel(t.Context())
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(ctx, t.TempDir(), serverTransport)
		session := mustConnect(t, clientTransport)
		t.Cleanup(func() { _ = session.Close() })
		// when
		cancel()
		// then
		assert.NoError(t, <-done)
	})

	t.Run("returns an error when the root is a file", func(t *testing.T) {
		// given
		root := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(root, []byte("not a folder"), 0o600))
		serverTransport, _ := mcp.NewInMemoryTransports()
		// when
		err := run(t.Context(), root, serverTransport)
		// then
		assert.Error(t, err)
	})
}

func startRun(ctx context.Context, root string, transport mcp.Transport) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, root, transport)
	}()
	return done
}

func mustConnect(t testing.TB, transport mcp.Transport) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
	session, err := client.Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatalf("client.Connect: unexpected error: %v", err)
	}
	return session
}

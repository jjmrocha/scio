package index_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
)

var expectedTables = []string{
	"outbox",
	"entities",
	"entity_tags",
	"entity_relations",
	"tag_broader",
	"tag_allowed_entities",
	"relation_constraints",
	"relation_allowed_src",
	"relation_allowed_tgt",
}

func TestOpen(t *testing.T) {
	t.Run("creates every index table in a new file", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		// when
		result, err := index.Open(path)
		// then
		require.NoError(t, err)
		require.NoError(t, result.Close())
		assert.ElementsMatch(t, expectedTables, mustTableNames(t, path))
	})

	t.Run("new file uses write-ahead logging", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		// when
		result, err := index.Open(path)
		// then
		require.NoError(t, err)
		require.NoError(t, result.Close())
		assert.Equal(t, "wal", mustJournalMode(t, path))
	})

	t.Run("opens an existing file", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		first, err := index.Open(path)
		require.NoError(t, err)
		require.NoError(t, first.Close())
		// when
		result, err := index.Open(path)
		// then
		require.NoError(t, err)
		require.NoError(t, result.Close())
		assert.ElementsMatch(t, expectedTables, mustTableNames(t, path))
	})

	t.Run("file in a missing folder", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "missing", "knowledge.db")
		// when
		result, err := index.Open(path)
		// then
		assert.Error(t, err)
		assert.Nil(t, result)
	})

	t.Run("in-memory database", func(t *testing.T) {
		// given
		path := ":memory:"
		// when
		result, err := index.Open(path)
		// then
		require.NoError(t, err)
		assert.NoError(t, result.Close())
	})
}

func mustOpenDB(t testing.TB, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open(%q): unexpected error: %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustTableNames(t testing.TB, path string) []string {
	t.Helper()
	db := mustOpenDB(t, path)

	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
	if err != nil {
		t.Fatalf("reading table names: unexpected error: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("reading table name: unexpected error: %v", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading table names: unexpected error: %v", err)
	}
	return names
}

func mustJournalMode(t testing.TB, path string) string {
	t.Helper()
	db := mustOpenDB(t, path)

	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("reading journal mode: unexpected error: %v", err)
	}
	return mode
}

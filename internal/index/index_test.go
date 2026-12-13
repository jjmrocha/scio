package index_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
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

func TestAddEntities(t *testing.T) {
	t.Run("records each entity", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		entities := []storage.EntityFile{
			{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
			{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"},
		}
		// when
		err := idx.AddEntities(entities)
		// then
		assert.NoError(t, err)
		require.NoError(t, idx.Close())
		expected := []entityRow{
			{uri: "scio://tags/critical", entityType: "tag", path: "tags/critical.md"},
			{uri: "scio://contexts/shop", entityType: "context", name: sql.NullString{String: "Shop", Valid: true}, path: "contexts/shop/context.md"},
		}
		assert.ElementsMatch(t, expected, mustEntityRows(t, path))
	})

	t.Run("empty list records nothing", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		entities := []storage.EntityFile{}
		// when
		err := idx.AddEntities(entities)
		// then
		assert.NoError(t, err)
		require.NoError(t, idx.Close())
		assert.Empty(t, mustEntityRows(t, path))
	})

	t.Run("same address twice records nothing", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		entities := []storage.EntityFile{
			{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
			{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
		}
		// when
		err := idx.AddEntities(entities)
		// then
		assert.ErrorContains(t, err, "scio://tags/critical")
		require.NoError(t, idx.Close())
		assert.Empty(t, mustEntityRows(t, path))
	})
}

type entityRow struct {
	uri        string
	entityType string
	name       sql.NullString
	path       string
}

func mustOpen(t testing.TB, path string) *index.Index {
	t.Helper()
	idx, err := index.Open(path)
	if err != nil {
		t.Fatalf("index.Open(%q): unexpected error: %v", path, err)
	}
	return idx
}

func mustParseURI(t testing.TB, raw string) *uri.URI {
	t.Helper()
	u, err := uri.Parse(raw)
	if err != nil {
		t.Fatalf("uri.Parse(%q): unexpected error: %v", raw, err)
	}
	return u
}

func mustEntityRows(t testing.TB, path string) []entityRow {
	t.Helper()
	db := mustOpenDB(t, path)

	rows, err := db.Query("SELECT uri, entity_type, name, file_path FROM entities")
	if err != nil {
		t.Fatalf("reading entities: unexpected error: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var result []entityRow
	for rows.Next() {
		var row entityRow
		if err := rows.Scan(&row.uri, &row.entityType, &row.name, &row.path); err != nil {
			t.Fatalf("reading an entity: unexpected error: %v", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading entities: unexpected error: %v", err)
	}
	return result
}

func TestEntityPath(t *testing.T) {
	t.Run("indexed address returns its path", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		t.Cleanup(func() { _ = idx.Close() })
		u := mustParseURI(t, "scio://tags/critical")
		require.NoError(t, idx.AddEntities([]storage.EntityFile{{URI: u, Path: "tags/critical.md"}}))
		// when
		result, found, err := idx.EntityPath(u)
		// then
		assert.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, "tags/critical.md", result)
	})

	t.Run("address that is not indexed", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		t.Cleanup(func() { _ = idx.Close() })
		u := mustParseURI(t, "scio://tags/critical")
		// when
		result, found, err := idx.EntityPath(u)
		// then
		assert.NoError(t, err)
		assert.False(t, found)
		assert.Empty(t, result)
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		require.NoError(t, idx.Close())
		u := mustParseURI(t, "scio://tags/critical")
		// when
		result, found, err := idx.EntityPath(u)
		// then
		assert.Error(t, err)
		assert.False(t, found)
		assert.Empty(t, result)
	})
}

func TestListEntities(t *testing.T) {
	t.Run("each collection returns only its own members, sorted", func(t *testing.T) {
		idx := mustOpen(t, ":memory:")
		t.Cleanup(func() { _ = idx.Close() })
		entities := []storage.EntityFile{
			{URI: mustParseURI(t, "scio://tags/urgent"), Path: "tags/urgent.md"},
			{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
			{URI: mustParseURI(t, "scio://relations/implements"), Path: "relations/implements.md"},
			{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"},
			{URI: mustParseURI(t, "scio://contexts/billing"), Name: "Billing", Path: "contexts/billing/context.md"},
			{URI: mustParseURI(t, "scio://contexts/shop/tags/local"), Path: "contexts/shop/tags/local.md"},
			{URI: mustParseURI(t, "scio://contexts/shop/relations/owns"), Path: "contexts/shop/relations/owns.md"},
			{URI: mustParseURI(t, "scio://contexts/shop/domains/rules"), Name: "Rules", Path: "contexts/shop/domains/rules/domain.md"},
			{URI: mustParseURI(t, "scio://contexts/shop/domains/rules/concepts/discount"), Name: "Discount", Path: "contexts/shop/domains/rules/discount.md"},
			{URI: mustParseURI(t, "scio://contexts/billing/domains/invoices"), Name: "Invoices", Path: "contexts/billing/domains/invoices/domain.md"},
		}
		require.NoError(t, idx.AddEntities(entities))

		tests := []struct {
			name       string
			collection string
			expected   []index.EntitySummary
		}{
			{
				name:       "global tags",
				collection: "scio://tags",
				expected:   []index.EntitySummary{{URI: "scio://tags/critical"}, {URI: "scio://tags/urgent"}},
			},
			{
				name:       "global relation types",
				collection: "scio://relations",
				expected:   []index.EntitySummary{{URI: "scio://relations/implements"}},
			},
			{
				name:       "contexts",
				collection: "scio://contexts",
				expected: []index.EntitySummary{
					{URI: "scio://contexts/billing", Name: "Billing"},
					{URI: "scio://contexts/shop", Name: "Shop"},
				},
			},
			{
				name:       "context tags",
				collection: "scio://contexts/shop/tags",
				expected:   []index.EntitySummary{{URI: "scio://contexts/shop/tags/local"}},
			},
			{
				name:       "context relation types",
				collection: "scio://contexts/shop/relations",
				expected:   []index.EntitySummary{{URI: "scio://contexts/shop/relations/owns"}},
			},
			{
				name:       "domains",
				collection: "scio://contexts/shop/domains",
				expected:   []index.EntitySummary{{URI: "scio://contexts/shop/domains/rules", Name: "Rules"}},
			},
			{
				name:       "concepts",
				collection: "scio://contexts/shop/domains/rules/concepts",
				expected:   []index.EntitySummary{{URI: "scio://contexts/shop/domains/rules/concepts/discount", Name: "Discount"}},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				c := mustParseCollection(t, tc.collection)
				// when
				result, err := idx.ListEntities(c)
				// then
				assert.NoError(t, err)
				assert.Equal(t, tc.expected, result)
			})
		}
	})

	t.Run("collection without members", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		t.Cleanup(func() { _ = idx.Close() })
		c := mustParseCollection(t, "scio://contexts/shop/domains")
		// when
		result, err := idx.ListEntities(c)
		// then
		assert.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		require.NoError(t, idx.Close())
		c := mustParseCollection(t, "scio://tags")
		// when
		result, err := idx.ListEntities(c)
		// then
		assert.Error(t, err)
		assert.Nil(t, result)
	})
}

func mustParseCollection(t testing.TB, raw string) *uri.Collection {
	t.Helper()
	c, err := uri.ParseCollection(raw)
	if err != nil {
		t.Fatalf("uri.ParseCollection(%q): unexpected error: %v", raw, err)
	}
	return c
}

func TestFlushOutbox(t *testing.T) {
	t.Run("applies each entry and removes it", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "Critical things.")
		mustAddPendingDelete(t, path, "scio://tags/obsolete")
		var applied []index.PendingFile
		// when
		err := idx.FlushOutbox(t.Context(), func(file index.PendingFile) error {
			applied = append(applied, file)
			return nil
		})
		// then
		assert.NoError(t, err)
		expected := []index.PendingFile{
			{URI: mustParseURI(t, "scio://tags/critical"), Content: []byte("Critical things.")},
			{URI: mustParseURI(t, "scio://tags/obsolete"), Delete: true},
		}
		assert.Equal(t, expected, applied)
		assert.Empty(t, mustPendingAddresses(t, path))
	})

	t.Run("empty outbox applies nothing", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		t.Cleanup(func() { _ = idx.Close() })
		applied := 0
		// when
		err := idx.FlushOutbox(t.Context(), func(index.PendingFile) error {
			applied++
			return nil
		})
		// then
		assert.NoError(t, err)
		assert.Zero(t, applied)
	})

	t.Run("failed entry stays and the others finish", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "Critical things.")
		mustAddPendingWrite(t, path, "scio://tags/urgent", "Urgent things.")
		errDiskFull := errors.New("disk full")
		// when
		err := idx.FlushOutbox(t.Context(), func(file index.PendingFile) error {
			if file.URI.Slug == "critical" {
				return errDiskFull
			}
			return nil
		})
		// then
		assert.ErrorIs(t, err, errDiskFull)
		assert.ErrorContains(t, err, "scio://tags/critical")
		assert.Equal(t, []string{"scio://tags/critical"}, mustPendingAddresses(t, path))
	})

	t.Run("cancelled while writing finishes that file and starts no other", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "Critical things.")
		mustAddPendingWrite(t, path, "scio://tags/urgent", "Urgent things.")
		ctx, cancel := context.WithCancel(t.Context())
		// when
		err := idx.FlushOutbox(ctx, func(index.PendingFile) error {
			cancel()
			return nil
		})
		// then
		assert.NoError(t, err)
		assert.Equal(t, []string{"scio://tags/urgent"}, mustPendingAddresses(t, path))
	})

	t.Run("another process cannot change an entry while its file is written", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "Old version.")
		otherProcess := mustOpenDB(t, path)
		var otherErr error
		// when
		err := idx.FlushOutbox(t.Context(), func(index.PendingFile) error {
			_, otherErr = otherProcess.Exec("UPDATE outbox SET file_content = 'New version.'")
			return nil
		})
		// then
		assert.NoError(t, err)
		assert.ErrorContains(t, otherErr, "database is locked")
	})

	t.Run("entry handled by another process is skipped", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "Critical things.")
		mustAddPendingWrite(t, path, "scio://tags/urgent", "Urgent things.")
		otherProcess := mustOpen(t, path)
		t.Cleanup(func() { _ = otherProcess.Close() })
		var applied []string
		var otherErr error
		// when
		err := idx.FlushOutbox(&flushOnSecondCheck{
			Context: t.Context(),
			flush: func() {
				otherErr = otherProcess.FlushOutbox(t.Context(), func(index.PendingFile) error { return nil })
			},
		}, func(file index.PendingFile) error {
			applied = append(applied, file.URI.Raw)
			return nil
		})
		// then
		assert.NoError(t, err)
		assert.NoError(t, otherErr)
		assert.Equal(t, []string{"scio://tags/critical"}, applied)
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		require.NoError(t, idx.Close())
		// when
		err := idx.FlushOutbox(t.Context(), func(index.PendingFile) error { return nil })
		// then
		assert.Error(t, err)
	})
}

// flushOnSecondCheck runs flush when FlushOutbox checks the context before its second entry.
type flushOnSecondCheck struct {
	context.Context
	checks int
	flush  func()
}

func (c *flushOnSecondCheck) Err() error {
	c.checks++
	if c.checks == 2 {
		c.flush()
	}
	return c.Context.Err()
}

func TestPendingContent(t *testing.T) {
	t.Run("pending write returns its content", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "Critical things.")
		u := mustParseURI(t, "scio://tags/critical")
		// when
		result, pending, err := idx.PendingContent(u)
		// then
		assert.NoError(t, err)
		assert.True(t, pending)
		assert.Equal(t, "Critical things.", string(result))
	})

	t.Run("pending delete has no content", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingDelete(t, path, "scio://tags/critical")
		u := mustParseURI(t, "scio://tags/critical")
		// when
		result, pending, err := idx.PendingContent(u)
		// then
		assert.NoError(t, err)
		assert.False(t, pending)
		assert.Nil(t, result)
	})

	t.Run("no entry", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		t.Cleanup(func() { _ = idx.Close() })
		u := mustParseURI(t, "scio://tags/critical")
		// when
		result, pending, err := idx.PendingContent(u)
		// then
		assert.NoError(t, err)
		assert.False(t, pending)
		assert.Nil(t, result)
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		require.NoError(t, idx.Close())
		u := mustParseURI(t, "scio://tags/critical")
		// when
		result, pending, err := idx.PendingContent(u)
		// then
		assert.Error(t, err)
		assert.False(t, pending)
		assert.Nil(t, result)
	})
}

func mustAddPendingWrite(t testing.TB, path, rawURI, content string) {
	t.Helper()
	mustExec(t, path, "INSERT INTO outbox (entity_uri, file_path, operation, file_content) VALUES (?, '', 'write', ?)", rawURI, content)
}

func mustAddPendingDelete(t testing.TB, path, rawURI string) {
	t.Helper()
	mustExec(t, path, "INSERT INTO outbox (entity_uri, file_path, operation) VALUES (?, '', 'delete')", rawURI)
}

func mustExec(t testing.TB, path, statement string, args ...any) {
	t.Helper()
	db := mustOpenDB(t, path)
	if _, err := db.Exec(statement, args...); err != nil {
		t.Fatalf("running %q: unexpected error: %v", statement, err)
	}
}

func mustPendingAddresses(t testing.TB, path string) []string {
	t.Helper()
	db := mustOpenDB(t, path)

	rows, err := db.Query("SELECT entity_uri FROM outbox ORDER BY entity_uri")
	if err != nil {
		t.Fatalf("reading the outbox: unexpected error: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var addresses []string
	for rows.Next() {
		var address string
		if err := rows.Scan(&address); err != nil {
			t.Fatalf("reading an outbox entry: unexpected error: %v", err)
		}
		addresses = append(addresses, address)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading the outbox: unexpected error: %v", err)
	}
	return addresses
}

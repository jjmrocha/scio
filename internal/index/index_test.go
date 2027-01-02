package index_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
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

func TestCreateEntity(t *testing.T) {
	t.Run("records the tags and relations", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		u := mustParseURI(t, "scio://contexts/shop")
		state := index.EntityState{
			Name: "Shop", Tags: []string{"scio://tags/critical", "scio://tags/rule"},
			Relations: []model.RelationRef{{Type: "scio://relations/uses", Target: "scio://contexts/bank"}}, Content: []byte("Shop.\n"),
		}
		// when
		err := idx.CreateEntity(t.Context(), u, state, nil, nil)
		// then
		assert.NoError(t, err)
		assert.Equal(t, []tagRow{{"scio://contexts/shop", "scio://tags/critical"}, {"scio://contexts/shop", "scio://tags/rule"}}, mustTagRows(t, path))
		assert.Equal(t, []relationRow{{"scio://contexts/shop", "scio://relations/uses", "scio://contexts/bank"}}, mustRelationRows(t, path))
	})

	t.Run("check loads other entities", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx,
			storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
			storage.EntityFile{URI: mustParseURI(t, "scio://tags/rule"), Path: "tags/rule.md"},
		)
		mustAddPendingWrite(t, path, "scio://tags/rule", "pending tag")
		addresses := mustParseURIs(t, []string{"scio://tags/critical", "scio://tags/rule", "scio://tags/unknown", "scio://contexts/shop"})
		var loaded []string
		var loadErrs []error
		check := func(load index.LoadFunc) ([]index.EntityChange, error) {
			for _, u := range addresses {
				content, err := load(u)
				loaded = append(loaded, string(content))
				loadErrs = append(loadErrs, err)
			}
			return nil, nil
		}
		// when
		err := idx.CreateEntity(t.Context(), mustParseURI(t, "scio://contexts/shop"), index.EntityState{Name: "Shop"}, readText("from the file"), check)
		// then
		assert.NoError(t, err)
		assert.Equal(t, []string{"from the file", "pending tag", "", ""}, loaded)
		assert.Equal(t, []error{nil, nil, index.ErrNotFound, index.ErrNotFound}, loadErrs)
	})

	t.Run("saves the other entities that the check changed", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx,
			storage.EntityFile{URI: mustParseURI(t, "scio://tags/rule"), Path: "tags/rule.md"},
			storage.EntityFile{URI: mustParseURI(t, "scio://contexts/bank"), Name: "Bank", Path: "contexts/bank/context.md", Tags: []string{"scio://tags/old"}},
		)
		check := func(index.LoadFunc) ([]index.EntityChange, error) {
			return []index.EntityChange{
				{URI: mustParseURI(t, "scio://tags/rule"), State: index.EntityState{Content: []byte("new rule")}},
				{URI: mustParseURI(t, "scio://contexts/bank"), State: index.EntityState{Name: "Bank", Tags: []string{"scio://tags/rule"}, Content: []byte("new bank")}},
			}, nil
		}
		// when
		err := idx.CreateEntity(t.Context(), mustParseURI(t, "scio://tags/pricing"), index.EntityState{Content: []byte("pricing")}, readText("text"), check)
		// then
		assert.NoError(t, err)
		assert.Equal(t, 3, mustCountRows(t, path, "entities"))
		assert.Equal(t, []tagRow{{"scio://contexts/bank", "scio://tags/rule"}}, mustTagRows(t, path))
		text := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
		assert.ElementsMatch(t, []outboxRow{
			{uri: "scio://tags/pricing", path: "tags/pricing.md", operation: "write", content: text("pricing")},
			{uri: "scio://tags/rule", path: "tags/rule.md", operation: "write", content: text("new rule")},
			{uri: "scio://contexts/bank", path: "contexts/bank/context.md", operation: "write", content: text("new bank")},
		}, mustOutboxRows(t, path))
	})

	t.Run("check runs last, and nothing is recorded when it fails", func(t *testing.T) {
		errCheck := errors.New("check failed")

		tests := []struct {
			name           string
			rawURI         string
			expected       error
			expectedChecks int
		}{
			{name: "address already taken", rawURI: "scio://contexts/bank", expected: index.ErrAlreadyExists},
			{name: "missing parent", rawURI: "scio://contexts/shop/domains/rules", expected: index.ErrParentNotFound},
			{name: "failed check", rawURI: "scio://contexts/shop", expected: errCheck, expectedChecks: 1},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				mustAddEntities(t, idx, storage.EntityFile{URI: mustParseURI(t, "scio://contexts/bank"), Name: "Bank", Path: "contexts/bank/context.md"})
				state := index.EntityState{Name: "New", Tags: []string{"scio://tags/critical"}, Content: []byte("New.\n")}
				checks := 0
				check := func(index.LoadFunc) ([]index.EntityChange, error) {
					checks++
					return []index.EntityChange{{URI: mustParseURI(t, "scio://contexts/bank"), State: state}}, errCheck
				}
				// when
				err := idx.CreateEntity(t.Context(), mustParseURI(t, tc.rawURI), state, readText("text"), check)
				// then
				assert.ErrorIs(t, err, tc.expected)
				assert.Equal(t, tc.expectedChecks, checks)
				assert.Equal(t, 1, mustCountRows(t, path, "entities"))
				assert.Empty(t, mustTagRows(t, path))
				assert.Empty(t, mustOutboxRows(t, path))
			})
		}
	})

	t.Run("records the entity and queues its file", func(t *testing.T) {
		tests := []struct {
			name           string
			rawURI         string
			entityName     string
			expectedEntity entityRow
			expectedOutbox outboxRow
		}{
			{
				name:           "tag without a name",
				rawURI:         "scio://tags/critical",
				expectedEntity: entityRow{uri: "scio://tags/critical", entityType: "tag", path: "tags/critical.md"},
				expectedOutbox: outboxRow{
					uri: "scio://tags/critical", path: "tags/critical.md", operation: "write",
					content: sql.NullString{String: "Critical things.\n", Valid: true},
				},
			},
			{
				name:       "context with a name",
				rawURI:     "scio://contexts/shop",
				entityName: "Shop",
				expectedEntity: entityRow{
					uri: "scio://contexts/shop", entityType: "context",
					name: sql.NullString{String: "Shop", Valid: true}, path: "contexts/shop/context.md",
				},
				expectedOutbox: outboxRow{
					uri: "scio://contexts/shop", path: "contexts/shop/context.md", operation: "write",
					content: sql.NullString{String: "Critical things.\n", Valid: true},
				},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				u := mustParseURI(t, tc.rawURI)
				// when
				err := idx.CreateEntity(t.Context(), u, index.EntityState{Name: tc.entityName, Content: []byte("Critical things.\n")}, nil, nil)
				// then
				assert.NoError(t, err)
				assert.Equal(t, []entityRow{tc.expectedEntity}, mustEntityRows(t, path))
				assert.Equal(t, []outboxRow{tc.expectedOutbox}, mustOutboxRows(t, path))
			})
		}
	})

	t.Run("records a child whose parent exists", func(t *testing.T) {
		tests := []struct {
			name     string
			parent   storage.EntityFile
			childURI string
		}{
			{
				name:     "domain inside its context",
				parent:   storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"},
				childURI: "scio://contexts/shop/domains/pricing",
			},
			{
				name: "concept inside its domain",
				parent: storage.EntityFile{
					URI: mustParseURI(t, "scio://contexts/shop/domains/pricing"), Name: "Pricing", Path: "contexts/shop/domains/pricing/domain.md",
				},
				childURI: "scio://contexts/shop/domains/pricing/concepts/discount",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				mustAddEntities(t, idx, tc.parent)
				u := mustParseURI(t, tc.childURI)
				// when
				err := idx.CreateEntity(t.Context(), u, index.EntityState{Name: "Child", Content: []byte("Child things.\n")}, nil, nil)
				// then
				assert.NoError(t, err)
				assert.Len(t, mustEntityRows(t, path), 2)
				assert.Equal(t, []string{tc.childURI}, mustPendingAddresses(t, path))
			})
		}
	})

	t.Run("records a concept whose domain is still a pending write", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"})
		domain := mustParseURI(t, "scio://contexts/shop/domains/pricing")
		require.NoError(t, idx.CreateEntity(t.Context(), domain, index.EntityState{Name: "Pricing", Content: []byte("Prices.\n")}, nil, nil))
		u := mustParseURI(t, "scio://contexts/shop/domains/pricing/concepts/discount")
		// when
		err := idx.CreateEntity(t.Context(), u, index.EntityState{Name: "Discount", Content: []byte("Discounts.\n")}, nil, nil)
		// then
		assert.NoError(t, err)
		expected := []string{"scio://contexts/shop/domains/pricing", "scio://contexts/shop/domains/pricing/concepts/discount"}
		assert.Equal(t, expected, mustPendingAddresses(t, path))
	})

	t.Run("missing parent records nothing", func(t *testing.T) {
		tests := []struct {
			name     string
			existing []storage.EntityFile
			childURI string
		}{
			{
				name:     "domain without its context",
				childURI: "scio://contexts/shop/domains/pricing",
			},
			{
				name:     "concept without its domain, in an existing context",
				existing: []storage.EntityFile{{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"}},
				childURI: "scio://contexts/shop/domains/pricing/concepts/discount",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				mustAddEntities(t, idx, tc.existing...)
				u := mustParseURI(t, tc.childURI)
				// when
				err := idx.CreateEntity(t.Context(), u, index.EntityState{Name: "Child", Content: []byte("Child things.\n")}, nil, nil)
				// then
				assert.ErrorIs(t, err, index.ErrParentNotFound)
				assert.Len(t, mustEntityRows(t, path), len(tc.existing))
				assert.Empty(t, mustOutboxRows(t, path))
			})
		}
	})

	t.Run("taken address with a missing parent reports the taken address", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, storage.EntityFile{
			URI: mustParseURI(t, "scio://contexts/shop/domains/pricing"), Name: "Pricing", Path: "contexts/shop/domains/pricing/domain.md",
		})
		u := mustParseURI(t, "scio://contexts/shop/domains/pricing")
		// when
		err := idx.CreateEntity(t.Context(), u, index.EntityState{Name: "Pricing", Content: []byte("Prices.\n")}, nil, nil)
		// then
		assert.ErrorIs(t, err, index.ErrAlreadyExists)
		assert.Empty(t, mustOutboxRows(t, path))
	})

	t.Run("taken address changes nothing", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"})
		u := mustParseURI(t, "scio://tags/critical")
		// when
		err := idx.CreateEntity(t.Context(), u, index.EntityState{Content: []byte("Critical things.\n")}, nil, nil)
		// then
		assert.ErrorIs(t, err, index.ErrAlreadyExists)
		expected := []entityRow{{uri: "scio://tags/critical", entityType: "tag", path: "tags/critical.md"}}
		assert.Equal(t, expected, mustEntityRows(t, path))
		assert.Empty(t, mustOutboxRows(t, path))
	})

	t.Run("pending delete of the address becomes a write", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingDelete(t, path, "scio://tags/critical")
		u := mustParseURI(t, "scio://tags/critical")
		// when
		err := idx.CreateEntity(t.Context(), u, index.EntityState{Content: []byte("Critical things.\n")}, nil, nil)
		// then
		assert.NoError(t, err)
		expected := []outboxRow{{
			uri: "scio://tags/critical", path: "tags/critical.md", operation: "write",
			content: sql.NullString{String: "Critical things.\n", Valid: true},
		}}
		assert.Equal(t, expected, mustOutboxRows(t, path))
	})

	t.Run("cancelled context records nothing", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		u := mustParseURI(t, "scio://tags/critical")
		// when
		err := idx.CreateEntity(ctx, u, index.EntityState{Content: []byte("Critical things.\n")}, nil, nil)
		// then
		assert.ErrorIs(t, err, context.Canceled)
		assert.Empty(t, mustEntityRows(t, path))
		assert.Empty(t, mustOutboxRows(t, path))
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		require.NoError(t, idx.Close())
		u := mustParseURI(t, "scio://tags/critical")
		// when
		err := idx.CreateEntity(t.Context(), u, index.EntityState{Content: []byte("Critical things.\n")}, nil, nil)
		// then
		assert.ErrorContains(t, err, "database is closed")
	})

	t.Run("second process cannot create the same address", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		first := mustOpen(t, path)
		t.Cleanup(func() { _ = first.Close() })
		second := mustOpen(t, path)
		t.Cleanup(func() { _ = second.Close() })
		u := mustParseURI(t, "scio://tags/critical")
		require.NoError(t, first.CreateEntity(t.Context(), u, index.EntityState{Content: []byte("First.\n")}, nil, nil))
		// when
		err := second.CreateEntity(t.Context(), u, index.EntityState{Content: []byte("Second.\n")}, nil, nil)
		// then
		assert.ErrorIs(t, err, index.ErrAlreadyExists)
		expected := []outboxRow{{
			uri: "scio://tags/critical", path: "tags/critical.md", operation: "write",
			content: sql.NullString{String: "First.\n", Valid: true},
		}}
		assert.Equal(t, expected, mustOutboxRows(t, path))
	})
}

type outboxRow struct {
	uri       string
	path      string
	operation string
	content   sql.NullString
}

func mustOutboxRows(t testing.TB, path string) []outboxRow {
	t.Helper()
	db := mustOpenDB(t, path)

	rows, err := db.Query("SELECT entity_uri, file_path, operation, file_content FROM outbox ORDER BY entity_uri")
	if err != nil {
		t.Fatalf("reading the outbox: unexpected error: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var result []outboxRow
	for rows.Next() {
		var row outboxRow
		if err := rows.Scan(&row.uri, &row.path, &row.operation, &row.content); err != nil {
			t.Fatalf("reading an outbox entry: unexpected error: %v", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading the outbox: unexpected error: %v", err)
	}
	return result
}

func TestUpdateEntity(t *testing.T) {
	shop := storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"}
	oldRow := entityRow{
		uri: "scio://contexts/shop", entityType: "context",
		name: sql.NullString{String: "Shop", Valid: true}, path: "contexts/shop/context.md",
	}

	t.Run("replaces the name and queues the new file", func(t *testing.T) {
		tests := []struct {
			name            string
			newName         string
			pending         string
			expectedCurrent string
			expectedName    sql.NullString
		}{
			{name: "content from the file", newName: "Online Shop", expectedCurrent: "from the file", expectedName: sql.NullString{String: "Online Shop", Valid: true}},
			{name: "content from a pending write", newName: "Online Shop", pending: "from the outbox", expectedCurrent: "from the outbox", expectedName: sql.NullString{String: "Online Shop", Valid: true}},
			{name: "empty name is stored as null", newName: "", expectedCurrent: "from the file"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				mustAddEntities(t, idx, shop)
				if tc.pending != "" {
					mustAddPendingWrite(t, path, "scio://contexts/shop", tc.pending)
				}
				var received string
				change := func(current []byte, _ index.LoadFunc) (index.EntityState, error) {
					received = string(current)
					return index.EntityState{Name: tc.newName, Content: []byte("new content")}, nil
				}
				// when
				err := idx.UpdateEntity(t.Context(), shop.URI, readText("from the file"), change)
				// then
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedCurrent, received)
				expectedRow := oldRow
				expectedRow.name = tc.expectedName
				assert.Equal(t, []entityRow{expectedRow}, mustEntityRows(t, path))
				assert.Equal(t, []outboxRow{{
					uri: "scio://contexts/shop", path: "contexts/shop/context.md", operation: "write",
					content: sql.NullString{String: "new content", Valid: true},
				}}, mustOutboxRows(t, path))
			})
		}
	})

	t.Run("replaces the tags of this entity only", func(t *testing.T) {
		tests := []struct {
			name     string
			tags     []string
			expected []tagRow
		}{
			{name: "new list", tags: []string{"scio://tags/open", "scio://tags/rule"}, expected: []tagRow{{"scio://contexts/shop", "scio://tags/open"}, {"scio://contexts/shop", "scio://tags/rule"}}},
			{name: "uppercase and repeated", tags: []string{"scio://tags/RULE", "scio://tags/rule"}, expected: []tagRow{{"scio://contexts/shop", "scio://tags/rule"}}},
			{name: "no tags"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				tagged := shop
				tagged.Tags = []string{"scio://tags/critical", "scio://tags/rule"}
				bank := storage.EntityFile{URI: mustParseURI(t, "scio://contexts/bank"), Name: "Bank", Tags: []string{"scio://tags/critical"}, Path: "contexts/bank/context.md"}
				mustAddEntities(t, idx, tagged, bank)
				change := func([]byte, index.LoadFunc) (index.EntityState, error) {
					return index.EntityState{Name: "Shop", Tags: tc.tags, Content: []byte("new")}, nil
				}
				// when
				err := idx.UpdateEntity(t.Context(), shop.URI, readText("text"), change)
				// then
				assert.NoError(t, err)
				expected := append([]tagRow{{"scio://contexts/bank", "scio://tags/critical"}}, tc.expected...)
				assert.Equal(t, expected, mustTagRows(t, path))
			})
		}
	})

	t.Run("replaces the relations of this entity only", func(t *testing.T) {
		uses := model.RelationRef{Type: "scio://relations/uses", Target: "scio://contexts/bank"}
		owns := model.RelationRef{Type: "scio://relations/owns", Target: "scio://contexts/bank"}
		row := func(ref model.RelationRef) relationRow {
			return relationRow{"scio://contexts/shop", ref.Type, ref.Target}
		}

		tests := []struct {
			name      string
			relations []model.RelationRef
			expected  []relationRow
		}{
			{name: "new list", relations: []model.RelationRef{owns, {Type: owns.Type, Target: "scio://contexts/mall"}}, expected: []relationRow{row(owns), {"scio://contexts/shop", owns.Type, "scio://contexts/mall"}}},
			{name: "uppercase and repeated", relations: []model.RelationRef{{Type: "scio://relations/USES", Target: "scio://contexts/BANK"}, uses}, expected: []relationRow{row(uses)}},
			{name: "no relations"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				related := shop
				related.Relations = []model.RelationRef{uses, owns}
				bank := storage.EntityFile{URI: mustParseURI(t, "scio://contexts/bank"), Name: "Bank", Relations: []model.RelationRef{{Type: uses.Type, Target: "scio://contexts/shop"}}, Path: "contexts/bank/context.md"}
				mustAddEntities(t, idx, related, bank)
				change := func([]byte, index.LoadFunc) (index.EntityState, error) {
					return index.EntityState{Name: "Shop", Relations: tc.relations, Content: []byte("new")}, nil
				}
				// when
				err := idx.UpdateEntity(t.Context(), shop.URI, readText("text"), change)
				// then
				assert.NoError(t, err)
				expected := append([]relationRow{{"scio://contexts/bank", uses.Type, "scio://contexts/shop"}}, tc.expected...)
				assert.Equal(t, expected, mustRelationRows(t, path))
			})
		}
	})

	t.Run("failure keeps the old tags and relations", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		tagged := shop
		tagged.Tags = []string{"scio://tags/critical"}
		tagged.Relations = []model.RelationRef{{Type: "scio://relations/uses", Target: "scio://contexts/bank"}}
		mustAddEntities(t, idx, tagged)
		ctx, cancel := context.WithCancel(t.Context())
		change := func([]byte, index.LoadFunc) (index.EntityState, error) {
			cancel()
			return index.EntityState{Name: "Shop", Content: []byte("new")}, nil
		}
		// when
		err := idx.UpdateEntity(ctx, shop.URI, readText("text"), change)
		// then
		assert.Error(t, err)
		assert.Equal(t, []tagRow{{"scio://contexts/shop", "scio://tags/critical"}}, mustTagRows(t, path))
		assert.Equal(t, []relationRow{{"scio://contexts/shop", "scio://relations/uses", "scio://contexts/bank"}}, mustRelationRows(t, path))
	})

	t.Run("failure records nothing", func(t *testing.T) {
		errRead := errors.New("read failed")
		errChange := errors.New("change failed")

		tests := []struct {
			name     string
			rawURI   string
			readFile func(*uri.URI) ([]byte, error)
			change   func([]byte, index.LoadFunc) (index.EntityState, error)
			expected error
		}{
			{name: "unknown address", rawURI: "scio://contexts/other", readFile: readText("text"), change: replaceWith("Other", "new"), expected: index.ErrNotFound},
			{name: "file cannot be read", rawURI: "scio://contexts/shop", readFile: func(*uri.URI) ([]byte, error) { return nil, errRead }, change: replaceWith("Other", "new"), expected: errRead},
			{
				name: "change fails", rawURI: "scio://contexts/shop", readFile: readText("text"),
				change: func([]byte, index.LoadFunc) (index.EntityState, error) {
					return index.EntityState{Name: "Other", Content: []byte("new")}, errChange
				},
				expected: errChange,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				mustAddEntities(t, idx, shop)
				u := mustParseURI(t, tc.rawURI)
				// when
				err := idx.UpdateEntity(t.Context(), u, tc.readFile, tc.change)
				// then
				assert.ErrorIs(t, err, tc.expected)
				assert.Equal(t, []entityRow{oldRow}, mustEntityRows(t, path))
				assert.Empty(t, mustOutboxRows(t, path))
			})
		}
	})

	t.Run("context cancelled during the change records nothing", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, shop)
		ctx, cancel := context.WithCancel(t.Context())
		change := func([]byte, index.LoadFunc) (index.EntityState, error) {
			cancel()
			return index.EntityState{Name: "Other", Content: []byte("new")}, nil
		}
		// when
		err := idx.UpdateEntity(ctx, shop.URI, readText("text"), change)
		// then
		assert.Error(t, err)
		assert.Equal(t, []entityRow{oldRow}, mustEntityRows(t, path))
		assert.Empty(t, mustOutboxRows(t, path))
	})

	t.Run("change loads another entity", func(t *testing.T) {
		tests := []struct {
			name            string
			loadURI         string
			pending         string
			expectedContent string
			expectedErr     error
		}{
			{name: "from its file", loadURI: "scio://tags/critical", expectedContent: "file of scio://tags/critical"},
			{name: "from its pending write", loadURI: "scio://tags/critical", pending: "pending tag", expectedContent: "pending tag"},
			{name: "unknown address", loadURI: "scio://tags/other", expectedErr: index.ErrNotFound},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				mustAddEntities(t, idx, shop, storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"})
				if tc.pending != "" {
					mustAddPendingWrite(t, path, "scio://tags/critical", tc.pending)
				}
				loadURI := mustParseURI(t, tc.loadURI)
				var loaded []byte
				var loadErr error
				change := func(_ []byte, load index.LoadFunc) (index.EntityState, error) {
					loaded, loadErr = load(loadURI)
					return index.EntityState{Name: "Shop", Content: []byte("new content")}, nil
				}
				readFile := func(u *uri.URI) ([]byte, error) { return []byte("file of " + u.Raw), nil }
				// when
				err := idx.UpdateEntity(t.Context(), shop.URI, readFile, change)
				// then
				assert.NoError(t, err)
				assert.ErrorIs(t, loadErr, tc.expectedErr)
				assert.Equal(t, tc.expectedContent, string(loaded))
			})
		}
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		require.NoError(t, idx.Close())
		// when
		err := idx.UpdateEntity(t.Context(), shop.URI, readText("text"), replaceWith("Other", "new"))
		// then
		assert.ErrorContains(t, err, "database is closed")
	})

	t.Run("two updates of the same version from two processes", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		first := mustOpen(t, path)
		t.Cleanup(func() { _ = first.Close() })
		second := mustOpen(t, path)
		t.Cleanup(func() { _ = second.Close() })
		mustAddEntities(t, first, shop)
		errConflict := errors.New("version conflict")
		change := func(current []byte, _ index.LoadFunc) (index.EntityState, error) {
			if string(current) != "version 1" {
				return index.EntityState{}, errConflict
			}
			time.Sleep(20 * time.Millisecond) // gives the other update time to start
			return index.EntityState{Name: "Shop", Content: []byte("version 2")}, nil
		}
		results := make(chan error, 2)
		// when
		for _, idx := range []*index.Index{first, second} {
			go func() { results <- idx.UpdateEntity(t.Context(), shop.URI, readText("version 1"), change) }()
		}
		// then
		assert.ElementsMatch(t, []error{nil, errConflict}, []error{<-results, <-results})
	})
}

func readText(text string) func(*uri.URI) ([]byte, error) {
	return func(*uri.URI) ([]byte, error) { return []byte(text), nil }
}

func replaceWith(name, content string) func([]byte, index.LoadFunc) (index.EntityState, error) {
	return func([]byte, index.LoadFunc) (index.EntityState, error) {
		return index.EntityState{Name: name, Content: []byte(content)}, nil
	}
}

func TestDeleteEntity(t *testing.T) {
	const critical, uses = "scio://tags/critical", "scio://relations/uses"
	accept := func([]byte) error { return nil }

	t.Run("removes the entity and queues the delete of its file", func(t *testing.T) {
		tests := []struct {
			name            string
			rawURI          string
			path            string
			pending         string
			expectedCurrent string
		}{
			{name: "tag", rawURI: critical, path: "tags/critical.md", expectedCurrent: "from the file"},
			{name: "relation type of a context", rawURI: "scio://contexts/shop/relations/uses", path: "contexts/shop/relations/uses.md", expectedCurrent: "from the file"},
			{name: "pending write is replaced", rawURI: critical, path: "tags/critical.md", pending: "from the outbox", expectedCurrent: "from the outbox"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				u := mustParseURI(t, tc.rawURI)
				mustAddEntities(t, idx,
					storage.EntityFile{URI: u, Path: tc.path, Tags: []string{"scio://tags/by-hand"}, Relations: []model.RelationRef{{Type: uses, Target: critical}}},
					storage.EntityFile{URI: mustParseURI(t, "scio://contexts/bank"), Name: "Bank", Path: "contexts/bank/context.md", Tags: []string{"scio://tags/other"}},
				)
				if tc.pending != "" {
					mustAddPendingWrite(t, path, tc.rawURI, tc.pending)
				}
				var received string
				check := func(current []byte) error {
					received = string(current)
					return nil
				}
				// when
				err := idx.DeleteEntity(t.Context(), u, readText("from the file"), check)
				// then
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedCurrent, received)
				rows := mustEntityRows(t, path)
				require.Len(t, rows, 1)
				assert.Equal(t, "scio://contexts/bank", rows[0].uri)
				assert.Equal(t, []tagRow{{"scio://contexts/bank", "scio://tags/other"}}, mustTagRows(t, path))
				assert.Empty(t, mustRelationRows(t, path))
				assert.Equal(t, []outboxRow{{uri: tc.rawURI, path: tc.path, operation: "delete"}}, mustOutboxRows(t, path))
			})
		}
	})

	t.Run("entity in use stays", func(t *testing.T) {
		var twelve []string
		for i := range 12 {
			twelve = append(twelve, fmt.Sprintf("scio://contexts/shop-%02d", i))
		}

		tests := []struct {
			name             string
			rawURI           string
			users            []string
			tags             []string
			relations        []model.RelationRef
			expectedCount    int
			expectedExamples []string
		}{
			{name: "tag", rawURI: critical, users: twelve[:2], tags: []string{critical}, expectedCount: 2, expectedExamples: twelve[:2]},
			{name: "at most 10 examples", rawURI: critical, users: twelve, tags: []string{critical}, expectedCount: 12, expectedExamples: twelve[:10]},
			{
				name: "two relations of an entity count once", rawURI: uses, users: twelve[:1],
				relations:     []model.RelationRef{{Type: uses, Target: "scio://contexts/a"}, {Type: uses, Target: "scio://contexts/b"}},
				expectedCount: 1, expectedExamples: twelve[:1],
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				u := mustParseURI(t, tc.rawURI)
				mustAddEntities(t, idx, storage.EntityFile{URI: u, Path: storage.FilePath(u)})
				for _, user := range tc.users {
					userURI := mustParseURI(t, user)
					mustAddEntities(t, idx, storage.EntityFile{URI: userURI, Name: "User", Path: storage.FilePath(userURI), Tags: tc.tags, Relations: tc.relations})
				}
				// when
				err := idx.DeleteEntity(t.Context(), u, readText("text"), accept)
				// then
				var inUse *index.InUseError
				require.ErrorAs(t, err, &inUse)
				assert.Equal(t, tc.expectedCount, inUse.Count)
				assert.Equal(t, tc.expectedExamples, inUse.Examples)
				assert.Equal(t, len(tc.users)+1, mustCountRows(t, path, "entities"))
				assert.Empty(t, mustOutboxRows(t, path))
			})
		}
	})

	t.Run("failure changes nothing", func(t *testing.T) {
		errRead := errors.New("read failed")
		errCheck := errors.New("check failed")

		tests := []struct {
			name     string
			rawURI   string
			readFile func(*uri.URI) ([]byte, error)
			check    func([]byte) error
			expected error
		}{
			{name: "unknown address", rawURI: "scio://tags/other", readFile: readText("text"), check: accept, expected: index.ErrNotFound},
			{name: "file cannot be read", rawURI: critical, readFile: func(*uri.URI) ([]byte, error) { return nil, errRead }, check: accept, expected: errRead},
			{name: "refused by the check, also when in use", rawURI: critical, readFile: readText("text"), check: func([]byte) error { return errCheck }, expected: errCheck},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				mustAddEntities(t, idx,
					storage.EntityFile{URI: mustParseURI(t, critical), Path: "tags/critical.md"},
					storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md", Tags: []string{critical}},
				)
				// when
				err := idx.DeleteEntity(t.Context(), mustParseURI(t, tc.rawURI), tc.readFile, tc.check)
				// then
				assert.ErrorIs(t, err, tc.expected)
				assert.Equal(t, 2, mustCountRows(t, path, "entities"))
				assert.Empty(t, mustOutboxRows(t, path))
			})
		}
	})

	t.Run("context is refused", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		shop := storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"}
		mustAddEntities(t, idx, shop)
		// when
		err := idx.DeleteEntity(t.Context(), shop.URI, readText("text"), accept)
		// then
		assert.EqualError(t, err, "a context cannot be deleted")
		assert.Equal(t, 1, mustCountRows(t, path, "entities"))
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		require.NoError(t, idx.Close())
		// when
		err := idx.DeleteEntity(t.Context(), mustParseURI(t, critical), readText("text"), accept)
		// then
		assert.ErrorContains(t, err, "database is closed")
	})
}

func TestDeleteKnowledge(t *testing.T) {
	const policy, uses, bank = "scio://contexts/shop/domains/rules/concepts/policy", "scio://relations/uses", "scio://contexts/bank"
	toPolicy := model.RelationRef{Type: uses, Target: policy}
	toBank := model.RelationRef{Type: uses, Target: bank}
	file := func(t *testing.T, address, name string, tags []string, relations ...model.RelationRef) storage.EntityFile {
		t.Helper()
		u := mustParseURI(t, address)
		return storage.EntityFile{URI: u, Name: name, Path: storage.FilePath(u), Tags: tags, Relations: relations}
	}
	accept := func([]byte, []*uri.URI) error { return nil }
	unlink := func(source *uri.URI, current []byte) (index.EntityState, error) {
		return index.EntityState{Name: "New", Tags: []string{"scio://tags/kept"}, Relations: []model.RelationRef{toBank}, Content: []byte("new of " + source.Raw + ", was " + string(current))}, nil
	}

	t.Run("removes the concept and changes each entity that points to it once", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx,
			file(t, policy, "Policy", []string{"scio://tags/kept"}, toPolicy, toBank),
			file(t, "scio://contexts/shop", "Shop", nil, toPolicy, toBank, model.RelationRef{Type: "scio://relations/owns", Target: policy}),
			file(t, bank, "Bank", nil, toPolicy),
			file(t, "scio://contexts/mall", "Mall", nil, toBank),
			file(t, "scio://tags/by-hand", "", nil, toPolicy),
		)
		mustAddPendingWrite(t, path, bank, "pending")
		// when
		result, err := idx.DeleteKnowledge(t.Context(), mustParseURI(t, policy), readText("file"), accept, unlink)
		// then
		assert.NoError(t, err)
		assert.Equal(t, []string{bank, "scio://contexts/shop"}, result)
		assert.Equal(t, 4, mustCountRows(t, path, "entities"))
		assert.Equal(t, []tagRow{{bank, "scio://tags/kept"}, {"scio://contexts/shop", "scio://tags/kept"}}, mustTagRows(t, path))
		assert.Equal(t, []relationRow{
			{bank, uses, bank}, {"scio://contexts/mall", uses, bank}, {"scio://contexts/shop", uses, bank}, {"scio://tags/by-hand", uses, policy},
		}, mustRelationRows(t, path))
		text := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
		assert.ElementsMatch(t, []outboxRow{
			{uri: bank, path: "contexts/bank/context.md", operation: "write", content: text("new of " + bank + ", was pending")},
			{uri: "scio://contexts/shop", path: "contexts/shop/context.md", operation: "write", content: text("new of scio://contexts/shop, was file")},
			{uri: policy, path: "contexts/shop/domains/rules/policy.md", operation: "delete"},
		}, mustOutboxRows(t, path))
	})

	t.Run("domain goes with its concepts, and the neighbour with a similar name stays", func(t *testing.T) {
		// given
		const rules, limit = "scio://contexts/shop/domains/rules", "scio://contexts/shop/domains/rules/concepts/limit"
		const neighbour = "scio://contexts/shop/domains/rules-2/concepts/policy"
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx,
			file(t, "scio://contexts/shop", "Shop", nil, model.RelationRef{Type: uses, Target: rules}, toPolicy, model.RelationRef{Type: uses, Target: limit}),
			file(t, rules, "Rules", nil, toPolicy, toBank),
			file(t, policy, "Policy", []string{"scio://tags/kept"}, toBank),
			file(t, limit, "Limit", nil, toPolicy),
			file(t, "scio://contexts/shop/domains/rules-2", "Rules 2", nil, model.RelationRef{Type: uses, Target: neighbour}),
			file(t, neighbour, "Policy", nil, toBank),
			file(t, bank, "Bank", nil, model.RelationRef{Type: uses, Target: limit}),
		)
		var inside []string
		check := func(_ []byte, entities []*uri.URI) error {
			for _, u := range entities {
				inside = append(inside, u.Raw)
			}
			return nil
		}
		// when
		result, err := idx.DeleteKnowledge(t.Context(), mustParseURI(t, rules), readText("file"), check, unlink)
		// then
		assert.NoError(t, err)
		assert.Equal(t, []string{bank, "scio://contexts/shop"}, result)
		assert.Equal(t, []string{limit, policy}, inside)
		assert.Equal(t, 4, mustCountRows(t, path, "entities"))
		assert.Equal(t, []tagRow{{bank, "scio://tags/kept"}, {"scio://contexts/shop", "scio://tags/kept"}}, mustTagRows(t, path))
		assert.Equal(t, []relationRow{
			{bank, uses, bank}, {"scio://contexts/shop", uses, bank},
			{"scio://contexts/shop/domains/rules-2", uses, neighbour}, {neighbour, uses, bank},
		}, mustRelationRows(t, path))
		text := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
		assert.ElementsMatch(t, []outboxRow{
			{uri: bank, path: "contexts/bank/context.md", operation: "write", content: text("new of " + bank + ", was file")},
			{uri: "scio://contexts/shop", path: "contexts/shop/context.md", operation: "write", content: text("new of scio://contexts/shop, was file")},
			{uri: rules, path: "contexts/shop/domains/rules/domain.md", operation: "delete"},
			{uri: policy, path: "contexts/shop/domains/rules/policy.md", operation: "delete"},
			{uri: limit, path: "contexts/shop/domains/rules/limit.md", operation: "delete"},
		}, mustOutboxRows(t, path))
	})

	t.Run("nothing points to the concept", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, file(t, policy, "Policy", nil, toPolicy))
		// when
		result, err := idx.DeleteKnowledge(t.Context(), mustParseURI(t, policy), readText("file"), accept, unlink)
		// then
		assert.NoError(t, err)
		assert.Equal(t, []string{}, result)
	})

	t.Run("failure changes nothing", func(t *testing.T) {
		errRefused := errors.New("refused")
		failAt := func(address string) func(*uri.URI, []byte) (index.EntityState, error) {
			return func(source *uri.URI, current []byte) (index.EntityState, error) {
				if source.Raw == address {
					return index.EntityState{}, errRefused
				}
				return unlink(source, current)
			}
		}
		readFailAt := func(address string) func(*uri.URI) ([]byte, error) {
			return func(u *uri.URI) ([]byte, error) {
				if u.Raw == address {
					return nil, errRefused
				}
				return []byte("file"), nil
			}
		}

		tests := []struct {
			name         string
			rawURI       string
			readFile     func(*uri.URI) ([]byte, error)
			check        func([]byte, []*uri.URI) error
			unlink       func(*uri.URI, []byte) (index.EntityState, error)
			expected     error
			expectedText string
		}{
			{name: "unknown address", rawURI: policy + "-2", readFile: readText("file"), check: accept, unlink: unlink, expected: index.ErrNotFound},
			{name: "refused by the check", rawURI: policy, readFile: readText("file"), check: func([]byte, []*uri.URI) error { return errRefused }, unlink: unlink, expected: errRefused},
			{name: "last entity cannot be changed", rawURI: policy, readFile: readText("file"), check: accept, unlink: failAt("scio://contexts/shop"), expected: errRefused, expectedText: "scio://contexts/shop has a relation to " + policy},
			{name: "last entity that points into the domain cannot be changed", rawURI: "scio://contexts/shop/domains/rules", readFile: readText("file"), check: accept, unlink: failAt("scio://contexts/shop"), expected: errRefused, expectedText: "scio://contexts/shop has a relation to scio://contexts/shop/domains/rules"},
			{name: "last entity cannot be read", rawURI: policy, readFile: readFailAt("scio://contexts/shop"), check: accept, unlink: unlink, expected: errRefused, expectedText: "scio://contexts/shop has a relation to " + policy},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				path := filepath.Join(t.TempDir(), "knowledge.db")
				idx := mustOpen(t, path)
				t.Cleanup(func() { _ = idx.Close() })
				mustAddEntities(t, idx, file(t, "scio://contexts/shop/domains/rules", "Rules", nil), file(t, policy, "Policy", nil), file(t, bank, "Bank", nil, toPolicy), file(t, "scio://contexts/shop", "Shop", nil, toPolicy))
				// when
				result, err := idx.DeleteKnowledge(t.Context(), mustParseURI(t, tc.rawURI), tc.readFile, tc.check, tc.unlink)
				// then
				assert.ErrorIs(t, err, tc.expected)
				assert.ErrorContains(t, err, tc.expectedText)
				assert.Nil(t, result)
				assert.Equal(t, 4, mustCountRows(t, path, "entities"))
				assert.Equal(t, []relationRow{{bank, uses, policy}, {"scio://contexts/shop", uses, policy}}, mustRelationRows(t, path))
				assert.Empty(t, mustOutboxRows(t, path))
			})
		}
	})

	t.Run("context goes with every kind of entity inside it", func(t *testing.T) {
		// given
		const shop, localTag, localRelation = "scio://contexts/shop", "scio://contexts/shop/tags/local", "scio://contexts/shop/relations/owns"
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx,
			file(t, shop, "Shop", []string{localTag}, toPolicy),
			file(t, localTag, "", nil),
			file(t, localRelation, "", nil),
			file(t, "scio://contexts/shop/domains/rules", "Rules", nil),
			file(t, policy, "Policy", nil, model.RelationRef{Type: localRelation, Target: bank}),
			file(t, "scio://contexts/shop-2", "Shop 2", nil, toBank),
			file(t, "scio://tags/kept", "", nil),
			file(t, bank, "Bank", nil, toPolicy),
		)
		// when
		result, err := idx.DeleteKnowledge(t.Context(), mustParseURI(t, shop), readText("file"), accept, unlink)
		// then
		assert.NoError(t, err)
		assert.Equal(t, []string{bank}, result)
		assert.Equal(t, 3, mustCountRows(t, path, "entities"))
		assert.Equal(t, []tagRow{{bank, "scio://tags/kept"}}, mustTagRows(t, path))
		assert.Equal(t, []relationRow{{bank, uses, bank}, {"scio://contexts/shop-2", uses, bank}}, mustRelationRows(t, path))
		assert.ElementsMatch(t, []outboxRow{
			{uri: bank, path: "contexts/bank/context.md", operation: "write", content: sql.NullString{String: "new of " + bank + ", was file", Valid: true}},
			{uri: shop, path: "contexts/shop/context.md", operation: "delete"},
			{uri: localTag, path: "contexts/shop/tags/local.md", operation: "delete"},
			{uri: localRelation, path: "contexts/shop/relations/owns.md", operation: "delete"},
			{uri: "scio://contexts/shop/domains/rules", path: "contexts/shop/domains/rules/domain.md", operation: "delete"},
			{uri: policy, path: "contexts/shop/domains/rules/policy.md", operation: "delete"},
		}, mustOutboxRows(t, path))
	})

	t.Run("tags and relation types are refused", func(t *testing.T) {
		for rawURI, expected := range map[string]string{"scio://tags/kept": "a tag cannot be deleted", uses: "a relation cannot be deleted"} {
			t.Run(rawURI, func(t *testing.T) {
				// given
				idx := mustOpen(t, ":memory:")
				t.Cleanup(func() { _ = idx.Close() })
				mustAddEntities(t, idx, file(t, rawURI, "", nil))
				// when
				_, err := idx.DeleteKnowledge(t.Context(), mustParseURI(t, rawURI), readText("file"), accept, unlink)
				// then
				assert.EqualError(t, err, expected)
			})
		}
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustOpen(t, ":memory:")
		require.NoError(t, idx.Close())
		// when
		_, err := idx.DeleteKnowledge(t.Context(), mustParseURI(t, policy), readText("file"), accept, unlink)
		// then
		assert.ErrorContains(t, err, "database is closed")
	})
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
	t.Run("another connection can write while many slow files are written", func(t *testing.T) {
		// given
		const count = 100
		path := filepath.Join(t.TempDir(), "knowledge.db")
		first := mustOpen(t, path)
		t.Cleanup(func() { _ = first.Close() })
		second := mustOpen(t, path)
		t.Cleanup(func() { _ = second.Close() })
		for n := range count {
			u := mustParseURI(t, fmt.Sprintf("scio://tags/tag-%d", n))
			require.NoError(t, first.CreateEntity(t.Context(), u, index.EntityState{Content: []byte("A tag.\n")}, nil, nil))
		}
		shop := mustParseURI(t, "scio://contexts/shop")
		var applied atomic.Int32
		started := make(chan struct{})
		apply := func(index.PendingFile) error {
			if applied.Add(1) == 1 {
				close(started)
			}
			time.Sleep(10 * time.Millisecond)
			return nil
		}
		done := make(chan error, 1)
		go func() { done <- first.FlushOutbox(t.Context(), apply) }()
		<-started
		// when
		err := second.CreateEntity(t.Context(), shop, index.EntityState{Name: "Shop", Content: []byte("Shop.\n")}, nil, nil)
		// then
		assert.NoError(t, err)
		assert.Less(t, applied.Load(), int32(count))
		assert.NoError(t, <-done)
		assert.Equal(t, []string{"scio://contexts/shop"}, mustPendingAddresses(t, path))
	})

	t.Run("cancelled context ends the pause after a slow file", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "First.")
		mustAddPendingWrite(t, path, "scio://tags/rule", "Second.")
		ctx, cancel := context.WithCancel(t.Context())
		var written time.Time
		apply := func(index.PendingFile) error {
			time.Sleep(500 * time.Millisecond)
			cancel()
			written = time.Now()
			return nil
		}
		// when
		err := idx.FlushOutbox(ctx, apply)
		// then
		assert.NoError(t, err)
		assert.Less(t, time.Since(written), 300*time.Millisecond)
		assert.Equal(t, []string{"scio://tags/rule"}, mustPendingAddresses(t, path))
	})

	t.Run("no pause after the last file", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "First.")
		var written time.Time
		apply := func(index.PendingFile) error {
			time.Sleep(500 * time.Millisecond)
			written = time.Now()
			return nil
		}
		// when
		err := idx.FlushOutbox(t.Context(), apply)
		// then
		assert.NoError(t, err)
		assert.Less(t, time.Since(written), 300*time.Millisecond)
	})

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

// flushOnSecondCheck runs flush when the context is checked for the second time.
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

func TestRebuild(t *testing.T) {
	t.Run("replaces the tags and relations with the scanned ones", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		shop := storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Tags: []string{"scio://tags/critical"}, Relations: []model.RelationRef{{Type: "scio://relations/uses", Target: "scio://contexts/bank"}}, Path: "contexts/shop/context.md"}
		mustAddEntities(t, idx, shop)
		shop.Tags = []string{"scio://tags/RULE", "scio://tags/rule"}
		shop.Relations = []model.RelationRef{{Type: "scio://relations/OWNS", Target: "scio://contexts/bank"}, {Type: "scio://relations/owns", Target: "scio://contexts/bank"}}
		// when
		_, err := idx.Rebuild(t.Context(), applyNothing, func() ([]storage.EntityFile, error) { return []storage.EntityFile{shop}, nil })
		// then
		assert.NoError(t, err)
		assert.Equal(t, []tagRow{{"scio://contexts/shop", "scio://tags/rule"}}, mustTagRows(t, path))
		assert.Equal(t, []relationRow{{"scio://contexts/shop", "scio://relations/owns", "scio://contexts/bank"}}, mustRelationRows(t, path))
	})

	t.Run("replaces the entities with the scanned ones", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx,
			storage.EntityFile{URI: mustParseURI(t, "scio://tags/obsolete"), Path: "tags/obsolete.md"},
			storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"},
		)
		scanned := []storage.EntityFile{
			{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
			{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Online Shop", Path: "contexts/shop/context.md"},
		}
		// when
		result, err := idx.Rebuild(t.Context(), applyNothing, func() ([]storage.EntityFile, error) { return scanned, nil })
		// then
		assert.NoError(t, err)
		assert.Equal(t, 2, result)
		expected := []entityRow{
			{uri: "scio://tags/critical", entityType: "tag", path: "tags/critical.md"},
			{uri: "scio://contexts/shop", entityType: "context", name: sql.NullString{String: "Online Shop", Valid: true}, path: "contexts/shop/context.md"},
		}
		assert.ElementsMatch(t, expected, mustEntityRows(t, path))
	})

	t.Run("no files left empties every table", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx,
			storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
			storage.EntityFile{URI: mustParseURI(t, "scio://relations/implements"), Path: "relations/implements.md"},
			storage.EntityFile{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"},
		)
		mustExec(t, path, "INSERT INTO entity_tags VALUES ('scio://contexts/shop', 'scio://tags/critical')")
		mustExec(t, path, "INSERT INTO entity_relations (source_uri, relation_type_uri, target_uri) VALUES ('scio://contexts/shop', 'scio://relations/implements', 'scio://contexts/shop')")
		mustExec(t, path, "INSERT INTO tag_broader VALUES ('scio://tags/critical', 'scio://tags/critical')")
		mustExec(t, path, "INSERT INTO tag_allowed_entities VALUES ('scio://tags/critical', 'context')")
		mustExec(t, path, "INSERT INTO relation_constraints (relation_uri) VALUES ('scio://relations/implements')")
		mustExec(t, path, "INSERT INTO relation_allowed_src VALUES ('scio://relations/implements', 'context')")
		mustExec(t, path, "INSERT INTO relation_allowed_tgt VALUES ('scio://relations/implements', 'context')")
		// when
		result, err := idx.Rebuild(t.Context(), applyNothing, scanNothing)
		// then
		assert.NoError(t, err)
		assert.Zero(t, result)
		for _, table := range expectedTables {
			assert.Zero(t, mustCountRows(t, path, table), table)
		}
	})

	t.Run("applies the pending changes before the scan", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "Critical things.")
		mustAddPendingDelete(t, path, "scio://tags/obsolete")
		var steps []string
		apply := func(file index.PendingFile) error {
			steps = append(steps, file.URI.Raw)
			return nil
		}
		scan := func() ([]storage.EntityFile, error) {
			steps = append(steps, "scan")
			return nil, nil
		}
		// when
		_, err := idx.Rebuild(t.Context(), apply, scan)
		// then
		assert.NoError(t, err)
		assert.Equal(t, []string{"scio://tags/critical", "scio://tags/obsolete", "scan"}, steps)
		assert.Empty(t, mustPendingAddresses(t, path))
	})

	t.Run("applies an entry added by another process before the scan", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddPendingWrite(t, path, "scio://tags/critical", "Critical things.")
		ctx := &flushOnSecondCheck{
			Context: t.Context(),
			flush:   func() { mustAddPendingWrite(t, path, "scio://tags/urgent", "Urgent things.") },
		}
		var steps []string
		apply := func(file index.PendingFile) error {
			steps = append(steps, file.URI.Raw)
			return nil
		}
		scan := func() ([]storage.EntityFile, error) {
			steps = append(steps, "scan")
			return nil, nil
		}
		// when
		_, err := idx.Rebuild(ctx, apply, scan)
		// then
		assert.NoError(t, err)
		assert.Equal(t, []string{"scio://tags/critical", "scio://tags/urgent", "scan"}, steps)
	})

	t.Run("failed pending change keeps the entities", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"})
		mustAddPendingWrite(t, path, "scio://tags/urgent", "Urgent things.")
		errReadOnly := errors.New("read-only folder")
		// when
		_, err := idx.Rebuild(t.Context(), func(index.PendingFile) error { return errReadOnly }, scanNothing)
		// then
		assert.ErrorIs(t, err, errReadOnly)
		assert.ErrorContains(t, err, "scio://tags/urgent")
		assert.Equal(t, []string{"scio://tags/urgent"}, mustPendingAddresses(t, path))
		assert.Len(t, mustEntityRows(t, path), 1)
	})

	t.Run("failed scan keeps the entities", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"})
		errBadFile := errors.New("tags/broken.md: unknown entity type")
		// when
		_, err := idx.Rebuild(t.Context(), applyNothing, func() ([]storage.EntityFile, error) { return nil, errBadFile })
		// then
		assert.ErrorIs(t, err, errBadFile)
		assert.Len(t, mustEntityRows(t, path), 1)
	})

	t.Run("failed insert keeps the entities", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"})
		urgent := storage.EntityFile{URI: mustParseURI(t, "scio://tags/urgent"), Path: "tags/urgent.md"}
		// when
		_, err := idx.Rebuild(t.Context(), applyNothing, func() ([]storage.EntityFile, error) {
			return []storage.EntityFile{urgent, urgent}, nil
		})
		// then
		assert.ErrorContains(t, err, "scio://tags/urgent")
		expected := []entityRow{{uri: "scio://tags/critical", entityType: "tag", path: "tags/critical.md"}}
		assert.Equal(t, expected, mustEntityRows(t, path))
	})

	t.Run("cancelled context keeps the entities", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"})
		mustAddPendingWrite(t, path, "scio://tags/urgent", "Urgent things.")
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		// when
		_, err := idx.Rebuild(ctx, applyNothing, scanNothing)
		// then
		assert.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, []string{"scio://tags/urgent"}, mustPendingAddresses(t, path))
		assert.Len(t, mustEntityRows(t, path), 1)
	})

	t.Run("another process can read but not write during the scan", func(t *testing.T) {
		// given
		path := filepath.Join(t.TempDir(), "knowledge.db")
		idx := mustOpen(t, path)
		t.Cleanup(func() { _ = idx.Close() })
		mustAddEntities(t, idx, storage.EntityFile{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"})
		otherProcess := mustOpenDB(t, path)
		var readCount int
		var readErr, writeErr error
		// when
		_, err := idx.Rebuild(t.Context(), applyNothing, func() ([]storage.EntityFile, error) {
			readErr = otherProcess.QueryRow("SELECT COUNT(*) FROM entities").Scan(&readCount)
			_, writeErr = otherProcess.Exec("DELETE FROM entities")
			return nil, nil
		})
		// then
		assert.NoError(t, err)
		assert.NoError(t, readErr)
		assert.Equal(t, 1, readCount)
		assert.ErrorContains(t, writeErr, "database is locked")
	})
}

func applyNothing(index.PendingFile) error { return nil }

func scanNothing() ([]storage.EntityFile, error) { return nil, nil }

func mustAddEntities(t testing.TB, idx *index.Index, entities ...storage.EntityFile) {
	t.Helper()
	if err := idx.AddEntities(entities); err != nil {
		t.Fatalf("AddEntities: unexpected error: %v", err)
	}
}

type tagRow struct{ entityURI, tagURI string }

func mustTagRows(t testing.TB, path string) []tagRow {
	t.Helper()
	db := mustOpenDB(t, path)

	rows, err := db.Query("SELECT entity_uri, tag_uri FROM entity_tags ORDER BY entity_uri, tag_uri")
	if err != nil {
		t.Fatalf("reading the tags: unexpected error: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var result []tagRow
	for rows.Next() {
		var row tagRow
		if err := rows.Scan(&row.entityURI, &row.tagURI); err != nil {
			t.Fatalf("reading a tag: unexpected error: %v", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading the tags: unexpected error: %v", err)
	}
	return result
}

type relationRow struct{ sourceURI, relationURI, targetURI string }

func mustRelationRows(t testing.TB, path string) []relationRow {
	t.Helper()
	db := mustOpenDB(t, path)

	rows, err := db.Query("SELECT source_uri, relation_type_uri, target_uri FROM entity_relations ORDER BY source_uri, relation_type_uri, target_uri")
	if err != nil {
		t.Fatalf("reading the relations: unexpected error: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var result []relationRow
	for rows.Next() {
		var row relationRow
		if err := rows.Scan(&row.sourceURI, &row.relationURI, &row.targetURI); err != nil {
			t.Fatalf("reading a relation: unexpected error: %v", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading the relations: unexpected error: %v", err)
	}
	return result
}

func mustCountRows(t testing.TB, path, table string) int {
	t.Helper()
	db := mustOpenDB(t, path)

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
		t.Fatalf("counting the rows of %s: unexpected error: %v", table, err)
	}
	return count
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

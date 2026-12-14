package outbox_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/outbox"
	"github.com/jjmrocha/scio/internal/uri"
)

const waitLimit = 5 * time.Second
const checkInterval = 10 * time.Millisecond

func TestStart(t *testing.T) {
	t.Run("applies the entries left by an earlier run", func(t *testing.T) {
		// given
		root := t.TempDir()
		idx, db := mustOpenIndex(t, root)
		mustWriteFile(t, root, "tags/obsolete.md", "Obsolete things.")
		mustAddPendingWrite(t, db, "scio://contexts/shop/domains/rules/concepts/discount", "Discount rules.")
		mustAddPendingDelete(t, db, "scio://tags/obsolete")
		// when
		worker := outbox.Start(idx, root)
		// then
		t.Cleanup(worker.Stop)
		assert.Eventually(t, func() bool { return countPending(db) == 0 }, waitLimit, checkInterval)
		assert.Equal(t, "Discount rules.", readFile(root, "contexts/shop/domains/rules/discount.md"))
		assert.NoFileExists(t, filepath.Join(root, "tags", "obsolete.md"))
	})

	t.Run("retries a failed file without blocking the others", func(t *testing.T) {
		// given
		root := t.TempDir()
		idx, db := mustOpenIndex(t, root)
		obstacle := filepath.Join(root, "tags", "critical.md")
		require.NoError(t, os.MkdirAll(obstacle, 0o750))
		mustAddPendingWrite(t, db, "scio://tags/critical", "Critical things.")
		mustAddPendingWrite(t, db, "scio://tags/urgent", "Urgent things.")
		// when
		worker := outbox.Start(idx, root)
		// then
		t.Cleanup(worker.Stop)
		require.Eventually(t, func() bool { return countPending(db) == 1 }, waitLimit, checkInterval)
		assert.Equal(t, "Urgent things.", readFile(root, "tags/urgent.md"))
		require.NoError(t, os.Remove(obstacle))
		assert.Eventually(t, func() bool { return countPending(db) == 0 }, waitLimit, checkInterval)
		assert.Equal(t, "Critical things.", readFile(root, "tags/critical.md"))
	})
}

func TestWake(t *testing.T) {
	// given
	root := t.TempDir()
	idx, db := mustOpenIndex(t, root)
	mustAddPendingWrite(t, db, "scio://tags/critical", "Critical things.")
	worker := outbox.Start(idx, root)
	t.Cleanup(worker.Stop)
	require.Eventually(t, func() bool { return countPending(db) == 0 }, waitLimit, checkInterval)
	mustAddPendingWrite(t, db, "scio://tags/urgent", "Urgent things.")
	// when
	worker.Wake()
	// then
	assert.Eventually(t, func() bool { return countPending(db) == 0 }, waitLimit, checkInterval)
	assert.Equal(t, "Urgent things.", readFile(root, "tags/urgent.md"))
}

func TestStop(t *testing.T) {
	// given
	root := t.TempDir()
	idx, db := mustOpenIndex(t, root)
	worker := outbox.Start(idx, root)
	// when
	worker.Stop()
	// then
	mustAddPendingWrite(t, db, "scio://tags/critical", "Critical things.")
	worker.Wake()
	assert.Never(t, func() bool { return countPending(db) == 0 }, 200*time.Millisecond, checkInterval)
}

func TestApply(t *testing.T) {
	t.Run("writes the content of a pending write", func(t *testing.T) {
		// given
		root := t.TempDir()
		file := index.PendingFile{URI: mustParseURI(t, "scio://tags/critical"), Content: []byte("Critical things.")}
		// when
		err := outbox.Apply(root, file)
		// then
		assert.NoError(t, err)
		assert.Equal(t, "Critical things.", readFile(root, "tags/critical.md"))
	})

	t.Run("removes the file of a pending delete", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/obsolete.md", "Obsolete things.")
		file := index.PendingFile{URI: mustParseURI(t, "scio://tags/obsolete"), Delete: true}
		// when
		err := outbox.Apply(root, file)
		// then
		assert.NoError(t, err)
		assert.NoFileExists(t, filepath.Join(root, "tags", "obsolete.md"))
	})
}

func mustParseURI(t testing.TB, raw string) *uri.URI {
	t.Helper()
	u, err := uri.Parse(raw)
	if err != nil {
		t.Fatalf("uri.Parse(%q): unexpected error: %v", raw, err)
	}
	return u
}

func mustOpenIndex(t testing.TB, root string) (*index.Index, *sql.DB) {
	t.Helper()
	path := filepath.Join(root, "knowledge.db")

	idx, err := index.Open(path)
	if err != nil {
		t.Fatalf("index.Open(%q): unexpected error: %v", path, err)
	}
	t.Cleanup(func() { _ = idx.Close() })

	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("sql.Open(%q): unexpected error: %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return idx, db
}

func mustAddPendingWrite(t testing.TB, db *sql.DB, rawURI, content string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO outbox (entity_uri, file_path, operation, file_content) VALUES (?, '', 'write', ?)", rawURI, content); err != nil {
		t.Fatalf("adding a pending write for %s: unexpected error: %v", rawURI, err)
	}
}

func mustAddPendingDelete(t testing.TB, db *sql.DB, rawURI string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO outbox (entity_uri, file_path, operation) VALUES (?, '', 'delete')", rawURI); err != nil {
		t.Fatalf("adding a pending delete for %s: unexpected error: %v", rawURI, err)
	}
}

func mustWriteFile(t testing.TB, root, relPath, content string) {
	t.Helper()
	fileName := filepath.Join(root, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fileName), 0o750); err != nil {
		t.Fatalf("creating the folder for %s: unexpected error: %v", relPath, err)
	}
	if err := os.WriteFile(fileName, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: unexpected error: %v", relPath, err)
	}
}

func countPending(db *sql.DB) int {
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM outbox").Scan(&count); err != nil {
		return -1
	}
	return count
}

func readFile(root, relPath string) string {
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relPath)))
	if err != nil {
		return ""
	}
	return string(content)
}

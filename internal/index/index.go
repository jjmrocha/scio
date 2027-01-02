package index

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jjmrocha/go-algo/fn"
	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
)

const memoryPath = ":memory:"

const connectionSettings = "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"

// clearEntities empties entities last, because the other tables refer to it.
const clearEntities = `
DELETE FROM entity_tags;
DELETE FROM entity_relations;
DELETE FROM tag_broader;
DELETE FROM tag_allowed_entities;
DELETE FROM relation_constraints;
DELETE FROM relation_allowed_src;
DELETE FROM relation_allowed_tgt;
DELETE FROM entities;`

//go:embed schema.sql
var schema string

type Index struct {
	db *sql.DB
}

func Open(path string) (*Index, error) {
	db, err := sql.Open("sqlite", path+connectionSettings)
	if err != nil {
		return nil, fmt.Errorf("failed to open database %q: %w", path, err)
	}

	if path == memoryPath {
		db.SetMaxOpenConns(1)
	}

	if err := createTables(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to prepare database %q: %w", path, err)
	}

	return &Index{db: db}, nil
}

func (i *Index) Close() error {
	return i.db.Close()
}

func createTables(db *sql.DB) error {
	if err := db.Ping(); err != nil {
		return err
	}

	_, err := db.Exec(schema)
	return err
}

func (i *Index) AddEntities(entities []storage.EntityFile) error {
	tx, err := i.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to start a transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	if err := insertEntities(tx, entities); err != nil {
		return err
	}

	return tx.Commit()
}

func insertEntities(tx *sql.Tx, entities []storage.EntityFile) error {
	stmt, err := tx.Prepare("INSERT INTO entities (uri, entity_type, name, file_path) VALUES (?, ?, ?, ?)")
	if err != nil {
		return fmt.Errorf("failed to prepare the entity insert: %w", err)
	}

	defer func() { _ = stmt.Close() }()

	for _, e := range entities {
		if _, err := stmt.Exec(e.URI.Raw, e.URI.Entity, nullableName(e.Name), e.Path); err != nil {
			return fmt.Errorf("failed to record %s: %w", e.URI, err)
		}

		if err := insertTags(tx, e.URI.Raw, e.Tags); err != nil {
			return err
		}

		if err := insertRelations(tx, e.URI.Raw, e.Relations); err != nil {
			return err
		}
	}

	return nil
}

func insertTags(tx *sql.Tx, address string, tags []string) error {
	for _, tag := range tags {
		_, err := tx.Exec("INSERT INTO entity_tags (entity_uri, tag_uri) VALUES (?, ?) ON CONFLICT DO NOTHING", address, strings.ToLower(tag))
		if err != nil {
			return fmt.Errorf("failed to record the tags of %s: %w", address, err)
		}
	}

	return nil
}

func insertRelations(tx *sql.Tx, address string, relations []model.RelationRef) error {
	for _, relation := range relations {
		_, err := tx.Exec(
			"INSERT INTO entity_relations (source_uri, relation_type_uri, target_uri) VALUES (?, ?, ?) ON CONFLICT DO NOTHING",
			address, strings.ToLower(relation.Type), strings.ToLower(relation.Target),
		)
		if err != nil {
			return fmt.Errorf("failed to record the relations of %s: %w", address, err)
		}
	}

	return nil
}

func nullableName(name string) sql.NullString {
	return sql.NullString{String: name, Valid: name != ""}
}

var ErrAlreadyExists = errors.New("entity already exists")

var ErrParentNotFound = errors.New("parent entity not found")

// CreateEntity holds the write lock while readFile and check run, so they must not call the index.
// check runs once the address is free and the parent exists. It can read other entities with load,
// and returns the other entities that change with this one. They are saved in the same transaction.
// A nil check means that there is nothing to check.
func (i *Index) CreateEntity(
	ctx context.Context,
	u *uri.URI,
	entity EntityState,
	readFile func(u *uri.URI) ([]byte, error),
	check func(load LoadFunc) ([]EntityChange, error),
) error {
	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start a transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	exists, err := entityExists(ctx, tx, u.Raw)
	if err != nil {
		return err
	}

	if exists {
		return ErrAlreadyExists
	}

	if parent, parentErr := u.ParentURI(); parentErr == nil {
		exists, err = entityExists(ctx, tx, parent)
		if err != nil {
			return err
		}

		if !exists {
			return ErrParentNotFound
		}
	}

	var changes []EntityChange

	if check != nil {
		load := func(u *uri.URI) ([]byte, error) {
			return currentContent(ctx, tx, u, readFile)
		}

		if changes, err = check(load); err != nil {
			return err
		}
	}

	file := storage.EntityFile{URI: u, Name: entity.Name, Tags: entity.Tags, Relations: entity.Relations, Path: storage.FilePath(u)}
	if err = insertEntities(tx, []storage.EntityFile{file}); err != nil {
		return err
	}

	if err = queueWrite(ctx, tx, u, entity.Content); err != nil {
		return err
	}

	for _, change := range changes {
		if err = saveState(ctx, tx, change.URI, change.State); err != nil {
			return err
		}
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to save %s: %w", u, err)
	}

	return nil
}

var ErrNotFound = errors.New("entity not found")

// LoadFunc returns the current content of an entity, or ErrNotFound.
type LoadFunc func(u *uri.URI) ([]byte, error)

// EntityState is the new state of an entity. Tags and Relations are the full lists, not only the changed ones.
type EntityState struct {
	Name      string
	Tags      []string
	Relations []model.RelationRef
	Content   []byte
}

// EntityChange is an existing entity and its new state.
type EntityChange struct {
	URI   *uri.URI
	State EntityState
}

// UpdateEntity holds the write lock while readFile and change run, so they must not call the index.
// change can read other entities with load, which works only while change runs.
func (i *Index) UpdateEntity(
	ctx context.Context,
	u *uri.URI,
	readFile func(u *uri.URI) ([]byte, error),
	change func(current []byte, load LoadFunc) (EntityState, error),
) error {
	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start a transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	load := func(u *uri.URI) ([]byte, error) {
		return currentContent(ctx, tx, u, readFile)
	}

	current, err := load(u)
	if err != nil {
		return err
	}

	update, err := change(current, load)
	if err != nil {
		return err
	}

	if err = saveState(ctx, tx, u, update); err != nil {
		return err
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to save %s: %w", u, err)
	}

	return nil
}

func saveState(ctx context.Context, tx *sql.Tx, u *uri.URI, state EntityState) error {
	_, err := tx.ExecContext(ctx, "UPDATE entities SET name = ? WHERE uri = ?", nullableName(state.Name), u.Raw)
	if err != nil {
		return fmt.Errorf("failed to update %s: %w", u, err)
	}

	if _, err = tx.ExecContext(ctx, "DELETE FROM entity_tags WHERE entity_uri = ?", u.Raw); err != nil {
		return fmt.Errorf("failed to clear the tags of %s: %w", u, err)
	}

	if err = insertTags(tx, u.Raw, state.Tags); err != nil {
		return err
	}

	if _, err = tx.ExecContext(ctx, "DELETE FROM entity_relations WHERE source_uri = ?", u.Raw); err != nil {
		return fmt.Errorf("failed to clear the relations of %s: %w", u, err)
	}

	if err = insertRelations(tx, u.Raw, state.Relations); err != nil {
		return err
	}

	return queueWrite(ctx, tx, u, state.Content)
}

const maxUsageExamples = 10

// InUseError says that other entities use the one to delete. Examples has the addresses of some of them.
type InUseError struct {
	Count    int
	Examples []string
}

func (e *InUseError) Error() string { return fmt.Sprintf("used by %d entities", e.Count) }

// DeleteEntity deletes a tag or a relation type that nothing uses.
// It holds the write lock while readFile and check run, so they must not call the index.
func (i *Index) DeleteEntity(
	ctx context.Context,
	u *uri.URI,
	readFile func(u *uri.URI) ([]byte, error),
	check func(current []byte) error,
) error {
	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start a transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	current, err := currentContent(ctx, tx, u, readFile)
	if err != nil {
		return err
	}

	if err = check(current); err != nil {
		return err
	}

	if err = findUsage(ctx, tx, u); err != nil {
		return err
	}

	if err = removeEntity(ctx, tx, u); err != nil {
		return err
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("failed to delete %s: %w", u, err)
	}

	return nil
}

const tagUsage = `
SELECT uri, COUNT(*) OVER ()
FROM (SELECT entity_uri AS user_uri FROM entity_tags WHERE tag_uri = ?)` + usageByKnowledge

const relationUsage = `
SELECT uri, COUNT(*) OVER ()
FROM (SELECT DISTINCT source_uri AS user_uri FROM entity_relations WHERE relation_type_uri = ?)` + usageByKnowledge

const usageByKnowledge = `
JOIN entities ON uri = user_uri
WHERE entity_type IN ('context', 'domain', 'concept')
ORDER BY uri
LIMIT ?`

// findUsage returns an *InUseError when a context, domain or concept uses the tag or relation type.
func findUsage(ctx context.Context, tx *sql.Tx, u *uri.URI) error {
	var usage string

	switch u.Entity {
	case model.EntityTypeTag:
		usage = tagUsage
	case model.EntityTypeRelation:
		usage = relationUsage
	default:
		return fmt.Errorf("a %s cannot be deleted", u.Entity)
	}

	rows, err := tx.QueryContext(ctx, usage, u.Raw, maxUsageExamples)
	if err != nil {
		return fmt.Errorf("failed to look for entities that use %s: %w", u, err)
	}

	defer func() { _ = rows.Close() }()

	var inUse InUseError

	for rows.Next() {
		var address string

		if err := rows.Scan(&address, &inUse.Count); err != nil {
			return fmt.Errorf("failed to read an entity that uses %s: %w", u, err)
		}

		inUse.Examples = append(inUse.Examples, address)
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to look for entities that use %s: %w", u, err)
	}

	if inUse.Count > 0 {
		return &inUse
	}

	return nil
}

// DeleteKnowledge deletes a context, a domain or a concept with everything inside it, and the relations from outside
// that point to any of them. It returns the addresses of the entities that had such a relation.
// check gets the entities inside u, and can refuse the delete.
// unlink returns the state of an entity without the relations to u or to an address inside u.
// It holds the write lock while readFile, check and unlink run, so they must not call the index.
func (i *Index) DeleteKnowledge(
	ctx context.Context,
	u *uri.URI,
	readFile func(u *uri.URI) ([]byte, error),
	check func(current []byte, inside []*uri.URI) error,
	unlink func(source *uri.URI, current []byte) (EntityState, error),
) ([]string, error) {
	if u.Entity == model.EntityTypeTag || u.Entity == model.EntityTypeRelation {
		return nil, fmt.Errorf("a %s cannot be deleted", u.Entity)
	}

	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to start a transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	current, err := currentContent(ctx, tx, u, readFile)
	if err != nil {
		return nil, err
	}

	inside, err := findInside(ctx, tx, u)
	if err != nil {
		return nil, err
	}

	if err = check(current, inside); err != nil {
		return nil, err
	}

	referrers, err := findReferrers(ctx, tx, u)
	if err != nil {
		return nil, err
	}

	for _, source := range referrers {
		if err = unlinkEntity(ctx, tx, source, readFile, unlink); err != nil {
			return nil, fmt.Errorf("%s has a relation to %s and cannot be changed: %w", source, u, err)
		}
	}

	for _, removed := range append(inside, u) {
		if err = removeEntity(ctx, tx, removed); err != nil {
			return nil, err
		}
	}

	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to delete %s: %w", u, err)
	}

	return fn.Map(referrers, func(source *uri.URI) string { return source.Raw }), nil
}

// findInside returns the entities inside u, ordered by address.
// Their addresses start with u and a slash. '0' is the character after '/', and a range can use the database index.
func findInside(ctx context.Context, tx *sql.Tx, u *uri.URI) ([]*uri.URI, error) {
	inside, err := queryAddresses(ctx, tx, `
SELECT uri
FROM entities
WHERE uri > ?1 || '/' AND uri < ?1 || '0'
ORDER BY uri`, u.Raw)
	if err != nil {
		return nil, fmt.Errorf("failed to look for entities inside %s: %w", u, err)
	}

	return inside, nil
}

// findReferrers returns the contexts, domains and concepts outside u with a relation to u
// or to an address inside u, ordered by address.
func findReferrers(ctx context.Context, tx *sql.Tx, u *uri.URI) ([]*uri.URI, error) {
	// CROSS JOIN makes SQLite start from the relations. Otherwise it can read every entity.
	referrers, err := queryAddresses(ctx, tx, `
SELECT DISTINCT uri
FROM entity_relations
CROSS JOIN entities ON uri = source_uri
WHERE (target_uri = ?1 OR (target_uri > ?1 || '/' AND target_uri < ?1 || '0'))
  AND NOT (source_uri = ?1 OR (source_uri > ?1 || '/' AND source_uri < ?1 || '0'))
  AND entity_type IN ('context', 'domain', 'concept')
ORDER BY uri`, u.Raw)
	if err != nil {
		return nil, fmt.Errorf("failed to look for relations to %s: %w", u, err)
	}

	return referrers, nil
}

func queryAddresses(ctx context.Context, tx *sql.Tx, query, address string) ([]*uri.URI, error) {
	rows, err := tx.QueryContext(ctx, query, address)
	if err != nil {
		return nil, err
	}

	defer func() { _ = rows.Close() }()

	var found []*uri.URI

	for rows.Next() {
		var raw string

		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}

		u, err := uri.Parse(raw)
		if err != nil {
			return nil, err
		}

		found = append(found, u)
	}

	return found, rows.Err()
}

func unlinkEntity(
	ctx context.Context,
	tx *sql.Tx,
	source *uri.URI,
	readFile func(u *uri.URI) ([]byte, error),
	unlink func(source *uri.URI, current []byte) (EntityState, error),
) error {
	current, err := currentContent(ctx, tx, source, readFile)
	if err != nil {
		return err
	}

	state, err := unlink(source, current)
	if err != nil {
		return err
	}

	return saveState(ctx, tx, source, state)
}

func removeEntity(ctx context.Context, tx *sql.Tx, u *uri.URI) error {
	for _, statement := range []string{
		"DELETE FROM entity_tags WHERE entity_uri = ?",
		"DELETE FROM entity_relations WHERE source_uri = ?",
		"DELETE FROM entities WHERE uri = ?",
	} {
		if _, err := tx.ExecContext(ctx, statement, u.Raw); err != nil {
			return fmt.Errorf("failed to remove %s from the index: %w", u, err)
		}
	}

	return queueDelete(ctx, tx, u)
}

func currentContent(ctx context.Context, tx *sql.Tx, u *uri.URI, readFile func(u *uri.URI) ([]byte, error)) ([]byte, error) {
	exists, err := entityExists(ctx, tx, u.Raw)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, ErrNotFound
	}

	pending, found, err := readPendingFile(tx, u.Raw)
	if err != nil {
		return nil, err
	}

	if found && !pending.Delete {
		return pending.Content, nil
	}

	return readFile(u)
}

func queueWrite(ctx context.Context, tx *sql.Tx, u *uri.URI, content []byte) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO outbox (entity_uri, file_path, operation, file_content) VALUES (?, ?, 'write', ?)
ON CONFLICT (entity_uri) DO UPDATE SET
    file_path = excluded.file_path,
    operation = excluded.operation,
    file_content = excluded.file_content`,
		u.Raw, storage.FilePath(u), content)
	if err != nil {
		return fmt.Errorf("failed to queue the file of %s: %w", u, err)
	}

	return nil
}

func queueDelete(ctx context.Context, tx *sql.Tx, u *uri.URI) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO outbox (entity_uri, file_path, operation, file_content) VALUES (?, ?, 'delete', NULL)
ON CONFLICT (entity_uri) DO UPDATE SET
    file_path = excluded.file_path,
    operation = excluded.operation,
    file_content = excluded.file_content`,
		u.Raw, storage.FilePath(u))
	if err != nil {
		return fmt.Errorf("failed to queue the delete of %s: %w", u, err)
	}

	return nil
}

func entityExists(ctx context.Context, tx *sql.Tx, address string) (bool, error) {
	var exists bool

	err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM entities WHERE uri = ?)", address).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to look up %s: %w", address, err)
	}

	return exists, nil
}

func (i *Index) Rebuild(
	ctx context.Context,
	apply func(PendingFile) error,
	scan func() ([]storage.EntityFile, error),
) (int, error) {
	for {
		if err := i.FlushOutbox(ctx, apply); err != nil {
			return 0, fmt.Errorf("failed to apply the pending file changes:\n%w", err)
		}

		if err := ctx.Err(); err != nil {
			return 0, err
		}

		count, replaced, err := i.replaceEntities(scan)
		if err != nil || replaced {
			return count, err
		}
	}
}

// replaceEntities scans while it holds the write lock. Without it, an entity that
// another process creates during the scan would be missing from the index.
// It replaces nothing when the outbox has entries, because their files are outdated.
func (i *Index) replaceEntities(scan func() ([]storage.EntityFile, error)) (int, bool, error) {
	tx, err := i.db.Begin()
	if err != nil {
		return 0, false, fmt.Errorf("failed to start a transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var pending bool

	err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM outbox)").Scan(&pending)
	if err != nil {
		return 0, false, fmt.Errorf("failed to check the outbox: %w", err)
	}

	if pending {
		return 0, false, nil
	}

	entities, err := scan()
	if err != nil {
		return 0, false, err
	}

	if _, err := tx.Exec(clearEntities); err != nil {
		return 0, false, fmt.Errorf("failed to clear the index: %w", err)
	}

	if err := insertEntities(tx, entities); err != nil {
		return 0, false, err
	}

	if err := tx.Commit(); err != nil {
		return 0, false, fmt.Errorf("failed to save the rebuilt index: %w", err)
	}

	return len(entities), true, nil
}

func (i *Index) EntityPath(u *uri.URI) (string, bool, error) {
	var relPath string

	err := i.db.QueryRow("SELECT file_path FROM entities WHERE uri = ?", u.Raw).Scan(&relPath)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}

	if err != nil {
		return "", false, fmt.Errorf("failed to look up %s: %w", u, err)
	}

	return relPath, true, nil
}

type EntitySummary struct {
	URI  string
	Name string
}

func (i *Index) ListEntities(c *uri.Collection) ([]EntitySummary, error) {
	prefix := c.MemberPrefix()

	rows, err := i.db.Query(
		"SELECT uri, name FROM entities WHERE entity_type = ? AND substr(uri, 1, ?) = ? ORDER BY uri",
		c.Entity, len(prefix), prefix,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list %s: %w", c.Raw, err)
	}

	defer func() { _ = rows.Close() }()

	summaries := []EntitySummary{}

	for rows.Next() {
		var summary EntitySummary
		var name sql.NullString

		if err := rows.Scan(&summary.URI, &name); err != nil {
			return nil, fmt.Errorf("failed to read a member of %s: %w", c.Raw, err)
		}

		summary.Name = name.String
		summaries = append(summaries, summary)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to list %s: %w", c.Raw, err)
	}

	return summaries, nil
}

type PendingFile struct {
	URI     *uri.URI
	Delete  bool
	Content []byte
}

// FlushOutbox pauses between two changes for as long as it held the write lock.
// Without the pause, other writers rarely get the lock until the outbox is empty.
func (i *Index) FlushOutbox(ctx context.Context, apply func(PendingFile) error) error {
	pending, err := i.pendingAddresses()
	if err != nil {
		return err
	}

	var failures []error

	for n, address := range pending {
		if ctx.Err() != nil {
			break
		}

		held, err := i.flushEntry(address, apply)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", address, err))
		}

		if n < len(pending)-1 {
			pause(ctx, held)
		}
	}

	return errors.Join(failures...)
}

func pause(ctx context.Context, duration time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(duration):
	}
}

func (i *Index) pendingAddresses() ([]string, error) {
	rows, err := i.db.Query("SELECT entity_uri FROM outbox ORDER BY rowid")
	if err != nil {
		return nil, fmt.Errorf("failed to list the outbox: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var addresses []string

	for rows.Next() {
		var address string

		if err := rows.Scan(&address); err != nil {
			return nil, fmt.Errorf("failed to read an outbox entry: %w", err)
		}

		addresses = append(addresses, address)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to list the outbox: %w", err)
	}

	return addresses, nil
}

// flushEntry holds the write lock while apply runs. Without it, another process
// could write a newer version that this one then overwrites.
// It returns how long it held the lock.
func (i *Index) flushEntry(address string, apply func(PendingFile) error) (held time.Duration, err error) {
	tx, err := i.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("failed to start a transaction: %w", err)
	}

	locked := time.Now()

	defer func() {
		_ = tx.Rollback()
		held = time.Since(locked)
	}()

	file, found, err := readPendingFile(tx, address)
	if err != nil || !found {
		return 0, err
	}

	if err = apply(file); err != nil {
		return 0, err
	}

	if _, err = tx.Exec("DELETE FROM outbox WHERE entity_uri = ?", address); err != nil {
		return 0, fmt.Errorf("failed to remove the outbox entry: %w", err)
	}

	return 0, tx.Commit()
}

func readPendingFile(tx *sql.Tx, address string) (PendingFile, bool, error) {
	var file PendingFile

	err := tx.QueryRow("SELECT operation = 'delete', file_content FROM outbox WHERE entity_uri = ?", address).
		Scan(&file.Delete, &file.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return PendingFile{}, false, nil
	}

	if err != nil {
		return PendingFile{}, false, fmt.Errorf("failed to read the outbox entry: %w", err)
	}

	file.URI, err = uri.Parse(address)
	if err != nil {
		return PendingFile{}, false, err
	}

	return file, true, nil
}

func (i *Index) PendingContent(u *uri.URI) ([]byte, bool, error) {
	var content []byte

	err := i.db.QueryRow("SELECT file_content FROM outbox WHERE entity_uri = ? AND operation = 'write'", u.Raw).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, fmt.Errorf("failed to look up pending content of %s: %w", u, err)
	}

	return content, true, nil
}

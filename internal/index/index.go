package index

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
)

const memoryPath = ":memory:"

const connectionSettings = "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"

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

	stmt, err := tx.Prepare("INSERT INTO entities (uri, entity_type, name, file_path) VALUES (?, ?, ?, ?)")
	if err != nil {
		return fmt.Errorf("failed to prepare the entity insert: %w", err)
	}

	defer func() { _ = stmt.Close() }()

	for _, e := range entities {
		name := sql.NullString{String: e.Name, Valid: e.Name != ""}

		if _, err := stmt.Exec(e.URI.Raw, e.URI.Entity, name, e.Path); err != nil {
			return fmt.Errorf("failed to record %s: %w", e.URI, err)
		}
	}

	return tx.Commit()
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

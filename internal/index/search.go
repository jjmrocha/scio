package index

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jjmrocha/go-algo/fn"
	"github.com/sahilm/fuzzy"

	"github.com/jjmrocha/scio/internal/uri"
)

type FoundEntity struct {
	Entity string
	URI    string
	Name   string
}

// FindByName expects a query of at most 32 characters: the score of the fuzzy
// library overflows from about 40 matching characters in a row.
func (i *Index) FindByName(ctx context.Context, query string, scope *uri.URI, limit int) ([]FoundEntity, error) {
	candidates, err := i.knowledgeIn(ctx, scope)
	if err != nil {
		return nil, err
	}

	matches := fuzzy.FindFrom(query, searchTexts(candidates))
	best := matches[:min(limit, len(matches))]

	return fn.Map(best, func(m fuzzy.Match) FoundEntity { return candidates[m.Index] }), nil
}

type searchTexts []FoundEntity

func (s searchTexts) Len() int { return len(s) }

func (s searchTexts) String(i int) string {
	slug := s[i].URI[strings.LastIndex(s[i].URI, "/")+1:]
	return s[i].Name + " " + slug
}

// knowledgeIn returns the contexts, domains and concepts in scope, ordered by address.
func (i *Index) knowledgeIn(ctx context.Context, scope *uri.URI) ([]FoundEntity, error) {
	scopeURI := ""

	if scope != nil {
		_, found, err := i.EntityPath(scope)
		if err != nil {
			return nil, err
		}

		if !found {
			return nil, ErrNotFound
		}

		scopeURI = scope.Raw
	}

	rows, err := i.db.QueryContext(ctx, `
SELECT entity_type, uri, name FROM entities
WHERE entity_type IN ('context', 'domain', 'concept')
  AND (?1 = '' OR uri = ?1 OR substr(uri, 1, length(?1) + 1) = ?1 || '/')
ORDER BY uri`, scopeURI)
	if err != nil {
		return nil, fmt.Errorf("failed to read the entities to search: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var entities []FoundEntity

	for rows.Next() {
		var entity FoundEntity
		var name sql.NullString

		if err := rows.Scan(&entity.Entity, &entity.URI, &name); err != nil {
			return nil, fmt.Errorf("failed to read an entity to search: %w", err)
		}

		entity.Name = name.String
		entities = append(entities, entity)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the entities to search: %w", err)
	}

	return entities, nil
}

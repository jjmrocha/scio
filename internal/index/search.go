package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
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

// knowledgeInScope is an SQL condition on entities. Parameter 1 is the scope address, or empty for everywhere.
const knowledgeInScope = `entity_type IN ('context', 'domain', 'concept')
  AND (?1 = '' OR uri = ?1 OR substr(uri, 1, length(?1) + 1) = ?1 || '/')`

// knowledgeIn returns the contexts, domains and concepts in scope, ordered by address.
func (i *Index) knowledgeIn(ctx context.Context, scope *uri.URI) ([]FoundEntity, error) {
	scopeURI, err := i.scopeAddress(scope)
	if err != nil {
		return nil, err
	}

	return i.queryEntities(ctx, `
SELECT entity_type, uri, name FROM entities
WHERE `+knowledgeInScope+`
ORDER BY uri`, scopeURI)
}

// queryEntities expects a query that selects the type, the address and the name of entities.
func (i *Index) queryEntities(ctx context.Context, query string, args ...any) ([]FoundEntity, error) {
	rows, err := i.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to read the entities to search: %w", err)
	}

	defer func() { _ = rows.Close() }()

	entities := []FoundEntity{}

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

// MissingError names an address that the index does not have. It matches ErrNotFound.
type MissingError struct {
	URI *uri.URI
}

func (e *MissingError) Error() string { return fmt.Sprintf("%s: %v", e.URI, ErrNotFound) }

func (e *MissingError) Unwrap() error { return ErrNotFound }

func (i *Index) checkExists(u *uri.URI) error {
	_, found, err := i.EntityPath(u)
	if err != nil {
		return err
	}

	if !found {
		return &MissingError{URI: u}
	}

	return nil
}

func (i *Index) scopeAddress(scope *uri.URI) (string, error) {
	if scope == nil {
		return "", nil
	}

	if err := i.checkExists(scope); err != nil {
		return "", err
	}

	return scope.Raw, nil
}

type TaggedEntity struct {
	FoundEntity
	MatchedTags []string
}

func (i *Index) FindByTag(ctx context.Context, tags []*uri.URI, matchAll bool, scope *uri.URI) ([]TaggedEntity, error) {
	for _, tag := range tags {
		if err := i.checkExists(tag); err != nil {
			return nil, err
		}
	}

	scopeURI, err := i.scopeAddress(scope)
	if err != nil {
		return nil, err
	}

	searched := distinctAddresses(tags)

	found, err := i.entitiesWithAnyTag(ctx, searched, scopeURI)
	if err != nil {
		return nil, err
	}

	if matchAll {
		found = slices.DeleteFunc(found, func(e TaggedEntity) bool { return len(e.MatchedTags) < len(searched) })
	}

	return found, nil
}

func distinctAddresses(uris []*uri.URI) []string {
	var addresses []string

	for _, u := range uris {
		if !slices.Contains(addresses, u.Raw) {
			addresses = append(addresses, u.Raw)
		}
	}

	return addresses
}

// entitiesWithAnyTag orders the entities by address, and the matched tags of each one as in tags.
// CROSS JOIN makes SQLite start from the tags. Otherwise it reads every entity.
func (i *Index) entitiesWithAnyTag(ctx context.Context, tags []string, scopeURI string) ([]TaggedEntity, error) {
	tagList, err := json.Marshal(tags)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the tags to search: %w", err)
	}

	rows, err := i.db.QueryContext(ctx, `
SELECT entity_type, uri, name, searched.value
FROM json_each(?2) AS searched
CROSS JOIN entity_tags ON tag_uri = searched.value
CROSS JOIN entities ON uri = entity_uri
WHERE `+knowledgeInScope+`
ORDER BY uri, searched.key`, scopeURI, string(tagList))
	if err != nil {
		return nil, fmt.Errorf("failed to search by tag: %w", err)
	}

	defer func() { _ = rows.Close() }()

	entities := []TaggedEntity{}

	for rows.Next() {
		var entity FoundEntity
		var name sql.NullString
		var tag string

		if err := rows.Scan(&entity.Entity, &entity.URI, &name, &tag); err != nil {
			return nil, fmt.Errorf("failed to read a tagged entity: %w", err)
		}

		entity.Name = name.String

		if last := len(entities) - 1; last >= 0 && entities[last].URI == entity.URI {
			entities[last].MatchedTags = append(entities[last].MatchedTags, tag)
			continue
		}

		entities = append(entities, TaggedEntity{FoundEntity: entity, MatchedTags: []string{tag}})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to search by tag: %w", err)
	}

	return entities, nil
}

// RelationQuery asks for the entities that have a relation to a target. A nil Scope means everywhere.
type RelationQuery struct {
	Relation *uri.URI
	Target   *uri.URI
	Scope    *uri.URI
}

func (i *Index) FindByRelation(ctx context.Context, query RelationQuery) ([]FoundEntity, error) {
	for _, u := range []*uri.URI{query.Relation, query.Target} {
		if err := i.checkExists(u); err != nil {
			return nil, err
		}
	}

	scopeURI, err := i.scopeAddress(query.Scope)
	if err != nil {
		return nil, err
	}

	// CROSS JOIN makes SQLite start from the relations. Otherwise it can read every entity.
	return i.queryEntities(ctx, `
SELECT entity_type, uri, name
FROM entity_relations
CROSS JOIN entities ON uri = source_uri
WHERE relation_type_uri = ?2 AND target_uri = ?3 AND `+knowledgeInScope+`
ORDER BY uri`, scopeURI, query.Relation.Raw, query.Target.Raw)
}

package index_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
)

func TestFindByName(t *testing.T) {
	shop := index.FoundEntity{Entity: "context", URI: "scio://contexts/shop", Name: "E-Commerce Platform"}
	shop2 := index.FoundEntity{Entity: "context", URI: "scio://contexts/shop-2", Name: "Second Store"}
	rules := index.FoundEntity{Entity: "domain", URI: "scio://contexts/shop/domains/rules", Name: "Business Rules"}
	rules2 := index.FoundEntity{Entity: "domain", URI: "scio://contexts/shop-2/domains/rules", Name: "Business Rules"}
	discount := index.FoundEntity{Entity: "concept", URI: "scio://contexts/shop/domains/rules/concepts/price-cut", Name: "Discount Calculation"}
	engine := index.FoundEntity{Entity: "concept", URI: "scio://contexts/shop/domains/tools/concepts/engine", Name: "Rule Engine"}
	entities := []index.FoundEntity{
		engine, rules2, discount, shop2, rules, shop,
		{Entity: "domain", URI: "scio://contexts/shop/domains/tools", Name: "Tools"},
		{Entity: "tag", URI: "scio://tags/rule"},
		{Entity: "relation", URI: "scio://contexts/shop/relations/rule"},
	}

	t.Run("returns the matches, best first", func(t *testing.T) {
		tests := []struct {
			name     string
			query    string
			scope    string
			limit    int
			expected []index.FoundEntity
		}{
			{name: "part of a name", query: "commerce", limit: 10, expected: []index.FoundEntity{shop}},
			{name: "slug", query: "price-cut", limit: 10, expected: []index.FoundEntity{discount}},
			{name: "other case", query: "DISCOUNT", limit: 10, expected: []index.FoundEntity{discount}},
			{name: "equal scores by address, without tags and relation types", query: "rule", limit: 10, expected: []index.FoundEntity{engine, rules2, rules}},
			{name: "limit keeps the best", query: "rule", limit: 1, expected: []index.FoundEntity{engine}},
			{name: "context without the one that starts with the same slug", query: "rule", scope: "scio://contexts/shop", limit: 10, expected: []index.FoundEntity{engine, rules}},
			{name: "context finds itself", query: "platform", scope: "scio://contexts/shop", limit: 10, expected: []index.FoundEntity{shop}},
			{name: "domain finds itself and its concepts only", query: "u", scope: "scio://contexts/shop/domains/rules", limit: 10, expected: []index.FoundEntity{rules, discount}},
			{name: "no match", query: "xyz", limit: 10, expected: []index.FoundEntity{}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				idx := mustSearchIndex(t, entities)
				var scope *uri.URI
				if tc.scope != "" {
					scope = mustParseURI(t, tc.scope)
				}
				// when
				result, err := idx.FindByName(t.Context(), tc.query, scope, tc.limit)
				// then
				assert.NoError(t, err)
				assert.Equal(t, tc.expected, result)
			})
		}
	})

	t.Run("exact name ranks first for a query of 32 characters", func(t *testing.T) {
		// given
		const query = "Shipping Costs and Delivery Time"
		require.Len(t, query, 32)
		exact := index.FoundEntity{Entity: "context", URI: "scio://contexts/b", Name: query}
		idx := mustSearchIndex(t, []index.FoundEntity{
			{Entity: "context", URI: "scio://contexts/a", Name: "Shipping Costs, Fees and Delivery Timetable"},
			exact,
		})
		// when
		result, err := idx.FindByName(t.Context(), query, nil, 2)
		// then
		assert.NoError(t, err)
		require.Len(t, result, 2)
		assert.Equal(t, exact, result[0])
	})

	t.Run("unknown scope", func(t *testing.T) {
		// given
		idx := mustSearchIndex(t, entities)
		scope := mustParseURI(t, "scio://contexts/sho")
		// when
		result, err := idx.FindByName(t.Context(), "rule", scope, 10)
		// then
		assert.ErrorIs(t, err, index.ErrNotFound)
		assert.Nil(t, result)
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustSearchIndex(t, entities)
		require.NoError(t, idx.Close())
		// when
		_, err := idx.FindByName(t.Context(), "rule", nil, 10)
		// then
		assert.ErrorContains(t, err, "database is closed")
	})
}

func mustSearchIndex(t testing.TB, entities []index.FoundEntity) *index.Index {
	t.Helper()
	idx := mustOpen(t, ":memory:")
	t.Cleanup(func() { _ = idx.Close() })
	files := make([]storage.EntityFile, 0, len(entities))
	for _, entity := range entities {
		u := mustParseURI(t, entity.URI)
		files = append(files, storage.EntityFile{URI: u, Name: entity.Name, Path: storage.FilePath(u)})
	}
	mustAddEntities(t, idx, files...)
	return idx
}

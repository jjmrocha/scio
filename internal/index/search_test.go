package index_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/index"
	"github.com/jjmrocha/scio/internal/model"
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

func TestFindByTag(t *testing.T) {
	const critical, rule, open, local = "scio://tags/critical", "scio://tags/rule", "scio://tags/open", "scio://contexts/shop/tags/local"
	files := []storage.EntityFile{
		{URI: mustParseURI(t, critical)},
		{URI: mustParseURI(t, rule)},
		{URI: mustParseURI(t, open)},
		{URI: mustParseURI(t, local)},
		{URI: mustParseURI(t, "scio://contexts/shop-2"), Name: "Second Store", Tags: []string{critical}},
		{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Tags: []string{rule, critical, "scio://tags/unknown"}},
		{URI: mustParseURI(t, "scio://contexts/shop/domains/rules"), Name: "Rules", Tags: []string{rule}},
		{URI: mustParseURI(t, "scio://contexts/shop/domains/rules/concepts/discount"), Name: "Discount", Tags: []string{local, "scio://tags/CRITICAL"}},
		{URI: mustParseURI(t, "scio://contexts/shop/domains/tools"), Name: "Tools"},
	}
	found := func(entity, address, name string, matched ...string) index.TaggedEntity {
		return index.TaggedEntity{Entity: entity, URI: address, Name: name, MatchedTags: matched}
	}
	shop := func(matched ...string) index.TaggedEntity {
		return found("context", "scio://contexts/shop", "Shop", matched...)
	}
	shop2 := found("context", "scio://contexts/shop-2", "Second Store", critical)
	rules := found("domain", "scio://contexts/shop/domains/rules", "Rules", rule)
	discount := func(matched ...string) index.TaggedEntity {
		return found("concept", "scio://contexts/shop/domains/rules/concepts/discount", "Discount", matched...)
	}

	t.Run("returns the entities by address", func(t *testing.T) {
		tests := []struct {
			name     string
			tags     []string
			matchAll bool
			scope    string
			expected []index.TaggedEntity
		}{
			{name: "one tag", tags: []string{critical}, expected: []index.TaggedEntity{shop(critical), shop2, discount(critical)}},
			{name: "any tag, matched tags in the searched order", tags: []string{critical, rule}, expected: []index.TaggedEntity{shop(critical, rule), shop2, rules, discount(critical)}},
			{name: "every tag", tags: []string{rule, critical}, matchAll: true, expected: []index.TaggedEntity{shop(rule, critical)}},
			{name: "every tag, one repeated", tags: []string{critical, critical}, matchAll: true, expected: []index.TaggedEntity{shop(critical), shop2, discount(critical)}},
			{name: "every tag, no entity has them all", tags: []string{rule, local}, matchAll: true, expected: []index.TaggedEntity{}},
			{name: "tag of a context", tags: []string{local}, expected: []index.TaggedEntity{discount(local)}},
			{name: "context without the one that starts with the same slug", tags: []string{critical}, scope: "scio://contexts/shop", expected: []index.TaggedEntity{shop(critical), discount(critical)}},
			{name: "domain finds itself and its concepts", tags: []string{critical, rule}, scope: "scio://contexts/shop/domains/rules", expected: []index.TaggedEntity{rules, discount(critical)}},
			{name: "unused tag", tags: []string{open}, expected: []index.TaggedEntity{}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				idx := mustLinkedIndex(t, files)
				tags := mustParseURIs(t, tc.tags)
				var scope *uri.URI
				if tc.scope != "" {
					scope = mustParseURI(t, tc.scope)
				}
				// when
				result, err := idx.FindByTag(t.Context(), tags, tc.matchAll, scope)
				// then
				assert.NoError(t, err)
				assert.Equal(t, tc.expected, result)
			})
		}
	})

	t.Run("finds an entity whose tag was created later", func(t *testing.T) {
		// given
		idx := mustLinkedIndex(t, files)
		unknown := mustParseURI(t, "scio://tags/unknown")
		require.NoError(t, idx.CreateEntity(t.Context(), unknown, index.EntityState{Content: []byte("Now known.\n")}, nil, nil))
		// when
		result, err := idx.FindByTag(t.Context(), []*uri.URI{unknown}, false, nil)
		// then
		assert.NoError(t, err)
		assert.Equal(t, []index.TaggedEntity{shop("scio://tags/unknown")}, result)
	})

	t.Run("names the missing address", func(t *testing.T) {
		tests := []struct {
			name     string
			tags     []string
			scope    string
			expected string
		}{
			{name: "tag that only a file names", tags: []string{critical, "scio://tags/unknown"}, scope: "scio://contexts/shop", expected: "scio://tags/unknown"},
			{name: "scope", tags: []string{critical}, scope: "scio://contexts/sho", expected: "scio://contexts/sho"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				idx := mustLinkedIndex(t, files)
				tags := mustParseURIs(t, tc.tags)
				scope := mustParseURI(t, tc.scope)
				// when
				result, err := idx.FindByTag(t.Context(), tags, false, scope)
				// then
				assert.ErrorIs(t, err, index.ErrNotFound)
				var missing *index.MissingError
				require.ErrorAs(t, err, &missing)
				assert.Equal(t, tc.expected, missing.URI.Raw)
				assert.Nil(t, result)
			})
		}
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustLinkedIndex(t, files)
		require.NoError(t, idx.Close())
		// when
		_, err := idx.FindByTag(t.Context(), mustParseURIs(t, []string{critical}), false, nil)
		// then
		assert.ErrorContains(t, err, "database is closed")
	})
}

func TestFindByRelation(t *testing.T) {
	const uses, owns, bank, shopURI = "scio://relations/uses", "scio://relations/owns", "scio://contexts/bank", "scio://contexts/shop"
	files := []storage.EntityFile{
		{URI: mustParseURI(t, uses)},
		{URI: mustParseURI(t, owns)},
		{URI: mustParseURI(t, bank), Name: "Bank"},
		{URI: mustParseURI(t, "scio://contexts/shop-2"), Name: "Second Store", Relations: []model.RelationRef{{Type: uses, Target: bank}}},
		{URI: mustParseURI(t, shopURI), Name: "Shop", Relations: []model.RelationRef{{Type: uses, Target: bank}, {Type: uses, Target: "scio://contexts/unknown"}, {Type: "scio://relations/unknown", Target: bank}}},
		{URI: mustParseURI(t, "scio://contexts/shop/domains/rules"), Name: "Rules", Relations: []model.RelationRef{{Type: owns, Target: bank}, {Type: uses, Target: shopURI}}},
		{URI: mustParseURI(t, "scio://contexts/shop/domains/rules/concepts/discount"), Name: "Discount", Relations: []model.RelationRef{{Type: "scio://relations/USES", Target: "scio://contexts/BANK"}}},
	}
	shop := index.FoundEntity{Entity: "context", URI: shopURI, Name: "Shop"}
	shop2 := index.FoundEntity{Entity: "context", URI: "scio://contexts/shop-2", Name: "Second Store"}
	rules := index.FoundEntity{Entity: "domain", URI: "scio://contexts/shop/domains/rules", Name: "Rules"}
	discount := index.FoundEntity{Entity: "concept", URI: "scio://contexts/shop/domains/rules/concepts/discount", Name: "Discount"}

	t.Run("returns the entities by address", func(t *testing.T) {
		tests := []struct {
			name     string
			relation string
			target   string
			scope    string
			expected []index.FoundEntity
		}{
			{name: "everywhere", relation: uses, target: bank, expected: []index.FoundEntity{shop, shop2, discount}},
			{name: "other type, same target", relation: owns, target: bank, expected: []index.FoundEntity{rules}},
			{name: "same type, other target", relation: uses, target: shopURI, expected: []index.FoundEntity{rules}},
			{name: "context without the one that starts with the same slug", relation: uses, target: bank, scope: shopURI, expected: []index.FoundEntity{shop, discount}},
			{name: "domain finds its concepts", relation: uses, target: bank, scope: "scio://contexts/shop/domains/rules", expected: []index.FoundEntity{discount}},
			{name: "context of the target only", relation: uses, target: bank, scope: bank, expected: []index.FoundEntity{}},
			{name: "reverse direction is not followed", relation: owns, target: "scio://contexts/shop/domains/rules", expected: []index.FoundEntity{}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				idx := mustLinkedIndex(t, files)
				query := index.RelationQuery{Relation: mustParseURI(t, tc.relation), Target: mustParseURI(t, tc.target)}
				if tc.scope != "" {
					query.Scope = mustParseURI(t, tc.scope)
				}
				// when
				result, err := idx.FindByRelation(t.Context(), query)
				// then
				assert.NoError(t, err)
				assert.Equal(t, tc.expected, result)
			})
		}
	})

	t.Run("finds an entity whose target was created later", func(t *testing.T) {
		// given
		idx := mustLinkedIndex(t, files)
		unknown := mustParseURI(t, "scio://contexts/unknown")
		require.NoError(t, idx.CreateEntity(t.Context(), unknown, index.EntityState{Name: "Now Known", Content: []byte("Now known.\n")}, nil, nil))
		// when
		result, err := idx.FindByRelation(t.Context(), index.RelationQuery{Relation: mustParseURI(t, uses), Target: unknown})
		// then
		assert.NoError(t, err)
		assert.Equal(t, []index.FoundEntity{shop}, result)
	})

	t.Run("names the missing address", func(t *testing.T) {
		tests := []struct {
			name     string
			relation string
			target   string
			scope    string
			expected string
		}{
			{name: "relation type that only a file names", relation: "scio://relations/unknown", target: bank, scope: shopURI, expected: "scio://relations/unknown"},
			{name: "target that only a file names", relation: uses, target: "scio://contexts/unknown", scope: shopURI, expected: "scio://contexts/unknown"},
			{name: "scope", relation: uses, target: bank, scope: "scio://contexts/sho", expected: "scio://contexts/sho"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				idx := mustLinkedIndex(t, files)
				query := index.RelationQuery{Relation: mustParseURI(t, tc.relation), Target: mustParseURI(t, tc.target), Scope: mustParseURI(t, tc.scope)}
				// when
				result, err := idx.FindByRelation(t.Context(), query)
				// then
				assert.ErrorIs(t, err, index.ErrNotFound)
				var missing *index.MissingError
				require.ErrorAs(t, err, &missing)
				assert.Equal(t, tc.expected, missing.URI.Raw)
				assert.Nil(t, result)
			})
		}
	})

	t.Run("closed index", func(t *testing.T) {
		// given
		idx := mustLinkedIndex(t, files)
		require.NoError(t, idx.Close())
		// when
		_, err := idx.FindByRelation(t.Context(), index.RelationQuery{Relation: mustParseURI(t, uses), Target: mustParseURI(t, bank)})
		// then
		assert.ErrorContains(t, err, "database is closed")
	})
}

func mustParseURIs(t testing.TB, addresses []string) []*uri.URI {
	t.Helper()
	uris := make([]*uri.URI, 0, len(addresses))
	for _, address := range addresses {
		uris = append(uris, mustParseURI(t, address))
	}
	return uris
}

func mustLinkedIndex(t testing.TB, files []storage.EntityFile) *index.Index {
	t.Helper()
	idx := mustOpen(t, ":memory:")
	t.Cleanup(func() { _ = idx.Close() })
	for _, file := range files {
		file.Path = storage.FilePath(file.URI)
		mustAddEntities(t, idx, file)
	}
	return idx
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

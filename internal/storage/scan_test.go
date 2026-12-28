package storage_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/model"
	"github.com/jjmrocha/scio/internal/storage"
)

func TestScanEntities(t *testing.T) {
	t.Run("folders without files give an empty list", func(t *testing.T) {
		// given
		root := t.TempDir()
		require.NoError(t, storage.InitRootDirs(root))
		// when
		result, err := storage.ScanEntities(root)
		// then
		assert.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("reads every kind of entity file", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", entityHeader("tag", "scio://tags/critical", ""))
		mustWriteFile(t, root, "relations/implements.md", entityHeader("relation", "scio://relations/implements", ""))
		mustWriteFile(t, root, "contexts/shop/context.md", entityHeader("context", "scio://contexts/shop", "Shop"))
		mustWriteFile(t, root, "contexts/shop/tags/local.md", entityHeader("tag", "scio://contexts/shop/tags/local", ""))
		mustWriteFile(t, root, "contexts/shop/relations/owns.md", entityHeader("relation", "scio://contexts/shop/relations/owns", ""))
		mustWriteFile(t, root, "contexts/shop/domains/rules/domain.md", entityHeader("domain", "scio://contexts/shop/domains/rules", "Rules"))
		mustWriteFile(t, root, "contexts/shop/domains/rules/discount.md", entityHeader("concept", "scio://contexts/shop/domains/rules/concepts/discount", "Discount"))
		// when
		result, err := storage.ScanEntities(root)
		// then
		assert.NoError(t, err)
		expected := []storage.EntityFile{
			{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
			{URI: mustParseURI(t, "scio://relations/implements"), Path: "relations/implements.md"},
			{URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop", Path: "contexts/shop/context.md"},
			{URI: mustParseURI(t, "scio://contexts/shop/tags/local"), Path: "contexts/shop/tags/local.md"},
			{URI: mustParseURI(t, "scio://contexts/shop/relations/owns"), Path: "contexts/shop/relations/owns.md"},
			{URI: mustParseURI(t, "scio://contexts/shop/domains/rules"), Name: "Rules", Path: "contexts/shop/domains/rules/domain.md"},
			{URI: mustParseURI(t, "scio://contexts/shop/domains/rules/concepts/discount"), Name: "Discount", Path: "contexts/shop/domains/rules/discount.md"},
		}
		assert.ElementsMatch(t, expected, result)
	})

	t.Run("reads the tags of an entity", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "contexts/shop/context.md",
			"---\nentity: context\nuri: scio://contexts/shop\nname: Shop\ntags:\n    - scio://tags/critical\n    - scio://tags/rule\n---\n")
		// when
		result, err := storage.ScanEntities(root)
		// then
		assert.NoError(t, err)
		expected := []storage.EntityFile{{
			URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop",
			Tags: []string{"scio://tags/critical", "scio://tags/rule"}, Path: "contexts/shop/context.md",
		}}
		assert.Equal(t, expected, result)
	})

	t.Run("reads the relations of an entity", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "contexts/shop/context.md",
			"---\nentity: context\nuri: scio://contexts/shop\nname: Shop\nrelations:\n    - type: scio://relations/uses\n      target: scio://contexts/bank\n---\n")
		// when
		result, err := storage.ScanEntities(root)
		// then
		assert.NoError(t, err)
		expected := []storage.EntityFile{{
			URI: mustParseURI(t, "scio://contexts/shop"), Name: "Shop",
			Relations: []model.RelationRef{{Type: "scio://relations/uses", Target: "scio://contexts/bank"}}, Path: "contexts/shop/context.md",
		}}
		assert.Equal(t, expected, result)
	})

	t.Run("ignores files that are not entity files", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", entityHeader("tag", "scio://tags/critical", ""))
		mustWriteFile(t, root, "README.md", "# Knowledge store\n")
		mustWriteFile(t, root, ".git/config", "[core]\n")
		mustWriteFile(t, root, "tags/notes.txt", "not an entity\n")
		mustWriteFile(t, root, "knowledge.db", "binary\n")
		// when
		result, err := storage.ScanEntities(root)
		// then
		assert.NoError(t, err)
		expected := []storage.EntityFile{
			{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
		}
		assert.Equal(t, expected, result)
	})

	t.Run("missing folders count as empty", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", entityHeader("tag", "scio://tags/critical", ""))
		// when
		result, err := storage.ScanEntities(root)
		// then
		assert.NoError(t, err)
		expected := []storage.EntityFile{
			{URI: mustParseURI(t, "scio://tags/critical"), Path: "tags/critical.md"},
		}
		assert.Equal(t, expected, result)
	})

	t.Run("bad files", func(t *testing.T) {
		tests := []struct {
			name           string
			path           string
			content        string
			expectedReason string
		}{
			{
				name:           "no header",
				path:           "tags/critical.md",
				content:        "just text\n",
				expectedReason: "content does not start with YAML frontmatter delimiter",
			},
			{
				name:           "invalid YAML",
				path:           "tags/critical.md",
				content:        "---\nentity: [\n---\n",
				expectedReason: "invalid YAML header",
			},
			{
				name:           "tags is not a list",
				path:           "contexts/shop/context.md",
				content:        "---\nentity: context\nuri: scio://contexts/shop\nname: Shop\ntags: critical\n---\n",
				expectedReason: "invalid YAML header",
			},
			{
				name:           "relations is not a list",
				path:           "contexts/shop/context.md",
				content:        "---\nentity: context\nuri: scio://contexts/shop\nname: Shop\nrelations: uses\n---\n",
				expectedReason: "invalid YAML header",
			},
			{
				name:           "unknown entity type",
				path:           "tags/critical.md",
				content:        entityHeader("widget", "scio://tags/critical", ""),
				expectedReason: "unknown entity type",
			},
			{
				name:           "invalid address",
				path:           "tags/critical.md",
				content:        entityHeader("tag", "scio://tags/Critical", ""),
				expectedReason: "invalid address in the uri field",
			},
			{
				name:           "entity field disagrees with the address",
				path:           "tags/critical.md",
				content:        entityHeader("relation", "scio://tags/critical", ""),
				expectedReason: "the address is for a tag, but the entity field says relation",
			},
			{
				name:           "address belongs to another path",
				path:           "tags/critical.md",
				content:        entityHeader("tag", "scio://tags/urgent", ""),
				expectedReason: "the address belongs in tags/urgent.md",
			},
			{
				name:           "context without a name",
				path:           "contexts/shop/context.md",
				content:        entityHeader("context", "scio://contexts/shop", ""),
				expectedReason: "missing name",
			},
			{
				name:           "domain without a name",
				path:           "contexts/shop/domains/rules/domain.md",
				content:        entityHeader("domain", "scio://contexts/shop/domains/rules", ""),
				expectedReason: "missing name",
			},
			{
				name:           "concept without a name",
				path:           "contexts/shop/domains/rules/discount.md",
				content:        entityHeader("concept", "scio://contexts/shop/domains/rules/concepts/discount", ""),
				expectedReason: "missing name",
			},
			{
				name:           "uppercase file name",
				path:           "tags/Critical.md",
				content:        entityHeader("tag", "scio://tags/critical", ""),
				expectedReason: "the address belongs in tags/critical.md",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				root := t.TempDir()
				mustWriteFile(t, root, tc.path, tc.content)
				// when
				result, err := storage.ScanEntities(root)
				// then
				assert.ErrorContains(t, err, tc.path+": "+tc.expectedReason)
				assert.Nil(t, result)
			})
		}
	})

	t.Run("reports every bad file", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", entityHeader("tag", "scio://tags/critical", ""))
		mustWriteFile(t, root, "tags/broken.md", "just text\n")
		mustWriteFile(t, root, "contexts/shop/context.md", entityHeader("context", "scio://contexts/shop", ""))
		// when
		result, err := storage.ScanEntities(root)
		// then
		assert.ErrorContains(t, err, "tags/broken.md: ")
		assert.ErrorContains(t, err, "contexts/shop/context.md: ")
		assert.Nil(t, result)
	})
}

func entityHeader(entityType, rawURI, name string) string {
	header := "---\nentity: " + entityType + "\nschema: 1\nuri: " + rawURI + "\n"
	if name != "" {
		header += "name: " + name + "\n"
	}
	return header + "---\nDescription.\n"
}

func mustWriteFile(t testing.TB, rootDir, relPath, content string) {
	t.Helper()
	fileName := filepath.Join(rootDir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fileName), 0o750); err != nil {
		t.Fatalf("creating the folder for %s: unexpected error: %v", relPath, err)
	}
	if err := os.WriteFile(fileName, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: unexpected error: %v", relPath, err)
	}
}

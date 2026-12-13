package storage_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jjmrocha/go-algo/fn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jjmrocha/scio/internal/storage"
	"github.com/jjmrocha/scio/internal/uri"
)

const testFileContent = "test file content"

func TestInitRootDirs(t *testing.T) {
	t.Run("creates the top-level folders", func(t *testing.T) {
		// given
		root := t.TempDir()
		// when
		err := storage.InitRootDirs(root)
		// then
		assert.NoError(t, err)
		for _, dir := range []string{"tags", "relations", "contexts"} {
			info, statErr := os.Stat(filepath.Join(root, dir))
			require.NoError(t, statErr)
			assert.True(t, info.IsDir())
		}
	})

	t.Run("succeeds when the folders already exist", func(t *testing.T) {
		// given
		root := t.TempDir()
		require.NoError(t, storage.InitRootDirs(root))
		// when
		err := storage.InitRootDirs(root)
		// then
		assert.NoError(t, err)
	})
}

func TestSaveFile(t *testing.T) {
	t.Run("writes the file at the entity's path", func(t *testing.T) {
		tests := []struct {
			name         string
			rawURI       string
			expectedFile string
		}{
			{
				name:         "global tag",
				rawURI:       "scio://tags/business-rule",
				expectedFile: filepath.Join("tags", "business-rule.md"),
			},
			{
				name:         "context-scoped tag",
				rawURI:       "scio://contexts/ecommerce/tags/local-tag",
				expectedFile: filepath.Join("contexts", "ecommerce", "tags", "local-tag.md"),
			},
			{
				name:         "context",
				rawURI:       "scio://contexts/ecommerce",
				expectedFile: filepath.Join("contexts", "ecommerce", "context.md"),
			},
			{
				name:         "domain",
				rawURI:       "scio://contexts/ecommerce/domains/business-rules",
				expectedFile: filepath.Join("contexts", "ecommerce", "domains", "business-rules", "domain.md"),
			},
			{
				name:         "concept",
				rawURI:       "scio://contexts/ecommerce/domains/business-rules/concepts/discount-calculation",
				expectedFile: filepath.Join("contexts", "ecommerce", "domains", "business-rules", "discount-calculation.md"),
			},
			{
				name:         "global relation",
				rawURI:       "scio://relations/implements",
				expectedFile: filepath.Join("relations", "implements.md"),
			},
			{
				name:         "context-scoped relation",
				rawURI:       "scio://contexts/ecommerce/relations/owns",
				expectedFile: filepath.Join("contexts", "ecommerce", "relations", "owns.md"),
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				// given
				root := t.TempDir()
				u := mustParseURI(t, tc.rawURI)
				content := []byte("hello")
				// when
				err := storage.SaveFile(root, u, content)
				// then
				assert.NoError(t, err)
				result, readErr := os.ReadFile(filepath.Join(root, tc.expectedFile))
				assert.NoError(t, readErr)
				assert.Equal(t, content, result)
			})
		}
	})

	t.Run("overwrites an existing file", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustCreateFile(t, root, "scio://tags/business-rule")
		content := []byte("updated")
		// when
		err := storage.SaveFile(root, u, content)
		// then
		assert.NoError(t, err)
		result, readErr := storage.ReadFile(root, u)
		assert.NoError(t, readErr)
		assert.Equal(t, content, result)
	})

	t.Run("leaves no temporary file", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustParseURI(t, "scio://tags/business-rule")
		// when
		err := storage.SaveFile(root, u, []byte(testFileContent))
		// then
		assert.NoError(t, err)
		assert.Equal(t, []string{"business-rule.md"}, mustFileNames(t, filepath.Join(root, "tags")))
	})

	t.Run("failed save leaves no temporary file", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustParseURI(t, "scio://tags/business-rule")
		require.NoError(t, os.MkdirAll(filepath.Join(root, "tags", "business-rule.md"), 0o750))
		// when
		err := storage.SaveFile(root, u, []byte(testFileContent))
		// then
		assert.Error(t, err)
		assert.Equal(t, []string{"business-rule.md"}, mustFileNames(t, filepath.Join(root, "tags")))
	})
}

func TestReadFile(t *testing.T) {
	t.Run("existing file", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustCreateFile(t, root, "scio://tags/business-rule")
		// when
		result, err := storage.ReadFile(root, u)
		// then
		assert.NoError(t, err)
		expected := []byte(testFileContent)
		assert.Equal(t, expected, result)
	})

	t.Run("missing file", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustParseURI(t, "scio://tags/business-rule")
		// when
		result, err := storage.ReadFile(root, u)
		// then
		assert.Error(t, err)
		assert.Nil(t, result)
	})
}

func TestDeleteFile(t *testing.T) {
	t.Run("removes the file", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustCreateFile(t, root, "scio://tags/business-rule")
		// when
		err := storage.DeleteFile(root, u)
		// then
		assert.NoError(t, err)
		_, statErr := os.Stat(filepath.Join(root, "tags", "business-rule.md"))
		assert.True(t, os.IsNotExist(statErr))
	})

	t.Run("missing file", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustParseURI(t, "scio://tags/business-rule")
		// when
		err := storage.DeleteFile(root, u)
		// then
		assert.NoError(t, err)
	})

	t.Run("context whose own file is already gone still removes its folder", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustParseURI(t, "scio://contexts/ecommerce")
		mustCreateFile(t, root, "scio://contexts/ecommerce/domains/business-rules")
		// when
		err := storage.DeleteFile(root, u)
		// then
		assert.NoError(t, err)
		_, statErr := os.Stat(filepath.Join(root, "contexts", "ecommerce"))
		assert.True(t, os.IsNotExist(statErr))
	})

	t.Run("context removes its folder and everything in it", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustCreateFile(t, root, "scio://contexts/ecommerce")
		mustCreateFile(t, root, "scio://contexts/ecommerce/domains/business-rules")
		// when
		err := storage.DeleteFile(root, u)
		// then
		assert.NoError(t, err)
		_, statErr := os.Stat(filepath.Join(root, "contexts", "ecommerce"))
		assert.True(t, os.IsNotExist(statErr))
	})

	t.Run("domain removes its folder and everything in it", func(t *testing.T) {
		// given
		root := t.TempDir()
		u := mustCreateFile(t, root, "scio://contexts/ecommerce/domains/business-rules")
		mustCreateFile(t, root, "scio://contexts/ecommerce/domains/business-rules/concepts/discount")
		// when
		err := storage.DeleteFile(root, u)
		// then
		assert.NoError(t, err)
		_, statErr := os.Stat(filepath.Join(root, "contexts", "ecommerce", "domains", "business-rules"))
		assert.True(t, os.IsNotExist(statErr))
	})
}

func TestFindFiles(t *testing.T) {
	t.Run("non-recursive lists the top-level entries", func(t *testing.T) {
		// given
		root := mustBuildFindFixture(t)
		var result []string
		// when
		err := storage.FindFiles(root, false, func(filename string) {
			result = append(result, filename)
		})
		// then
		assert.NoError(t, err)
		expected := []string{
			filepath.Join(root, "contexts"),
			filepath.Join(root, "tags"),
		}
		assert.ElementsMatch(t, expected, result)
	})

	t.Run("recursive lists every file", func(t *testing.T) {
		// given
		root := mustBuildFindFixture(t)
		var result []string
		// when
		err := storage.FindFiles(root, true, func(filename string) {
			result = append(result, filename)
		})
		// then
		assert.NoError(t, err)
		expected := []string{
			filepath.Join(root, "tags", "a.md"),
			filepath.Join(root, "tags", "b.md"),
			filepath.Join(root, "contexts", "ecommerce", "context.md"),
			filepath.Join(root, "contexts", "ecommerce", "domains", "rules", "discount.md"),
		}
		assert.ElementsMatch(t, expected, result)
	})

	t.Run("empty folder", func(t *testing.T) {
		// given
		root := t.TempDir()
		var result []string
		// when
		err := storage.FindFiles(root, false, func(filename string) {
			result = append(result, filename)
		})
		// then
		assert.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("missing folder", func(t *testing.T) {
		// given
		folder := filepath.Join(t.TempDir(), "missing")
		// when
		err := storage.FindFiles(folder, false, func(_ string) {})
		// then
		assert.Error(t, err)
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

func mustCreateFile(t testing.TB, rootDir, rawURI string) *uri.URI {
	t.Helper()
	u := mustParseURI(t, rawURI)
	if err := storage.SaveFile(rootDir, u, []byte(testFileContent)); err != nil {
		t.Fatalf("storage.SaveFile(%q): unexpected error: %v", rawURI, err)
	}
	return u
}

func mustFileNames(t testing.TB, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatalf("os.ReadDir(%q): unexpected error: %v", folder, err)
	}
	return fn.Map(entries, func(e os.DirEntry) string { return e.Name() })
}

// mustBuildFindFixture creates:
//
//	root/
//	├── contexts/
//	│   └── ecommerce/
//	│       ├── context.md
//	│       └── domains/
//	│           └── rules/
//	│               └── discount.md
//	└── tags/
//	    ├── a.md
//	    └── b.md
func mustBuildFindFixture(t testing.TB) string {
	t.Helper()
	root := t.TempDir()
	mustCreateFile(t, root, "scio://tags/a")
	mustCreateFile(t, root, "scio://tags/b")
	mustCreateFile(t, root, "scio://contexts/ecommerce")
	mustCreateFile(t, root, "scio://contexts/ecommerce/domains/rules/concepts/discount")
	return root
}

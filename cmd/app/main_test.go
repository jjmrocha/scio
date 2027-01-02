package main

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	t.Run("completes the handshake and creates the root folders and index", func(t *testing.T) {
		// given
		root := filepath.Join(t.TempDir(), "knowledge")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
		// when
		result, err := client.Connect(t.Context(), clientTransport, nil)
		// then
		require.NoError(t, err)
		assert.Equal(t, "scio", result.InitializeResult().ServerInfo.Name)
		for _, name := range []string{"tags", "relations", "contexts", "knowledge.db"} {
			_, statErr := os.Stat(filepath.Join(root, name))
			assert.NoError(t, statErr, name)
		}
		require.NoError(t, result.Close())
		assert.NoError(t, <-done)
	})

	t.Run("returns no error when the client disconnects", func(t *testing.T) {
		// given
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), t.TempDir(), serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		closeErr := session.Close()
		// then
		assert.NoError(t, closeErr)
		assert.NoError(t, <-done)
	})

	t.Run("returns no error when the context is cancelled", func(t *testing.T) {
		// given
		ctx, cancel := context.WithCancel(t.Context())
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(ctx, t.TempDir(), serverTransport)
		session := mustConnect(t, clientTransport)
		t.Cleanup(func() { _ = session.Close() })
		// when
		cancel()
		// then
		assert.NoError(t, <-done)
	})

	t.Run("returns an error when the root is a file", func(t *testing.T) {
		// given
		root := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(root, []byte("not a folder"), 0o600))
		serverTransport, _ := mcp.NewInMemoryTransports()
		// when
		err := run(t.Context(), root, false, serverTransport)
		// then
		assert.Error(t, err)
	})

	t.Run("first start indexes the entity files", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", "---\nentity: tag\nuri: scio://tags/critical\n---\n")
		mustWriteFile(t, root, "contexts/shop/context.md", "---\nentity: context\nuri: scio://contexts/shop\nname: Shop\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
		// when
		result, err := client.Connect(t.Context(), clientTransport, nil)
		// then
		require.NoError(t, err)
		require.NoError(t, result.Close())
		assert.NoError(t, <-done)
		assert.Equal(t, 2, mustCountEntities(t, filepath.Join(root, "knowledge.db")))
	})

	t.Run("first start with a bad file fails and leaves no index", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/broken.md", "just text\n")
		serverTransport, _ := mcp.NewInMemoryTransports()
		// when
		err := run(t.Context(), root, false, serverTransport)
		// then
		assert.ErrorContains(t, err, "tags/broken.md")
		_, statErr := os.Stat(filepath.Join(root, "knowledge.db"))
		assert.ErrorIs(t, statErr, fs.ErrNotExist)
	})

	t.Run("existing index skips the scan", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustRunOnce(t, root)
		mustWriteFile(t, root, "tags/broken.md", "just text\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
		// when
		result, err := client.Connect(t.Context(), clientTransport, nil)
		// then
		require.NoError(t, err)
		require.NoError(t, result.Close())
		assert.NoError(t, <-done)
		assert.Equal(t, 0, mustCountEntities(t, filepath.Join(root, "knowledge.db")))
	})

	t.Run("writes the files left in the outbox by an earlier run", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustRunOnce(t, root)
		mustAddPendingWrite(t, filepath.Join(root, "knowledge.db"), "scio://tags/critical", "Critical things.\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		// when
		done := startRun(t.Context(), root, serverTransport)
		// then
		session := mustConnect(t, clientTransport)
		assert.Eventually(t, func() bool {
			content, err := os.ReadFile(filepath.Join(root, "tags", "critical.md"))
			return err == nil && string(content) == "Critical things.\n"
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("rebuild indexes the files changed outside the server", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/obsolete.md", "---\nentity: tag\nuri: scio://tags/obsolete\n---\n")
		mustRunOnce(t, root)
		require.NoError(t, os.Remove(filepath.Join(root, "tags", "obsolete.md")))
		mustWriteFile(t, root, "tags/critical.md", "---\nentity: tag\nuri: scio://tags/critical\n---\n")
		mustAddPendingWrite(t, filepath.Join(root, "knowledge.db"), "scio://tags/urgent", "---\nentity: tag\nuri: scio://tags/urgent\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRebuild(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags"})
		// then
		require.NoError(t, err)
		require.Len(t, result.Contents, 1)
		assert.JSONEq(t, `[{"uri":"scio://tags/critical"},{"uri":"scio://tags/urgent"}]`, result.Contents[0].Text)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("rebuild without an index does a first start", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", "---\nentity: tag\nuri: scio://tags/critical\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		// when
		done := startRebuild(t.Context(), root, serverTransport)
		// then
		session := mustConnect(t, clientTransport)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
		assert.Equal(t, 1, mustCountEntities(t, filepath.Join(root, "knowledge.db")))
	})

	t.Run("rebuild with a bad file fails and keeps the index", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", "---\nentity: tag\nuri: scio://tags/critical\n---\n")
		mustRunOnce(t, root)
		mustWriteFile(t, root, "tags/broken.md", "just text\n")
		serverTransport, _ := mcp.NewInMemoryTransports()
		// when
		err := run(t.Context(), root, true, serverTransport)
		// then
		assert.ErrorContains(t, err, "tags/broken.md")
		assert.Equal(t, 1, mustCountEntities(t, filepath.Join(root, "knowledge.db")))
	})

	t.Run("rebuild with a pending write that fails stops and keeps the index", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", "---\nentity: tag\nuri: scio://tags/critical\n---\n")
		mustRunOnce(t, root)
		require.NoError(t, os.Mkdir(filepath.Join(root, "tags", "urgent.md"), 0o750))
		mustAddPendingWrite(t, filepath.Join(root, "knowledge.db"), "scio://tags/urgent", "Urgent things.")
		serverTransport, _ := mcp.NewInMemoryTransports()
		// when
		err := run(t.Context(), root, true, serverTransport)
		// then
		assert.ErrorContains(t, err, "scio://tags/urgent")
		assert.Equal(t, 1, mustCountEntities(t, filepath.Join(root, "knowledge.db")))
	})

	t.Run("rebuild that is cancelled returns no error", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustRunOnce(t, root)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		serverTransport, _ := mcp.NewInMemoryTransports()
		// when
		err := run(ctx, root, true, serverTransport)
		// then
		assert.NoError(t, err)
	})

	t.Run("serves the entity resources", func(t *testing.T) {
		// given
		root := t.TempDir()
		content := "---\nentity: tag\nuri: scio://tags/critical\n---\nCritical things.\n"
		mustWriteFile(t, root, "tags/critical.md", content)
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags/critical"})
		// then
		require.NoError(t, err)
		require.Len(t, result.Contents, 1)
		assert.Equal(t, content, result.Contents[0].Text)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("created tag is written to its file", func(t *testing.T) {
		// given
		root := t.TempDir()
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		arguments := map[string]any{
			"uri":              "scio://tags/critical",
			"description":      "Marks the rules that must never break.",
			"allowed-entities": []string{"concept"},
		}
		// when
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tag_create", Arguments: arguments})
		// then
		require.NoError(t, err)
		require.False(t, result.IsError)
		require.Len(t, result.Content, 1)
		text, ok := result.Content[0].(*mcp.TextContent)
		require.True(t, ok)
		assert.Eventually(t, func() bool {
			content, readErr := os.ReadFile(filepath.Join(root, "tags", "critical.md"))
			return readErr == nil && string(content) == text.Text
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("created context, domain and concept are written to their files", func(t *testing.T) {
		// given
		root := t.TempDir()
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		contextText := mustCallTool(t, session, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		domainText := mustCallTool(t, session, "domain_create", entityArguments("scio://contexts/shop/domains/pricing", "Pricing"))
		// when
		conceptText := mustCallTool(t, session, "concept_create", entityArguments("scio://contexts/shop/domains/pricing/concepts/discount", "Discount"))
		// then
		expectedFiles := map[string]string{
			filepath.Join("contexts", "shop", "context.md"):                        contextText,
			filepath.Join("contexts", "shop", "domains", "pricing", "domain.md"):   domainText,
			filepath.Join("contexts", "shop", "domains", "pricing", "discount.md"): conceptText,
		}
		for relPath, expected := range expectedFiles {
			assert.Eventually(t, func() bool {
				content, readErr := os.ReadFile(filepath.Join(root, relPath))
				return readErr == nil && string(content) == expected
			}, 5*time.Second, 10*time.Millisecond, relPath)
		}
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("created tag and relation type inside a context are written to their files", func(t *testing.T) {
		// given
		root := t.TempDir()
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		mustCallTool(t, session, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		tagText := mustCallTool(t, session, "tag_create", map[string]any{
			"uri":              "scio://contexts/shop/tags/critical",
			"description":      "Marks the rules that must never break.",
			"allowed-entities": []string{"concept"},
		})
		// when
		relationText := mustCallTool(t, session, "relation_create", map[string]any{
			"uri":                     "scio://contexts/shop/relations/implements",
			"description":             "A business rule implements a policy.",
			"allowed-source-entities": []string{"concept"},
			"allowed-target-entities": []string{"concept", "domain"},
			"transitive":              false,
			"symmetric":               false,
		})
		// then
		expectedFiles := map[string]string{
			filepath.Join("contexts", "shop", "tags", "critical.md"):        tagText,
			filepath.Join("contexts", "shop", "relations", "implements.md"): relationText,
		}
		for relPath, expected := range expectedFiles {
			assert.Eventually(t, func() bool {
				content, readErr := os.ReadFile(filepath.Join(root, relPath))
				return readErr == nil && string(content) == expected
			}, 5*time.Second, 10*time.Millisecond, relPath)
		}
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("updated context is written to its file", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "contexts/shop/context.md",
			"---\nentity: context\nschema: 1\nuri: scio://contexts/shop\nname: Shop\nversion: 3\n---\nThe old text.\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		updated := mustCallTool(t, session, "context_update", map[string]any{
			"uri": "scio://contexts/shop", "description": "The new text.", "expected_version": 3,
		})
		// then
		assert.Contains(t, updated, "\nversion: 4\n")
		assert.Contains(t, updated, "\nThe new text.\n")
		assert.Eventually(t, func() bool {
			content, readErr := os.ReadFile(filepath.Join(root, "contexts", "shop", "context.md"))
			return readErr == nil && string(content) == updated
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("added source is written to the concept file", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "contexts/shop/domains/pricing/discount.md",
			"---\nentity: concept\nschema: 1\nuri: scio://contexts/shop/domains/pricing/concepts/discount\nname: Discount\nversion: 3\n---\nThe text.\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		result := mustCallTool(t, session, "concept_add_source", map[string]any{
			"uri": "scio://contexts/shop/domains/pricing/concepts/discount", "type": "file", "href": "src/pricing/discount.go",
		})
		// then
		assert.JSONEq(t, `{"uri":"scio://contexts/shop/domains/pricing/concepts/discount","version":4,"action":"source added"}`, result)
		assert.Eventually(t, func() bool {
			content, readErr := os.ReadFile(filepath.Join(root, "contexts", "shop", "domains", "pricing", "discount.md"))
			return readErr == nil && strings.Contains(string(content), "\nsources:\n    - type: file\n      href: src/pricing/discount.go\n")
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("added tag is written to the context file", func(t *testing.T) {
		// given
		root := t.TempDir()
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		mustCallTool(t, session, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		mustCallTool(t, session, "tag_create", map[string]any{
			"uri": "scio://tags/critical", "description": "Critical things.", "allowed-entities": []string{"context"},
		})
		// when
		result := mustCallTool(t, session, "context_add_tag", map[string]any{"uri": "scio://contexts/shop", "tag": "scio://tags/critical"})
		// then
		assert.JSONEq(t, `{"uri":"scio://contexts/shop","version":2,"action":"tag added"}`, result)
		assert.Eventually(t, func() bool {
			content, readErr := os.ReadFile(filepath.Join(root, "contexts", "shop", "context.md"))
			return readErr == nil && strings.Contains(string(content), "\ntags:\n    - scio://tags/critical\n")
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("tag and relation from a create call are written to the concept file", func(t *testing.T) {
		// given
		root := t.TempDir()
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		mustCallTool(t, session, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		mustCallTool(t, session, "domain_create", entityArguments("scio://contexts/shop/domains/pricing", "Pricing"))
		mustCallTool(t, session, "tag_create", map[string]any{"uri": "scio://tags/critical", "description": "Critical things.", "allowed-entities": []string{}})
		arguments := entityArguments("scio://contexts/shop/domains/pricing/concepts/discount", "Discount")
		arguments["tags"] = []string{"scio://tags/critical"}
		mustCallTool(t, session, "relation_create", map[string]any{
			"uri": "scio://relations/uses", "description": "Uses another one.", "allowed-source-entities": []string{},
			"allowed-target-entities": []string{}, "transitive": false, "symmetric": false,
		})
		arguments["relations"] = []any{map[string]any{"type": "scio://relations/uses", "target": "scio://contexts/shop"}}
		// when
		mustCallTool(t, session, "concept_create", arguments)
		// then
		assert.Eventually(t, func() bool {
			content, readErr := os.ReadFile(filepath.Join(root, "contexts", "shop", "domains", "pricing", "discount.md"))
			return readErr == nil && strings.Contains(string(content), "\ntags:\n    - scio://tags/critical\nrelations:\n    - type: scio://relations/uses\n      target: scio://contexts/shop\n")
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("file of a deleted tag is removed", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", "---\nentity: tag\nschema: 1\nuri: scio://tags/critical\nversion: 3\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		result := mustCallTool(t, session, "tag_delete", map[string]any{"uri": "scio://tags/critical", "expected_version": 3})
		// then
		assert.JSONEq(t, `{"uri":"scio://tags/critical","deleted":true,"action":"deleted"}`, result)
		assert.Eventually(t, func() bool {
			_, statErr := os.Stat(filepath.Join(root, "tags", "critical.md"))
			return errors.Is(statErr, fs.ErrNotExist)
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("deleted concept is gone from its file and from the file that points to it", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "contexts/shop/domains/rules/policy.md", "---\nentity: concept\nschema: 1\nuri: scio://contexts/shop/domains/rules/concepts/policy\nname: Policy\nversion: 3\n---\n")
		mustWriteFile(t, root, "contexts/shop/context.md", "---\nentity: context\nschema: 1\nuri: scio://contexts/shop\nname: Shop\nversion: 1\nrelations:\n    - type: scio://relations/uses\n      target: scio://contexts/shop/domains/rules/concepts/policy\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		mustCallTool(t, session, "concept_delete", map[string]any{"uri": "scio://contexts/shop/domains/rules/concepts/policy", "expected_version": 3})
		// then
		assert.Eventually(t, func() bool {
			_, statErr := os.Stat(filepath.Join(root, "contexts", "shop", "domains", "rules", "policy.md"))
			content, readErr := os.ReadFile(filepath.Join(root, "contexts", "shop", "context.md"))
			return errors.Is(statErr, fs.ErrNotExist) && readErr == nil && strings.Contains(string(content), "\nrelations: []\n")
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("folder of a deleted domain is removed, also a file that was added by hand", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "contexts/shop/context.md", "---\nentity: context\nschema: 1\nuri: scio://contexts/shop\nname: Shop\nversion: 1\n---\n")
		mustWriteFile(t, root, "contexts/shop/domains/rules/domain.md", "---\nentity: domain\nschema: 1\nuri: scio://contexts/shop/domains/rules\nname: Rules\nversion: 3\n---\n")
		mustWriteFile(t, root, "contexts/shop/domains/rules/policy.md", "---\nentity: concept\nschema: 1\nuri: scio://contexts/shop/domains/rules/concepts/policy\nname: Policy\nversion: 1\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		mustWriteFile(t, root, "contexts/shop/domains/rules/notes.md", "Added by hand.\n")
		// when
		result := mustCallTool(t, session, "domain_delete", map[string]any{"uri": "scio://contexts/shop/domains/rules", "expected_version": 3, "confirm": true})
		// then
		assert.JSONEq(t, `{"uri":"scio://contexts/shop/domains/rules","deleted":true,"action":"deleted","deleted_count":1,"updated_entities":[]}`, result)
		assert.Eventually(t, func() bool {
			_, statErr := os.Stat(filepath.Join(root, "contexts", "shop", "domains", "rules"))
			return errors.Is(statErr, fs.ErrNotExist)
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("link between two tags is written to both files", func(t *testing.T) {
		// given
		root := t.TempDir()
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		mustCallTool(t, session, "tag_create", map[string]any{"uri": "scio://tags/rule", "description": "Any rule.", "allowed-entities": []string{}})
		// when
		mustCallTool(t, session, "tag_create", map[string]any{
			"uri": "scio://tags/pricing-rule", "description": "A rule about prices.", "allowed-entities": []string{}, "broader": []string{"scio://tags/rule"},
		})
		// then
		assert.Eventually(t, func() bool {
			rule, ruleErr := os.ReadFile(filepath.Join(root, "tags", "rule.md"))
			pricing, pricingErr := os.ReadFile(filepath.Join(root, "tags", "pricing-rule.md"))
			return ruleErr == nil && pricingErr == nil &&
				strings.Contains(string(rule), "\nversion: 2\n") && strings.Contains(string(rule), "\nnarrower:\n    - scio://tags/pricing-rule\n") &&
				strings.Contains(string(pricing), "\nbroader:\n    - scio://tags/rule\n")
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("folder of a deleted context is removed", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "contexts/shop/context.md", "---\nentity: context\nschema: 1\nuri: scio://contexts/shop\nname: Shop\nversion: 3\n---\n")
		mustWriteFile(t, root, "contexts/shop/tags/local.md", "---\nentity: tag\nschema: 1\nuri: scio://contexts/shop/tags/local\nversion: 1\n---\n")
		mustWriteFile(t, root, "contexts/shop/domains/rules/domain.md", "---\nentity: domain\nschema: 1\nuri: scio://contexts/shop/domains/rules\nname: Rules\nversion: 1\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		mustCallTool(t, session, "context_delete", map[string]any{"uri": "scio://contexts/shop", "expected_version": 3, "confirm": true})
		// then
		assert.Eventually(t, func() bool {
			_, statErr := os.Stat(filepath.Join(root, "contexts", "shop"))
			return errors.Is(statErr, fs.ErrNotExist)
		}, 5*time.Second, 10*time.Millisecond)
		assert.DirExists(t, filepath.Join(root, "contexts"))
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("added relation is written to the context file", func(t *testing.T) {
		// given
		root := t.TempDir()
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		mustCallTool(t, session, "context_create", entityArguments("scio://contexts/shop", "Shop"))
		mustCallTool(t, session, "context_create", entityArguments("scio://contexts/bank", "Bank"))
		mustCallTool(t, session, "relation_create", map[string]any{
			"uri": "scio://relations/uses", "description": "Uses another one.", "allowed-source-entities": []string{"context"},
			"allowed-target-entities": []string{"context"}, "transitive": false, "symmetric": false,
		})
		// when
		result := mustCallTool(t, session, "context_add_relation", map[string]any{
			"uri": "scio://contexts/shop", "relation": "scio://relations/uses", "target": "scio://contexts/bank",
		})
		// then
		assert.JSONEq(t, `{"uri":"scio://contexts/shop","version":2,"action":"relation added"}`, result)
		assert.Eventually(t, func() bool {
			content, readErr := os.ReadFile(filepath.Join(root, "contexts", "shop", "context.md"))
			return readErr == nil && strings.Contains(string(content), "\nrelations:\n    - type: scio://relations/uses\n      target: scio://contexts/bank\n")
		}, 5*time.Second, 10*time.Millisecond)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("finds entities by a relation from a file and by one that an agent adds", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "relations/uses.md", "---\nentity: relation\nschema: 1\nuri: scio://relations/uses\nversion: 1\n---\n")
		mustWriteFile(t, root, "contexts/bank/context.md", "---\nentity: context\nschema: 1\nuri: scio://contexts/bank\nname: Bank\nversion: 1\n---\n")
		mustWriteFile(t, root, "contexts/mall/context.md", "---\nentity: context\nschema: 1\nuri: scio://contexts/mall\nname: Mall\nversion: 1\nrelations:\n    - type: scio://relations/uses\n      target: scio://contexts/bank\n---\n")
		mustWriteFile(t, root, "contexts/shop/context.md", "---\nentity: context\nschema: 1\nuri: scio://contexts/shop\nname: Shop\nversion: 1\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		mustCallTool(t, session, "context_add_relation", map[string]any{"uri": "scio://contexts/shop", "relation": "scio://relations/uses", "target": "scio://contexts/bank"})
		// when
		result := mustCallTool(t, session, "find_by_relation", map[string]any{"relation": "scio://relations/uses", "target": "scio://contexts/bank"})
		// then
		assert.JSONEq(t, `[{"entity":"context","uri":"scio://contexts/mall","name":"Mall"},{"entity":"context","uri":"scio://contexts/shop","name":"Shop"}]`, result)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("finds an entity by a tag from its file and by a tag that an agent adds", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", "---\nentity: tag\nschema: 1\nuri: scio://tags/critical\nversion: 1\n---\n")
		mustWriteFile(t, root, "tags/rule.md", "---\nentity: tag\nschema: 1\nuri: scio://tags/rule\nversion: 1\n---\n")
		mustWriteFile(t, root, "contexts/shop/context.md", "---\nentity: context\nschema: 1\nuri: scio://contexts/shop\nname: Shop\nversion: 1\ntags:\n    - scio://tags/critical\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		mustCallTool(t, session, "context_add_tag", map[string]any{"uri": "scio://contexts/shop", "tag": "scio://tags/rule"})
		// when
		result := mustCallTool(t, session, "find_by_tag", map[string]any{"tags": []string{"scio://tags/critical", "scio://tags/rule"}, "match_all": true})
		// then
		assert.JSONEq(t, `[{"entity":"context","uri":"scio://contexts/shop","name":"Shop","matched_tags":["scio://tags/critical","scio://tags/rule"]}]`, result)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})

	t.Run("serves the collection resources", func(t *testing.T) {
		// given
		root := t.TempDir()
		mustWriteFile(t, root, "tags/critical.md", "---\nentity: tag\nuri: scio://tags/critical\n---\n")
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		done := startRun(t.Context(), root, serverTransport)
		session := mustConnect(t, clientTransport)
		// when
		result, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "scio://tags"})
		// then
		require.NoError(t, err)
		require.Len(t, result.Contents, 1)
		assert.JSONEq(t, `[{"uri":"scio://tags/critical"}]`, result.Contents[0].Text)
		require.NoError(t, session.Close())
		assert.NoError(t, <-done)
	})
}

func mustRunOnce(t testing.TB, root string) {
	t.Helper()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	done := startRun(t.Context(), root, serverTransport)
	session := mustConnect(t, clientTransport)
	if err := session.Close(); err != nil {
		t.Fatalf("closing the client session: unexpected error: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("run: unexpected error: %v", err)
	}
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

func mustCountEntities(t testing.TB, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open(%q): unexpected error: %v", path, err)
	}
	defer func() { _ = db.Close() }()

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM entities").Scan(&count); err != nil {
		t.Fatalf("counting entities: unexpected error: %v", err)
	}
	return count
}

func mustAddPendingWrite(t testing.TB, path, rawURI, content string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open(%q): unexpected error: %v", path, err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec("INSERT INTO outbox (entity_uri, file_path, operation, file_content) VALUES (?, '', 'write', ?)", rawURI, content); err != nil {
		t.Fatalf("adding an outbox entry: unexpected error: %v", err)
	}
}

func startRun(ctx context.Context, root string, transport mcp.Transport) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, root, false, transport)
	}()
	return done
}

func startRebuild(ctx context.Context, root string, transport mcp.Transport) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, root, true, transport)
	}()
	return done
}

func mustConnect(t testing.TB, transport mcp.Transport) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
	session, err := client.Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatalf("client.Connect: unexpected error: %v", err)
	}
	return session
}

func entityArguments(address, name string) map[string]any {
	return map[string]any{"uri": address, "name": name, "description": "Holds what the team knows about this subject."}
}

func mustCallTool(t testing.TB, session *mcp.ClientSession, tool string, arguments map[string]any) string {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: unexpected error: %v", tool, err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("%s: expected one content item, got %d", tool, len(result.Content))
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s: expected text content, got %T", tool, result.Content[0])
	}
	if result.IsError {
		t.Fatalf("%s: unexpected error result: %s", tool, text.Text)
	}
	return text.Text
}

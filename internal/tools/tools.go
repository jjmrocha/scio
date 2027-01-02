package tools

import (
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjmrocha/scio/internal/index"
)

const schemaVersion = 1
const firstVersion = 1

// maxDescriptionBytes limits every description, so that a mistake cannot fill knowledge.db.
const maxDescriptionBytes = 1 << 20

type handlers struct {
	idx     *index.Index
	rootDir string
	wake    func()
	now     func() time.Time
}

func Register(server *mcp.Server, idx *index.Index, rootDir string, wake func(), now func() time.Time) {
	h := &handlers{idx: idx, rootDir: rootDir, wake: wake, now: now}

	mcp.AddTool(server, tagCreateTool, h.tagCreate)
	mcp.AddTool(server, relationCreateTool, h.relationCreate)
	mcp.AddTool(server, contextCreateTool, h.contextCreate)
	mcp.AddTool(server, domainCreateTool, h.domainCreate)
	mcp.AddTool(server, conceptCreateTool, h.conceptCreate)

	mcp.AddTool(server, tagUpdateTool, h.tagUpdate)
	mcp.AddTool(server, relationUpdateTool, h.relationUpdate)
	mcp.AddTool(server, contextUpdateTool, h.contextUpdate)
	mcp.AddTool(server, domainUpdateTool, h.domainUpdate)
	mcp.AddTool(server, conceptUpdateTool, h.conceptUpdate)

	mcp.AddTool(server, tagDeleteTool, h.tagDelete)
	mcp.AddTool(server, relationDeleteTool, h.relationDelete)
	mcp.AddTool(server, contextDeleteTool, h.contextDelete)
	mcp.AddTool(server, domainDeleteTool, h.domainDelete)
	mcp.AddTool(server, conceptDeleteTool, h.conceptDelete)

	mcp.AddTool(server, conceptAddSourceTool, h.conceptAddSource)
	mcp.AddTool(server, conceptRemoveSourceTool, h.conceptRemoveSource)

	mcp.AddTool(server, contextAddTagTool, h.contextAddTag)
	mcp.AddTool(server, contextRemoveTagTool, h.contextRemoveTag)
	mcp.AddTool(server, domainAddTagTool, h.domainAddTag)
	mcp.AddTool(server, domainRemoveTagTool, h.domainRemoveTag)
	mcp.AddTool(server, conceptAddTagTool, h.conceptAddTag)
	mcp.AddTool(server, conceptRemoveTagTool, h.conceptRemoveTag)

	mcp.AddTool(server, contextAddRelationTool, h.contextAddRelation)
	mcp.AddTool(server, contextRemoveRelationTool, h.contextRemoveRelation)
	mcp.AddTool(server, domainAddRelationTool, h.domainAddRelation)
	mcp.AddTool(server, domainRemoveRelationTool, h.domainRemoveRelation)
	mcp.AddTool(server, conceptAddRelationTool, h.conceptAddRelation)
	mcp.AddTool(server, conceptRemoveRelationTool, h.conceptRemoveRelation)

	mcp.AddTool(server, findByNameTool, h.findByName)
	mcp.AddTool(server, findByTagTool, h.findByTag)
	mcp.AddTool(server, findByRelationTool, h.findByRelation)
}

func (h *handlers) timestamp() time.Time {
	return h.now().UTC().Truncate(time.Second)
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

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
	idx  *index.Index
	wake func()
	now  func() time.Time
}

func Register(server *mcp.Server, idx *index.Index, wake func(), now func() time.Time) {
	h := &handlers{idx: idx, wake: wake, now: now}

	mcp.AddTool(server, tagCreateTool, h.tagCreate)
	mcp.AddTool(server, relationCreateTool, h.relationCreate)
	mcp.AddTool(server, contextCreateTool, h.contextCreate)
	mcp.AddTool(server, domainCreateTool, h.domainCreate)
	mcp.AddTool(server, conceptCreateTool, h.conceptCreate)
}

func (h *handlers) timestamp() time.Time {
	return h.now().UTC().Truncate(time.Second)
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

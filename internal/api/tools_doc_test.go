package api

import (
	"sync"
	"testing"

	"github.com/giantswarm/mcp-toolkit/tooldesc"
	tooldescmcpgo "github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
	"github.com/giantswarm/mcp-toolkit/tooldesc/tooldesctest"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/toolchain-manager/internal/packages"
	"github.com/giantswarm/toolchain-manager/internal/packages/alpine"
	"github.com/giantswarm/toolchain-manager/internal/source"
	"github.com/giantswarm/toolchain-manager/internal/toolchain"
	"github.com/giantswarm/toolchain-manager/internal/update"
)

// docsServer registers every tool: the sources, the toolchains and their
// updates included.
var docsServer = sync.OnceValues(func() (*mcpserver.MCPServer, error) {
	sources, err := packages.NewRegistry(alpine.New(alpine.Config{Fetcher: alpine.DirFetcher("../packages/alpine/testdata/apkindex")}))
	if err != nil {
		return nil, err
	}
	svc := &Service{Sources: sources, DefaultSource: alpine.Name, ToolchainSources: &source.Manager{}}
	svc.Toolchains = &toolchain.Catalog{Sources: svc.ToolchainSources, Updater: &update.Updater{}}
	return NewMCPServer(svc, "docs"), nil
})

func server(t *testing.T) *mcpserver.MCPServer {
	t.Helper()
	s, err := docsServer()
	require.NoError(t, err)
	return s
}

// TestToolsDocIsCurrent keeps docs/tools.md, every tool's description and
// schemas as a model reads them, equal to the registered tools.
// TOOLS_DOC_UPDATE=1 rewrites the file.
func TestToolsDocIsCurrent(t *testing.T) {
	page, err := tooldescmcpgo.RenderServerDoc(server(t), "# The tools\n\nGenerated from the registered tools (`TOOLS_DOC_UPDATE=1 go test ./internal/api -run TestToolsDocIsCurrent`). "+
		"Without OAuth only "+ToolSearchPackages+", "+ToolAddPackages+", "+ToolAddBinary+" and "+ToolInitSource+" are served.")
	require.NoError(t, err)
	tooldesctest.AssertDocFile(t, "../../docs/tools.md", page)
}

// TestToolDescriptionBudgets holds the descriptions to the shared budget.
func TestToolDescriptionBudgets(t *testing.T) {
	require.NoError(t, tooldescmcpgo.CheckServer(server(t), tooldesc.DefaultBudget))
}

// TestToolConventions holds the tools to the shared naming and schema
// conventions.
func TestToolConventions(t *testing.T) {
	require.NoError(t, tooldescmcpgo.CheckServerConventions(server(t), tooldesc.Conventions{}))
}

// TestEveryToolDeclaresItsOutput: a structured result is validated against
// its declared output schema (MCP 2025-06-18 and later).
func TestEveryToolDeclaresItsOutput(t *testing.T) {
	for _, st := range server(t).ListTools() {
		require.NotEmpty(t, st.Tool.OutputSchema.Type, "%s declares no output schema", st.Tool.Name)
	}
}

// TestReadOnlyToolsAreNotDestructive: a read-only tool says so in full, or
// mcp-go's defaults report it destructive and not idempotent.
func TestReadOnlyToolsAreNotDestructive(t *testing.T) {
	for _, st := range server(t).ListTools() {
		a := st.Tool.Annotations
		if a.ReadOnlyHint == nil || !*a.ReadOnlyHint {
			continue
		}
		require.Equal(t, mcp.ToBoolPtr(false), a.DestructiveHint, "%s is read-only but reported destructive", st.Tool.Name)
		require.Equal(t, mcp.ToBoolPtr(true), a.IdempotentHint, "%s is read-only but not reported idempotent", st.Tool.Name)
	}
}

package api

import (
	"context"
	"fmt"
	"strings"

	tooldescmcpgo "github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/toolchain-manager/internal/source"
)

// Source tool names.
const (
	ToolListSources   = "list_sources"
	ToolAddSource     = "add_source"
	ToolApproveSource = "approve_source"
	ToolRemoveSource  = "remove_source"
)

const sourcesInstructions = " The installation's toolchain sources are the repositories its configuration names and the ones people add: list_sources shows them with whether their toolchains are offered. add_source adds a GitHub repository you maintain, on which its owner installed the toolchain-manager's GitHub App (the grant), with the Slack channel of the team that owns it; the installation's owner approves a new source once (approve_source) before its toolchains are offered. remove_source removes an added one."

// addSourceTools registers the source tools.
func addSourceTools(s *mcpserver.MCPServer, m *source.Manager) {
	t := &sourceTools{m: m}
	ref := mcp.WithString("source", mcp.Required(), mcp.Description("The source's name or repository (owner/name), as list_sources shows it"))
	etag := mcp.WithString("etag", mcp.Description("The source's etag list_sources answered: refused when it changed since, or was removed and added again; read it again with list_sources"))

	s.AddTool(mcp.NewTool(ToolListSources,
		mcp.WithOutputSchema[SourcesResult](),
		tooldescmcpgo.Describe("List the installation's toolchain sources and whether their toolchains are offered.", "Read-only. The sources the configuration names, approved by being named there, and those people added, each with its repository, the registry its toolchains publish under, its owning team's Slack channel, and who added and approved it."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
	), t.list)

	s.AddTool(mcp.NewTool(ToolAddSource,
		mcp.WithOutputSchema[source.AddResult](),
		tooldescmcpgo.Describe("Add a GitHub repository as a toolchain source, as you; it waits for an owner's approval unless you are one.", "The toolchain-manager's GitHub App must be installed on the repository, which grants it what it needs, and you must be able to push to it: status install_required names where the App is installed. The source's CI builds and publishes its toolchains to its registry with its own credentials. Its toolchains are offered once approve_source approved it."),
		mcp.WithString("repository", mcp.Required(), mcp.Description("The repository, owner/name or its https://github.com/ URL")),
		mcp.WithString("registry", mcp.Required(), mcp.Description("Image repository prefix the source's toolchains publish under, <registry>/<name>, such as registry.example.com/team/toolchains")),
		mcp.WithString("slackChannel", mcp.Required(), mcp.Description("The owning team's Slack channel: its ID (C0123ABCDE), which receives the outdated notices, or a name such as #team-toolchains, shown only")),
		mcp.WithString("team", mcp.Description("The owning GitHub team's slug, such as team-toolchains")),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(false),
		mcp.WithOpenWorldHintAnnotation(true),
	), t.add)

	s.AddTool(mcp.NewTool(ToolApproveSource,
		mcp.WithOutputSchema[source.Source](),
		tooldescmcpgo.Describe("Approve an added toolchain source, as an installation owner, so its toolchains are offered.", "Its contract-checked toolchains are then offered with no further approval. Approving an approved source changes nothing."),
		ref, etag,
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
	), t.approve)

	s.AddTool(mcp.NewTool(ToolRemoveSource,
		mcp.WithOutputSchema[source.Source](),
		tooldescmcpgo.Describe("Remove an added toolchain source, as the person who added it or an installation owner.", "Its toolchains are no longer offered. Nothing in the repository or its registry changes. A source the installation's configuration names is removed there."),
		ref, etag,
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(true),
		mcp.WithIdempotentHintAnnotation(false),
		mcp.WithOpenWorldHintAnnotation(false),
	), t.remove)
}

type sourceTools struct{ m *source.Manager }

// SourcesResult is list_sources' answer.
type SourcesResult struct {
	Sources []source.Source `json:"sources"`
}

func (t *sourceTools) list(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	list, err := t.m.List(ctx)
	if err != nil {
		return toolError(err)
	}
	names := make([]string, len(list))
	for i, s := range list {
		names[i] = fmt.Sprintf("%s (%s, %s)", s.Repository, s.Origin, s.Phase)
	}
	return mcp.NewToolResultStructured(SourcesResult{Sources: list}, fmt.Sprintf("%d sources: %s", len(list), strings.Join(names, ", "))), nil
}

func (t *sourceTools) add(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var in source.AddInput
	if err := req.BindArguments(&in); err != nil {
		return toolError(err)
	}
	res, err := t.m.Add(ctx, in)
	if err != nil {
		return toolError(err)
	}
	return mcp.NewToolResultStructured(res, res.Message), nil
}

func (t *sourceTools) approve(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	src, err := t.m.Approve(ctx, req.GetString("source", ""), req.GetString("etag", ""))
	if err != nil {
		return toolError(err)
	}
	return mcp.NewToolResultStructured(src, fmt.Sprintf("%s approved by %s: its contract-checked toolchains are offered", src.Repository, src.ApprovedBy)), nil
}

func (t *sourceTools) remove(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	src, err := t.m.Remove(ctx, req.GetString("source", ""), req.GetString("etag", ""))
	if err != nil {
		return toolError(err)
	}
	return mcp.NewToolResultStructured(src, fmt.Sprintf("%s removed: its toolchains are no longer offered", src.Repository)), nil
}

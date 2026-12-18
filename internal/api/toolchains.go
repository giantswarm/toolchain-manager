package api

import (
	"context"

	tooldescmcpgo "github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/toolchain-manager/internal/toolchain"
)

// Toolchain tool names.
const (
	ToolListToolchains    = "list_toolchains"
	ToolDescribeToolchain = "describe_toolchain"
	ToolCreateToolchain   = "create_toolchain"
	ToolBuildStatus       = "toolchain_build_status"
	ToolDeprecate         = "deprecate_toolchain"
	ToolUpdate            = "update_toolchain"
)

const toolchainsInstructions = " list_toolchains shows the toolchains the installation offers, each with its published versions and image references: agent-manager's start_session takes a toolchain at any version it lists, the newest when none is named; describe_toolchain shows one version's tools, Harnesses and pins as its image declares them. create_toolchain opens a pull request in a source, as you, that adds a toolchain from the Dockerfile add_packages and add_binary returned (or a hand-written one); its merge publishes the toolchain once the contract check passes. toolchain_build_status follows that pull request from queued through its checks and the release to published, or to failed with the failing job's log. All of them read and write the sources with your authorization of the toolchain-manager's GitHub App, which you are asked for once."

const updateInstructions = " A background job checks the pins of every toolchain the manager wrote and marks its newest version outdated (outdated in list_toolchains and describe_toolchain, and a notice in the owning team's Slack channel). update_toolchain opens the pull request with the new pins, as you, and arms its auto-merge: it is reviewed like any pull request of its source and merges once the source's required reviews and checks, the toolchain contract check among them, pass."

const deprecateInstructions = " deprecate_toolchain takes a toolchain, or one version, out of the offered list, so no new Session starts on it; use the session manager to inspect usage before confirming. Its image stays, so those Sessions keep resuming."

// addToolchainTools registers the toolchain tools.
func addToolchainTools(s *mcpserver.MCPServer, c *toolchain.Catalog) {
	t := &toolchainTools{c: c}
	source := mcp.WithString("source", mcp.Description("Only this source: its name or repository (owner/name), as list_sources shows it"))
	hints := []mcp.ToolOption{
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(true),
	}

	s.AddTool(mcp.NewTool(ToolListToolchains, append([]mcp.ToolOption{
		mcp.WithOutputSchema[toolchain.ListResult](),
		tooldescmcpgo.Describe("List the toolchains the installation offers, each with its published versions and images.", "Read-only. Every toolchain an offered source (list_sources) published, which its CI does only once it keeps the toolchain contract, and nobody deprecated: its source, the newest offered version with its image <registry>/<name>:X.Y.Z, and under published every version, newest first, with its image, publication time and release link. A session starts a toolchain at a version listed here only. Sources your authorization does not reach are listed under unreachable."),
		mcp.WithString("name", mcp.Description("Only this toolchain")),
		mcp.WithArray("names", mcp.WithStringItems(), mcp.Description("Only these toolchains. Omit to list all names. Use either name or names.")),
		mcp.WithBoolean("deprecated", mcp.Description("List the deprecated toolchains and versions too, marked deprecated (default false)")),
		source,
	}, hints...)...), t.list)

	s.AddTool(mcp.NewTool(ToolDescribeToolchain, append([]mcp.ToolOption{
		mcp.WithOutputSchema[toolchain.DescribeResult](),
		tooldescmcpgo.Describe("Describe a published toolchain at one version: its image, Harnesses, tools, pins and egress.", "Read-only. The newest version by default. Each tool comes with its version command, and the pinned packages and binaries and the egress its tools need as the version's Dockerfile labels the image, with whether the toolchain-manager wrote that Dockerfile (add_packages and add_binary change it) or it is hand-written."),
		mcp.WithString("name", mcp.Required(), mcp.Description("The toolchain's name, as list_toolchains shows it")),
		mcp.WithString("version", mcp.Description("A published version, vX.Y.Z; default the newest (latest)")),
		source,
	}, hints...)...), t.describe)

	s.AddTool(mcp.NewTool(ToolCreateToolchain,
		mcp.WithOutputSchema[toolchain.CreateResult](),
		tooldescmcpgo.Describe("Open a pull request, as you, that adds a new toolchain to an offered source.", "Writes to the source: its Dockerfile at toolchains/<name>/Dockerfile on a branch toolchain/<name>_<suffix>. Pass the Dockerfile add_packages or add_binary returned, or a hand-written one whose final stage labels io.giantswarm.toolchain.name with the name. The source's CI checks the toolchain contract, and the merge publishes <registry>/<name>:X.Y.Z and latest; toolchain_build_status follows it. A toolchain the source has, or one with an open pull request, is refused. Needs push access."),
		mcp.WithString("dockerfile", mcp.Required(), mcp.Description("The toolchain's Dockerfile, as add_packages or add_binary returned it, or hand-written")),
		mcp.WithString("name", mcp.Description("The toolchain's name ([a-z0-9-]); default the name of a Dockerfile the manager wrote, required for a hand-written one")),
		mcp.WithString("source", mcp.Description("The source to open it in: its name or repository (owner/name), as list_sources shows it; required when more than one is offered")),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(false),
		mcp.WithOpenWorldHintAnnotation(true),
	), t.create)

	s.AddTool(mcp.NewTool(ToolBuildStatus, append([]mcp.ToolOption{
		mcp.WithOutputSchema[toolchain.StatusResult](),
		tooldescmcpgo.Describe("Follow a toolchain's pull request from its checks to its published image.", "Read-only. The newest pull request create_toolchain opened for the toolchain, or the one pull names, is queued, checking (its checks, the toolchain contract among them, run), checked (waits for its merge), building (merged, the release runs), published (with version, image and release), failed (with the failing job's log), unreleased (merged, no release) or closed. With wait it waits up to 25 seconds for the state to move."),
		mcp.WithString("name", mcp.Required(), mcp.Description("The toolchain's name")),
		mcp.WithNumber("pull", mcp.Description("The pull request's number; default the newest create_toolchain opened for it")),
		mcp.WithBoolean("wait", mcp.Description("Wait for the state to move, up to 25 seconds (default false)")),
		mcp.WithString("source", mcp.Description("The source: its name or repository (owner/name), as list_sources shows it; required when more than one is offered")),
	}, hints...)...), t.status)

	if c.Updater != nil {
		s.AddTool(mcp.NewTool(ToolUpdate,
			mcp.WithOutputSchema[toolchain.UpdateResult](),
			tooldescmcpgo.Describe("Open a pull request, as you, that re-pins a toolchain's outdated packages and binaries.", "Writes to the source, on a branch toolchain-update/<name>_<suffix>: every outdated pin of its newest offered version, or those packages names, moves to its newest version, its tools, Harnesses and egress unchanged. Auto-merge is armed, so the source's required reviews and checks decide; the toolchain-manager never approves it. A hand-written toolchain, or one with an open update, is refused. Needs push access."),
			mcp.WithString("name", mcp.Required(), mcp.Description("The toolchain's name, as list_toolchains shows it")),
			mcp.WithArray("packages", mcp.Description("Only these outdated packages or binaries, by name; default every outdated one"), mcp.WithStringItems()),
			source,
			mcp.WithReadOnlyHintAnnotation(false),
			mcp.WithDestructiveHintAnnotation(false),
			mcp.WithIdempotentHintAnnotation(false),
			mcp.WithOpenWorldHintAnnotation(true),
		), t.update)
	}

	s.AddTool(mcp.NewTool(ToolDeprecate,
		mcp.WithOutputSchema[toolchain.DeprecateResult](),
		tooldescmcpgo.Describe("Deprecate a published toolchain or one of its versions, as you, so new sessions no longer start it.", "Writes to the installation. It leaves list_toolchains while its release and image stay, so a session that holds its digest keeps resuming on it. Without confirm the change is only previewed; check which sessions use it before confirming. restore takes a deprecation back. Needs push access to its source, or an installation owner."),
		mcp.WithString("name", mcp.Required(), mcp.Description("The toolchain's name, as list_toolchains shows it")),
		mcp.WithString("version", mcp.Description("One published version, vX.Y.Z; default the whole toolchain with every version")),
		mcp.WithString("reason", mcp.Description("Why, for the people whose agents name it")),
		mcp.WithBoolean("confirm", mcp.Description("Deprecate it; without it, preview the change (default false)")),
		mcp.WithBoolean("restore", mcp.Description("Take its deprecation back: it is offered again (default false)")),
		source,
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(true),
	), t.deprecate)
}

type toolchainTools struct{ c *toolchain.Catalog }

func (t *toolchainTools) list(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	name := req.GetString("name", "")
	var names []string
	if _, hasNames := req.GetArguments()["names"]; hasNames {
		var err error
		names, err = req.RequireStringSlice("names")
		if err != nil || len(names) == 0 {
			return mcp.NewToolResultError("names must contain at least one toolchain name"), nil
		}
		if name != "" {
			return mcp.NewToolResultError("use either name or names"), nil
		}
	}
	res, err := t.c.List(ctx, toolchain.ListOptions{
		Source: req.GetString("source", ""), Name: name, Names: names, Deprecated: req.GetBool("deprecated", false),
	})
	if err != nil {
		return toolError(err)
	}
	return mcp.NewToolResultStructured(res, res.Message), nil
}

func (t *toolchainTools) create(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	res, err := t.c.Create(ctx, req.GetString("source", ""), req.GetString("name", ""), req.GetString("dockerfile", ""))
	if err != nil {
		return toolError(err)
	}
	return mcp.NewToolResultStructured(res, res.Message), nil
}

func (t *toolchainTools) status(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	res, err := t.c.BuildStatus(ctx, req.GetString("source", ""), req.GetString("name", ""), req.GetInt("pull", 0), req.GetBool("wait", false))
	if err != nil {
		return toolError(err)
	}
	return mcp.NewToolResultStructured(res, res.Message), nil
}

func (t *toolchainTools) describe(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	res, err := t.c.Describe(ctx, req.GetString("name", ""), req.GetString("source", ""), req.GetString("version", ""))
	if err != nil {
		return toolError(err)
	}
	return mcp.NewToolResultStructured(res, res.Message), nil
}

func (t *toolchainTools) deprecate(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	res, err := t.c.Deprecate(ctx, toolchain.DeprecateInput{
		Name: req.GetString("name", ""), Version: req.GetString("version", ""), Source: req.GetString("source", ""),
		Reason: req.GetString("reason", ""), Confirm: req.GetBool("confirm", false), Restore: req.GetBool("restore", false),
	})
	if err != nil {
		return toolError(err)
	}
	return mcp.NewToolResultStructured(res, res.Message), nil
}

func (t *toolchainTools) update(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var args struct {
		Name     string   `json:"name"`
		Packages []string `json:"packages"`
		Source   string   `json:"source"`
	}
	if err := req.BindArguments(&args); err != nil {
		return toolError(err)
	}
	res, err := t.c.Update(ctx, args.Source, args.Name, args.Packages)
	if err != nil {
		return toolError(err)
	}
	return mcp.NewToolResultStructured(res, res.Message), nil
}

package api

import (
	"context"
	"errors"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	urlelicitationmcpgo "github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/toolchain-manager/internal/githubgrant"
)

// connectGitHubKey is the inputRequests key of the elicitation that asks the
// person to authorize the toolchain-manager's GitHub App.
const connectGitHubKey = "github-connect"

// Elicitor asks the caller to open a URL with MCP URL mode elicitation.
type Elicitor = urlelicitationmcpgo.Elicitor[*providers.UserInfo]

// ConnectGitHub asks the caller to authorize the App when a tool needs a
// grant they have not given (*thirdparty.AuthorizationRequiredError): with a
// URL mode elicitation of the connect URL where the caller declared URL mode,
// else with a tool error that leaves the URL out. A call retried after the
// person accepted reads only the server's own grant.
func ConnectGitHub(elicitor *Elicitor) mcpserver.ToolHandlerMiddleware {
	middleware := urlelicitationmcpgo.URLElicitationRequiredMiddleware(elicitor, connectGitHubKey, handler.UserInfoFromContext,
		func(err error) (string, string, bool) {
			required, ok := errors.AsType[*thirdparty.AuthorizationRequiredError](err)
			if !ok {
				return "", "", false
			}
			return "Authorize the toolchain-manager's GitHub App to read and write toolchain sources as you.", required.ConnectURL, true
		})
	return func(next mcpserver.ToolHandlerFunc) mcpserver.ToolHandlerFunc {
		return middleware(func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if answer, ok := urlelicitationmcpgo.ElicitationResultFromContext(ctx); ok && answer.Key == connectGitHubKey {
				ctx = githubgrant.ContextWithConnectAccepted(ctx)
			}
			return next(ctx, req)
		})
	}
}

// toolError is a tool's answer to err: a tool error result, except for a
// grant to ask for, which ConnectGitHub answers.
func toolError(err error) (*mcp.CallToolResult, error) {
	if _, ok := errors.AsType[*thirdparty.AuthorizationRequiredError](err); ok {
		return nil, err
	}
	return mcp.NewToolResultError(err.Error()), nil
}

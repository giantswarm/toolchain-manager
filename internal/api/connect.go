package api

import (
	"context"
	"errors"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	"github.com/giantswarm/mcp-toolkit/urlelicitation"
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
	return func(next mcpserver.ToolHandlerFunc) mcpserver.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			user, ok := handler.UserInfoFromContext(ctx)
			if !ok || user == nil {
				return next(ctx, req)
			}
			if req.Params.RequestState != "" {
				answer, err := elicitor.Result(ctx, req, user)
				if err != nil {
					return nil, err
				}
				if answer != nil && answer.Key == connectGitHubKey {
					if answer.Action != mcp.ElicitationResponseActionAccept {
						return mcp.NewToolResultError("you declined to authorize the toolchain-manager's GitHub App; call again to be asked once more"), nil
					}
					ctx = githubgrant.ContextWithConnectAccepted(ctx)
				}
			}
			res, err := next(ctx, req)
			required, ok := errors.AsType[*thirdparty.AuthorizationRequiredError](err)
			if !ok {
				return res, err
			}
			return elicitor.Elicit(ctx, req, user, urlelicitation.URLParams{
				Key:     connectGitHubKey,
				Message: "Authorize the toolchain-manager's GitHub App: it reads and writes the toolchain sources as you. Then call the tool again.",
				URL:     required.ConnectURL,
			}, nil)
		}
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

package api

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/security"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	urlelicitationmcpgo "github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
)

const connectURL = "https://toolchain-manager.example/connect/github?link=sealed"

func newElicitor(t *testing.T) *Elicitor {
	t.Helper()
	key, err := security.GenerateKey()
	require.NoError(t, err)
	t.Setenv("OAUTH_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("OAUTH_ENCRYPTION_KEY_FILE", "")
	sealer, err := oauthconfig.NewRequestStateSealerFromEnv()
	require.NoError(t, err)
	elicitor, err := urlelicitationmcpgo.New(sealer)
	require.NoError(t, err)
	return elicitor
}

func TestConnectGitHub_LeavesTheURLOutForACallerWithoutURLMode(t *testing.T) {
	tool := ConnectGitHub(newElicitor(t))(func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return toolError(&thirdparty.AuthorizationRequiredError{ConnectURL: connectURL})
	})
	ctx := handler.ContextWithUserInfo(context.Background(), &providers.UserInfo{ID: "jane", Issuer: "https://dex.example"})

	res, err := tool(ctx, mcp.CallToolRequest{})
	require.NoError(t, err)
	require.True(t, res.IsError)
	text := res.Content[0].(mcp.TextContent).Text
	require.NotContains(t, text, connectURL, "a URL reaches only a client that declared URL mode elicitation")
	require.Contains(t, text, "GitHub App")
}

func TestConnectGitHub_PassesOtherAnswersThrough(t *testing.T) {
	refused := errors.New("refused")
	tool := ConnectGitHub(newElicitor(t))(func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return toolError(refused)
	})
	ctx := handler.ContextWithUserInfo(context.Background(), &providers.UserInfo{ID: "jane", Issuer: "https://dex.example"})

	res, err := tool(ctx, mcp.CallToolRequest{})
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Equal(t, "refused", res.Content[0].(mcp.TextContent).Text)
}

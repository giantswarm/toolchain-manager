package githubgrant_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/providers/mock"
	"github.com/giantswarm/mcp-oauth/security"
	"github.com/giantswarm/mcp-oauth/storage/memory"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/giantswarm/toolchain-manager/internal/githubgrant"
)

const connectURL = "https://toolchain-manager.example/connect/github?link=sealed"

var jane = &providers.UserInfo{ID: "jane", Issuer: "https://dex.example"}

type owners struct{}

func (owners) UserGrantKey(ctx context.Context, registrationName string) (thirdparty.GrantKey, error) {
	user, ok := handler.UserInfoFromContext(ctx)
	if !ok || user == nil {
		return thirdparty.GrantKey{}, thirdparty.ErrUnverifiedCaller
	}
	if user.IsOBO() {
		return thirdparty.GrantKey{}, thirdparty.ErrDelegatedCaller
	}
	return thirdparty.GrantKey{Owner: providers.SubjectIdentifier{Issuer: user.Issuer, Subject: user.ID}, Client: registrationName}, nil
}

func newGrants(t *testing.T) *thirdparty.Grants {
	t.Helper()
	root, err := security.GenerateKey()
	require.NoError(t, err)
	derived, err := security.ThirdPartyGrantKey(root)
	require.NoError(t, err)
	ring, err := security.NewKeyRing(derived)
	require.NoError(t, err)
	store := memory.New()
	t.Cleanup(store.Stop)
	provider := mock.NewProvider()
	provider.ExchangeCodeFunc = func(context.Context, string, string) (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: "own-token", RefreshToken: "refresh", Expiry: time.Now().Add(time.Hour)}, nil
	}
	grants, err := thirdparty.NewGrants(thirdparty.GrantsConfig{
		Store: store.ThirdPartyGrantStore(), KeyRing: ring,
		ClientRegistrations: []thirdparty.ClientRegistration{{Name: githubgrant.ClientRegistration, Provider: provider}},
		ConnectURL:          func(thirdparty.GrantKey) (string, error) { return connectURL, nil },
	})
	require.NoError(t, err)
	return grants
}

func as(user *providers.UserInfo) context.Context {
	return handler.ContextWithUserInfo(context.Background(), user)
}

func requireConnect(t *testing.T, err error) {
	t.Helper()
	required, ok := errors.AsType[*thirdparty.AuthorizationRequiredError](err)
	require.True(t, ok, "got %v", err)
	require.Equal(t, connectURL, required.ConnectURL)
}

func TestToken_AsksForTheGrantThenUsesIt(t *testing.T) {
	grants := newGrants(t)
	g := githubgrant.New(grants, owners{})

	_, err := g.Token(as(jane))
	requireConnect(t, err)

	key := thirdparty.GrantKey{Owner: providers.SubjectIdentifier{Issuer: jane.Issuer, Subject: jane.ID}, Client: githubgrant.ClientRegistration}
	require.NoError(t, grants.ExchangeCode(t.Context(), key, "code", oauth2.GenerateVerifier()))
	token, err := g.Token(as(jane))
	require.NoError(t, err)
	require.Equal(t, "own-token", token)

	requireConnect(t, g.TokenRejected(as(jane), token))
	_, err = g.Token(as(jane))
	requireConnect(t, err)
}

func TestToken_TakesMustersTokenUntilTheConnectURLWasAccepted(t *testing.T) {
	g := githubgrant.New(newGrants(t), owners{})
	ctx := githubgrant.ContextWithMusterToken(as(jane), "muster-token")

	token, err := g.Token(ctx)
	require.NoError(t, err)
	require.Equal(t, "muster-token", token)

	_, err = g.Token(githubgrant.ContextWithConnectAccepted(ctx))
	requireConnect(t, err)
	requireConnect(t, g.TokenRejected(ctx, "muster-token"))
}

func TestToken_WithoutOwnGrantsTakesOnlyMustersToken(t *testing.T) {
	g := githubgrant.New(nil, nil)

	token, err := g.Token(githubgrant.ContextWithMusterToken(as(jane), "muster-token"))
	require.NoError(t, err)
	require.Equal(t, "muster-token", token)

	_, err = g.Token(as(jane))
	require.ErrorIs(t, err, githubgrant.ErrNotGranted)
	require.ErrorIs(t, g.TokenRejected(as(jane), "muster-token"), githubgrant.ErrNotGranted)
}

func TestToken_RefusesAnAgentAndAnUnverifiedCaller(t *testing.T) {
	g := githubgrant.New(newGrants(t), owners{})
	agent := &providers.UserInfo{ID: "jane", Issuer: "https://dex.example", ActorSubject: "agent"}

	_, err := g.Token(githubgrant.ContextWithMusterToken(as(agent), "muster-token"))
	require.ErrorIs(t, err, githubgrant.ErrDelegated)

	_, err = g.Token(context.Background())
	require.Error(t, err)
}

// Package githubgrant gives a tool the person's token of the
// toolchain-manager's GitHub App: the grant the server holds for them
// (mcp-oauth's third-party grants), asked for with its connect URL when they
// have none. During the overlap release the token muster attached to the call
// is taken when the server holds no grant for them.
package githubgrant

import (
	"context"
	"errors"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/thirdparty"
)

// ClientRegistration is the client registration name of the App's grants: the
// Client of their keys and the path segment of the connect URL,
// <issuer>/connect/github.
const ClientRegistration = "github"

// ErrNotGranted is the answer when the person has no grant the server can
// ask for: the server holds no grants of its own and muster attached no
// token.
var ErrNotGranted = errors.New("grant the toolchain-manager's GitHub App: the manager reads and writes the toolchain sources with your authorization")

// ErrDelegated refuses an agent acting for the person: the App's grant is
// the person's own and does not pass to an agent.
var ErrDelegated = errors.New("an agent acting for you does not receive your GitHub authorization: call the tool yourself")

// SubjectIdentifier maps a verified caller to the owner of their grants:
// mcp-oauth's *server.Server.
type SubjectIdentifier interface {
	SubjectIdentifier(*providers.UserInfo) (providers.SubjectIdentifier, error)
}

// Grants are the people's grants of the App.
type Grants struct {
	grants *thirdparty.Grants
	owners SubjectIdentifier
}

// New returns the grants held in grants, keyed by owners. With a nil grants
// only the token muster attached is taken.
func New(grants *thirdparty.Grants, owners SubjectIdentifier) *Grants {
	return &Grants{grants: grants, owners: owners}
}

// Token returns the caller's access token. It returns an
// *thirdparty.AuthorizationRequiredError with the connect URL when the
// caller has not authorized the App, ErrDelegated for an agent acting for
// them and ErrNotGranted when nothing can ask.
func (g *Grants) Token(ctx context.Context) (string, error) {
	key, err := g.key(ctx)
	if err != nil {
		return "", err
	}
	if g.grants == nil {
		if token, ok := musterToken(ctx); ok {
			return token, nil
		}
		return "", ErrNotGranted
	}
	token, err := g.grants.Token(ctx, key)
	if err == nil {
		return token.AccessToken, nil
	}
	if _, required := errors.AsType[*thirdparty.AuthorizationRequiredError](err); required && !connectAccepted(ctx) {
		if token, ok := musterToken(ctx); ok {
			return token, nil
		}
	}
	return "", err
}

// TokenRejected answers GitHub refusing token with 401 (RFC 6750 section 3.1
// invalid_token): the grant that held it is deleted and the caller is asked
// to authorize the App again.
func (g *Grants) TokenRejected(ctx context.Context, token string) error {
	key, err := g.key(ctx)
	if err != nil {
		return err
	}
	if g.grants == nil {
		return ErrNotGranted
	}
	return g.grants.TokenRejected(ctx, key, token)
}

func (g *Grants) key(ctx context.Context) (thirdparty.GrantKey, error) {
	user, ok := handler.UserInfoFromContext(ctx)
	if !ok || user == nil {
		return thirdparty.GrantKey{}, errors.New("no verified caller")
	}
	if user.IsOBO() {
		return thirdparty.GrantKey{}, ErrDelegated
	}
	if g.owners == nil {
		return thirdparty.GrantKey{}, nil
	}
	owner, err := g.owners.SubjectIdentifier(user)
	if err != nil {
		return thirdparty.GrantKey{}, errors.New("no verified issuer and subject for your GitHub authorization")
	}
	return thirdparty.GrantKey{Owner: owner, Client: ClientRegistration}, nil
}

type (
	musterTokenKey     struct{}
	connectAcceptedKey struct{}
)

// ContextWithMusterToken returns ctx carrying the person's App token muster
// attached to the call. Muster's grant is deprecated: it is taken for one
// release, until the people authorized the App through its connect URL.
func ContextWithMusterToken(ctx context.Context, token string) context.Context {
	if token == "" {
		return ctx
	}
	return context.WithValue(ctx, musterTokenKey{}, token)
}

func musterToken(ctx context.Context) (string, bool) {
	token, ok := ctx.Value(musterTokenKey{}).(string)
	return token, ok && token != ""
}

// ContextWithConnectAccepted marks a call retried after the person accepted
// the connect URL: only the server's own grant is read, since muster's token
// is the one that was missing or refused.
func ContextWithConnectAccepted(ctx context.Context) context.Context {
	return context.WithValue(ctx, connectAcceptedKey{}, true)
}

func connectAccepted(ctx context.Context) bool {
	accepted, _ := ctx.Value(connectAcceptedKey{}).(bool)
	return accepted
}

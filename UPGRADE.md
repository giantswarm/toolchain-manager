# Upgrade notes

What an operator has to do or decide when upgrading, newest first. The
release notes on GitHub list every change; this file covers the actions.

A section is headed with the version that ships it (`## 0.10.0 — <title>`).
A pull request that adds notes heads them `## Next — <title>`; the release
renames each `Next` to its version.

## Next — mcp-oauth resource server and chart values on its layout

toolchain-manager validates the forwarded Dex ID token with mcp-oauth, as a
resource server only, and the chart takes mcp-oauth's value names. The old
names keep working, deprecated; the install notes list each one a release
sets. An installation that sets only old names renders the same Deployment as
the equivalent new names, apart from the CA volume's name and path.

| Old | New |
|---|---|
| `auth.dex.issuerURL` | the `issuer` of an `oauth.resourceServer.trustedIssuers` entry with `openIDProvider: true` |
| `auth.dex.jwksURL` | the `jwksURI` of that entry (the old default was discovered; the derived entry uses `<issuer>/keys`) |
| `auth.dex.caSecret` | the `certificateAuthority.secretKeyRef` of that entry |
| `auth.trustedAudiences` | the `audiences` of that entry, with `muster.mcpServer.requiredAudiences` added |
| `auth.requestStateSecret` | `oauth.requestStateSecret` |
| `--dex-issuer-url` (`DEX_ISSUER_URL`), `--dex-jwks-url`, `--dex-ca-file`, `--trusted-audiences` | `OAUTH_TRUSTED_ISSUERS`, `OAUTH_AUTHORIZATION_SERVERS`, `OAUTH_ISSUER` |

- **Private Dex.** The entry built from `auth.dex.*` lists the issuer and JWKS
  hosts in `allowPrivateIPJWKSHosts`. An entry you write is used as written:
  list a private JWKS host in it, or every call is refused with 401.
- **Resource identifier.** `oauth.authorizationServer.issuer` names the server
  in its protected resource metadata. Empty, it is
  `https://toolchain-manager.<global.domain>`. An installation that sets
  neither fails to render: set `oauth.authorizationServer.issuer` to the
  server's https URL.
- **Stateless endpoint.** `/mcp` hands out no `Mcp-Session-Id`; any replica
  answers any request.
- **Challenges.** A call without a valid token gets mcp-oauth's 401 with
  `resource_metadata`; `/.well-known/oauth-protected-resource` is served.
- **Browser and proxy access.** `/mcp` refuses cross-origin browser requests and,
  on a loopback listener, a foreign `Host`. A proxy in the same pod that keeps the
  public host needs `mcp.allowedHosts`; a web application on another origin
  needs `mcp.allowedOrigins`.

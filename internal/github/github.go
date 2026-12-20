// Package github is GitHub as the host of the toolchain sources, acting with
// the person's user-to-server token of the toolchain-manager's GitHub App. A
// user-to-server token reaches a repository only where the App is installed
// and the person has access, so a repository it reads or writes is one the
// App's installation grants.
//
// Commits and pull requests go through gitops-commit's forge (Remote). The
// reads forge does not model, such as the person's push permission, a
// commit's CI jobs, the pull requests of a branch family including closed
// ones, releases and tags, go through google/go-github, behind an RFC 9111
// private cache that revalidates every read with the caller's own token.
package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/giantswarm/gitops-commit/forge"
	forgegithub "github.com/giantswarm/gitops-commit/forge/github"
	gogithub "github.com/google/go-github/v93/github"
)

// DefaultAPI is github.com's API.
const DefaultAPI = "https://api.github.com"

var (
	// ErrRefused is GitHub refusing the token (401): revoked or expired.
	ErrRefused = errors.New("GitHub refused the token")
	// ErrNotFound is a repository the token does not reach: the App is not
	// installed on it, or the person has no access.
	ErrNotFound = errors.New("not found")
)

// Client reaches GitHub with the token each call passes.
type Client struct {
	// API is the API's base URL; empty is DefaultAPI.
	API string
	// HTTP carries every request; nil is a client with a 20s timeout.
	HTTP *http.Client

	cacheOnce sync.Once
	cached    *http.Client
}

// Remote is the person's forge remote of the repository host: the commits
// and pull requests it opens are theirs.
type Remote interface {
	forge.OneRemote
	forge.Reader
	forge.HeadReader
}

// Remote returns the forge remote acting with token. It bypasses the cache,
// so a write composes on the branch heads GitHub has now.
func (c *Client) Remote(token string) (Remote, error) {
	return forgegithub.New(token, c.options(c.httpClient())...)
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// rest is go-github acting with token, its reads through the cache. An empty
// token asks anonymously, which reaches a public repository.
func (c *Client) rest(token string) (*gogithub.Client, error) {
	opts := c.options(c.cachedHTTPClient())
	if token != "" {
		opts = append(opts, gogithub.WithAuthToken(token))
	}
	return gogithub.NewClient(opts...)
}

func (c *Client) cachedHTTPClient() *http.Client {
	c.cacheOnce.Do(func() {
		base := c.httpClient()
		upstream := base.Transport
		if upstream == nil {
			upstream = http.DefaultTransport
		}
		c.cached = &http.Client{
			Timeout:   base.Timeout,
			Transport: revalidate{cachingTransport(varyByCredential{upstream})},
		}
	})
	return c.cached
}

func (c *Client) options(hc *http.Client) []gogithub.ClientOptionsFunc {
	opts := []gogithub.ClientOptionsFunc{gogithub.WithHTTPClient(hc)}
	if c.API != "" && strings.TrimSuffix(c.API, "/") != DefaultAPI {
		// The API root as configured: WithEnterpriseURLs would add /api/v3/.
		base := strings.TrimSuffix(c.API, "/") + "/"
		opts = append(opts, gogithub.WithURLs(&base, nil))
	}
	return opts
}

// revalidate asks the cache to revalidate every stored response with the
// origin (RFC 9111 section 5.2.1.4, no-cache): GitHub checks the caller's
// token on each read, and a 304 costs no rate limit.
type revalidate struct{ next http.RoundTripper }

func (t revalidate) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodGet && r.Header.Get("Cache-Control") == "" {
		r = r.Clone(r.Context())
		r.Header.Set("Cache-Control", "no-cache")
	}
	return t.next.RoundTrip(r)
}

// varyByCredential marks every response as varying by the request's
// Authorization (RFC 9110 section 12.5.5), so the cache keeps each
// credential's responses apart even where GitHub does not say so.
type varyByCredential struct{ next http.RoundTripper }

func (t varyByCredential) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	for _, v := range resp.Header.Values("Vary") {
		for _, field := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(field), "Authorization") {
				return resp, nil
			}
		}
	}
	resp.Header.Add("Vary", "Authorization")
	return resp, nil
}

// apiError maps GitHub's answer to ErrRefused (401) and ErrNotFound (404).
func apiError(err error) error {
	if err == nil {
		return nil
	}
	var resp *gogithub.ErrorResponse
	if errors.As(err, &resp) && resp.Response != nil {
		switch resp.Response.StatusCode {
		case http.StatusUnauthorized:
			return ErrRefused
		case http.StatusNotFound:
			return ErrNotFound
		}
	}
	var auth *forge.AuthError
	if errors.As(err, &auth) && auth.Status == http.StatusUnauthorized {
		return ErrRefused
	}
	return err
}

// RemoteError maps a forge remote's error as apiError does.
func RemoteError(err error) error { return apiError(err) }

// Repo is repository's forge name, owner/name.
func Repo(repository string) (forge.Repository, error) {
	owner, name, ok := strings.Cut(repository, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return forge.Repository{}, fmt.Errorf("repository %q: want owner/name", repository)
	}
	return forge.Repository{Owner: owner, Name: name}, nil
}

// Permissions are the person's permissions on a repository.
type Permissions struct {
	Admin    bool `json:"admin"`
	Maintain bool `json:"maintain"`
	Push     bool `json:"push"`
}

// Repository is a repository as the person's token reads it.
type Repository struct {
	FullName      string      `json:"full_name"`
	HTMLURL       string      `json:"html_url"`
	DefaultBranch string      `json:"default_branch"`
	Private       bool        `json:"private"`
	Permissions   Permissions `json:"permissions"`
}

// Writable reports whether the person may push to the repository.
func (r Repository) Writable() bool {
	return r.Permissions.Admin || r.Permissions.Maintain || r.Permissions.Push
}

// Repository reads owner/name with the person's token: ErrNotFound when the
// App's installation does not grant it.
func (c *Client) Repository(ctx context.Context, token, repository string) (Repository, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return Repository{}, err
	}
	r, _, err := gh.Repositories.Get(ctx, repo.Owner, repo.Name)
	if err != nil {
		return Repository{}, apiError(err)
	}
	p := r.GetPermissions()
	return Repository{
		FullName: r.GetFullName(), HTMLURL: r.GetHTMLURL(), DefaultBranch: r.GetDefaultBranch(), Private: r.GetPrivate(),
		Permissions: Permissions{Admin: p.GetAdmin(), Maintain: p.GetMaintain(), Push: p.GetPush()},
	}, nil
}

// File reads a file of owner/name at ref (a branch, tag or commit) with the
// person's token: ErrNotFound when there is none, or the App's installation
// does not grant the repository.
func (c *Client) File(ctx context.Context, token, repository, file, ref string) ([]byte, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return nil, err
	}
	content, _, _, err := gh.Repositories.GetContents(ctx, repo.Owner, repo.Name, file, &gogithub.RepositoryContentGetOptions{Ref: ref})
	if err != nil {
		return nil, apiError(err)
	}
	if content == nil {
		return nil, fmt.Errorf("%s in %s is a directory", file, repository)
	}
	text, err := content.GetContent()
	if err != nil {
		return nil, err
	}
	return []byte(text), nil
}

func (c *Client) repo(token, repository string) (forge.Repository, *gogithub.Client, error) {
	repo, err := Repo(repository)
	if err != nil {
		return forge.Repository{}, nil, err
	}
	gh, err := c.rest(token)
	if err != nil {
		return forge.Repository{}, nil, err
	}
	return repo, gh, nil
}

package github

import (
	"context"
	"strings"
	"time"

	gogithub "github.com/google/go-github/v94/github"
)

// Release is a GitHub release.
type Release struct {
	TagName     string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []Asset   `json:"assets,omitempty"`
}

// Asset is a file of a release.
type Asset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
	// Digest is GitHub's digest of the file, sha256:<hex>.
	Digest string `json:"digest,omitempty"`
}

// maxReleasePages bounds Releases: 1,000 releases.
const maxReleasePages = 10

// Releases lists owner/name's releases, newest first, with the person's
// token: ErrNotFound when the App's installation does not grant it.
func (c *Client) Releases(ctx context.Context, token, repository string) ([]Release, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return nil, err
	}
	var all []Release
	opts := &gogithub.ListOptions{PerPage: 100}
	for range maxReleasePages {
		page, resp, err := gh.Repositories.ListReleases(ctx, repo.Owner, repo.Name, opts)
		if err != nil {
			return nil, apiError(err)
		}
		for _, r := range page {
			all = append(all, release(r))
		}
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return all, nil
}

// ReleaseByTag reads the GitHub Release of tag: ErrNotFound when there is
// none.
func (c *Client) ReleaseByTag(ctx context.Context, token, repository, tag string) (Release, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return Release{}, err
	}
	r, _, err := gh.Repositories.GetReleaseByTag(ctx, repo.Owner, repo.Name, tag)
	if err != nil {
		return Release{}, apiError(err)
	}
	return release(r), nil
}

// LatestRelease reads owner/name's latest release, the newest that is no
// draft or pre-release: ErrNotFound when there is none. An empty token asks
// anonymously, which reaches a public repository.
func (c *Client) LatestRelease(ctx context.Context, token, repository string) (Release, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return Release{}, err
	}
	r, _, err := gh.Repositories.GetLatestRelease(ctx, repo.Owner, repo.Name)
	if err != nil {
		return Release{}, apiError(err)
	}
	return release(r), nil
}

// TagsAt lists the tags with prefix that point at commit sha, annotated
// tags followed to their commit.
func (c *Client) TagsAt(ctx context.Context, token, repository, prefix, sha string) ([]string, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return nil, err
	}
	refs, _, err := gh.Git.ListMatchingRefs(ctx, repo.Owner, repo.Name, "tags/"+prefix)
	if err != nil {
		return nil, apiError(err)
	}
	var tags []string
	for _, ref := range refs {
		target := ref.GetObject()
		if target.GetType() == "tag" {
			tag, _, err := gh.Git.GetTag(ctx, repo.Owner, repo.Name, target.GetSHA())
			if err != nil {
				return nil, apiError(err)
			}
			target = tag.GetObject()
		}
		if target.GetSHA() == sha {
			tags = append(tags, strings.TrimPrefix(ref.GetRef(), "refs/tags/"))
		}
	}
	return tags, nil
}

func release(r *gogithub.RepositoryRelease) Release {
	out := Release{
		TagName: r.GetTagName(), HTMLURL: r.GetHTMLURL(), Draft: r.GetDraft(), Prerelease: r.GetPrerelease(),
		PublishedAt: r.GetPublishedAt().Time,
	}
	for _, a := range r.Assets {
		out.Assets = append(out.Assets, Asset{Name: a.GetName(), DownloadURL: a.GetBrowserDownloadURL(), Digest: a.GetDigest()})
	}
	return out
}

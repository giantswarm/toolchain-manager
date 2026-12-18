package github

import (
	"context"
	"strings"
	"time"

	gogithub "github.com/google/go-github/v93/github"
)

// PullRequest is a pull request as the person's token reads it.
type PullRequest struct {
	Number         int        `json:"number"`
	HTMLURL        string     `json:"html_url"`
	Title          string     `json:"title"`
	State          string     `json:"state"`
	MergedAt       *time.Time `json:"merged_at"`
	MergeCommitSHA string     `json:"merge_commit_sha"`
	HeadRef        string     `json:"head_ref"`
	HeadSHA        string     `json:"head_sha"`
	Author         string     `json:"author"`
}

// Merged reports whether the pull request was merged.
func (p PullRequest) Merged() bool { return p.MergedAt != nil }

// Pull reads pull request number.
func (c *Client) Pull(ctx context.Context, token, repository string, number int) (PullRequest, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return PullRequest{}, err
	}
	pr, _, err := gh.PullRequests.Get(ctx, repo.Owner, repo.Name, number)
	if err != nil {
		return PullRequest{}, apiError(err)
	}
	return pullRequest(pr), nil
}

// BranchSeparator separates a branch family's prefix from the suffix each
// pull request of the family gets, as gitops-commit's forge.OpenOne names
// them.
const BranchSeparator = "_"

// maxPullPages bounds PullsOf: the newest 300 pull requests of a repository.
const maxPullPages = 3

// PullsOf lists the pull requests of the repository itself, open and
// closed, newest first, whose head is prefix or a branch of its family,
// prefix+BranchSeparator+suffix.
func (c *Client) PullsOf(ctx context.Context, token, repository, prefix string) ([]PullRequest, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return nil, err
	}
	var prs []PullRequest
	opts := &gogithub.PullRequestListOptions{State: "all", Sort: "created", Direction: "desc", ListOptions: gogithub.ListOptions{PerPage: 100}}
	for range maxPullPages {
		page, resp, err := gh.PullRequests.List(ctx, repo.Owner, repo.Name, opts)
		if err != nil {
			return nil, apiError(err)
		}
		for _, pr := range page {
			head := pr.GetHead()
			ref := head.GetRef()
			if !strings.EqualFold(head.GetRepo().GetFullName(), repository) {
				continue
			}
			if ref == prefix || strings.HasPrefix(ref, prefix+BranchSeparator) {
				prs = append(prs, pullRequest(pr))
			}
		}
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return prs, nil
}

func pullRequest(pr *gogithub.PullRequest) PullRequest {
	out := PullRequest{
		Number: pr.GetNumber(), HTMLURL: pr.GetHTMLURL(), Title: pr.GetTitle(), State: pr.GetState(),
		MergeCommitSHA: pr.GetMergeCommitSHA(), HeadRef: pr.GetHead().GetRef(), HeadSHA: pr.GetHead().GetSHA(),
		Author: pr.GetUser().GetLogin(),
	}
	if pr.MergedAt != nil {
		t := pr.MergedAt.Time
		out.MergedAt = &t
	}
	return out
}

// Job states of a commit's CI.
const (
	JobQueued  = "queued"
	JobRunning = "running"
	JobSuccess = "success"
	JobFailed  = "failed"
	JobSkipped = "skipped"
)

// Job is one CI result on a commit: a check run (a GitHub Actions job) or a
// commit status (CircleCI), with the page of its log.
type Job struct {
	Name  string `json:"name"`
	State string `json:"state"`
	URL   string `json:"url,omitempty"`
}

// Jobs reads a commit's check runs and commit statuses.
func (c *Client) Jobs(ctx context.Context, token, repository, sha string) ([]Job, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return nil, err
	}
	runs, _, err := gh.Checks.ListCheckRunsForRef(ctx, repo.Owner, repo.Name, sha, &gogithub.ListCheckRunsOptions{ListOptions: gogithub.ListOptions{PerPage: 100}})
	if err != nil {
		return nil, apiError(err)
	}
	combined, _, err := gh.Repositories.GetCombinedStatus(ctx, repo.Owner, repo.Name, sha, &gogithub.ListOptions{PerPage: 100})
	if err != nil {
		return nil, apiError(err)
	}
	jobs := make([]Job, 0, len(runs.CheckRuns)+len(combined.Statuses))
	for _, r := range runs.CheckRuns {
		jobs = append(jobs, Job{Name: r.GetName(), State: checkRunState(r.GetStatus(), r.GetConclusion()), URL: r.GetHTMLURL()})
	}
	for _, s := range combined.Statuses {
		state := JobRunning
		switch s.GetState() {
		case "success":
			state = JobSuccess
		case "failure", "error":
			state = JobFailed
		}
		jobs = append(jobs, Job{Name: s.GetContext(), State: state, URL: s.GetTargetURL()})
	}
	return jobs, nil
}

func checkRunState(status, conclusion string) string {
	switch status {
	case "in_progress":
		return JobRunning
	case "completed":
	default:
		return JobQueued
	}
	switch conclusion {
	case "success":
		return JobSuccess
	case "skipped", "neutral":
		return JobSkipped
	}
	return JobFailed
}

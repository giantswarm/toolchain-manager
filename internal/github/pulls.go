package github

import (
	"context"

	gogithub "github.com/google/go-github/v94/github"

	"github.com/giantswarm/gitops-commit/forge"
	forgegithub "github.com/giantswarm/gitops-commit/forge/github"
)

// Pull reads pull request number.
func (c *Client) Pull(ctx context.Context, token, repository string, number int) (forge.PullRequestRecord, error) {
	repo, gh, err := c.repo(token, repository)
	if err != nil {
		return forge.PullRequestRecord{}, err
	}
	pr, _, err := gh.PullRequests.Get(ctx, repo.Owner, repo.Name, number)
	if err != nil {
		return forge.PullRequestRecord{}, apiError(err)
	}
	return pullRequestRecord(repo, pr), nil
}

// LatestPullRequestForBranchFamily reads the latest build pull request as the caller.
func (c *Client) LatestPullRequestForBranchFamily(ctx context.Context, token, repository, branchPrefix string) (forge.PullRequestRecord, bool, error) {
	repo, err := Repo(repository)
	if err != nil {
		return forge.PullRequestRecord{}, false, err
	}
	remote, err := forgegithub.New(token, c.options(c.cachedHTTPClient())...)
	if err != nil {
		return forge.PullRequestRecord{}, false, apiError(err)
	}
	pr, found, err := remote.FindLatestPullRequestForBranchFamily(ctx, repo, branchPrefix)
	return pr, found, apiError(err)
}

func pullRequestRecord(repo forge.Repository, pr *gogithub.PullRequest) forge.PullRequestRecord {
	record := forge.PullRequestRecord{
		PullRequest: forge.PullRequest{
			Repository: repo, Number: pr.GetNumber(), URL: pr.GetHTMLURL(),
			Head: pr.GetHead().GetRef(), Base: pr.GetBase().GetRef(), HeadSHA: pr.GetHead().GetSHA(),
		},
		State: forge.PullRequestStateOpen,
	}
	switch {
	case pr.GetMerged() || pr.MergedAt != nil:
		record.State, record.MergeCommitSHA = forge.PullRequestStateMerged, pr.GetMergeCommitSHA()
	case pr.GetState() == "closed":
		record.State = forge.PullRequestStateClosed
	}
	return record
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

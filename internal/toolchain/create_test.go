package toolchain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/giantswarm/gitops-commit/forge"
	"github.com/giantswarm/gitops-commit/forge/forgetest"

	"github.com/giantswarm/toolchain-manager/internal/github"
	"github.com/giantswarm/toolchain-manager/internal/githubgrant"
	"github.com/giantswarm/toolchain-manager/internal/registry"
)

// fakeSource is acme/tools as GitHub's REST API answers the token "grant"
// for what the manager reads: the repository, files at a ref, pull requests,
// and the CI results, tags and releases a test sets. Commits and pull
// requests the manager opens go to a forgetest.Remote.
type fakeSource struct {
	mu       sync.Mutex
	push     bool
	files    map[string]string // ref:path → content
	pulls    []map[string]any
	jobs     map[string]string // sha → check-runs JSON
	statuses map[string]string // sha → statuses JSON
	tags     string            // matching-refs JSON
	releases map[string]string // tag → release JSON
	list     string            // releases JSON
}

func newFakeSource(t *testing.T) (*fakeSource, *github.Client) {
	t.Helper()
	f := &fakeSource{
		push:     true,
		files:    map[string]string{"main:toolchains/helm/Dockerfile": "FROM scratch"},
		jobs:     map[string]string{},
		statuses: map[string]string{},
		tags:     "[]",
		releases: map[string]string{},
		list:     "[]",
	}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, &github.Client{API: srv.URL, HTTP: srv.Client()}
}

func (f *fakeSource) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer grant" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/repos/acme/tools")
	write := func(v string) { _, _ = w.Write([]byte(v)) }
	switch {
	case path == "/releases":
		write(f.list)
	case path == "":
		write(fmt.Sprintf(`{"full_name":"acme/tools","default_branch":"main","permissions":{"push":%t}}`, f.push))
	case strings.HasPrefix(path, "/contents/"):
		content, ok := f.files[r.URL.Query().Get("ref")+":"+strings.TrimPrefix(path, "/contents/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		b, _ := json.Marshal(map[string]any{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))})
		_, _ = w.Write(b)
	case path == "/pulls":
		b, _ := json.Marshal(append([]map[string]any{}, f.pulls...))
		_, _ = w.Write(b)
	case strings.HasPrefix(path, "/pulls/"):
		for _, pr := range f.pulls {
			if fmt.Sprint(pr["number"]) == strings.TrimPrefix(path, "/pulls/") {
				b, _ := json.Marshal(pr)
				_, _ = w.Write(b)
				return
			}
		}
		http.NotFound(w, r)
	case strings.HasSuffix(path, "/check-runs"):
		write(`{"check_runs":` + or(f.jobs[strings.Split(path, "/")[2]], "[]") + `}`)
	case strings.HasSuffix(path, "/status"):
		write(`{"statuses":` + or(f.statuses[strings.Split(path, "/")[2]], "[]") + `}`)
	case strings.HasPrefix(path, "/git/matching-refs/tags/"):
		write(f.tags)
	case strings.HasPrefix(path, "/releases/tags/"):
		rel, ok := f.releases[strings.TrimPrefix(path, "/releases/tags/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		write(rel)
	default:
		http.NotFound(w, r)
	}
}

// addPull adds an open pull request of acme/tools from branch, its head at
// sha, numbered from 7.
func (f *fakeSource) addPull(branch, sha string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 7 + len(f.pulls)
	pr := map[string]any{"number": n, "html_url": fmt.Sprintf("https://github.com/acme/tools/pull/%d", n), "state": "open",
		"head": map[string]any{"ref": branch, "sha": sha, "repo": map[string]any{"id": 42, "full_name": "acme/tools"}},
		"base": map[string]any{"ref": "main", "repo": map[string]any{"id": 42}}}
	f.pulls = append([]map[string]any{pr}, f.pulls...)
	return pr
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

var acmeTools = forge.Repository{Owner: "acme", Name: "tools"}

// acmeCatalog offers acme/tools alone: its reads from f, its commits and
// pull requests in a forgetest.Remote whose main holds mainFiles.
func acmeCatalog(t *testing.T, mainFiles map[string]string) (*Catalog, *fakeSource, *forgetest.Remote) {
	t.Helper()
	c := newCatalog(t)
	f, gh := newFakeSource(t)
	c.GitHub = gh
	remote := forgetest.NewRemote()
	seed := map[string][]byte{"toolchains/helm/Dockerfile": []byte("FROM scratch")}
	for path, content := range mainFiles {
		seed[path] = []byte(content)
	}
	remote.AddBranch(acmeTools, "main", seed)
	c.Remotes = func(token string) (github.Remote, error) {
		if token != "grant" {
			return nil, &forge.AuthError{Op: "new client", Status: http.StatusUnauthorized}
		}
		return remote, nil
	}
	return c, f, remote
}

func TestCreateOpensAPullRequestAsThePerson(t *testing.T) {
	c, _, remote := acmeCatalog(t, nil)
	golden, err := os.ReadFile("../api/testdata/golden/toolchains/golangci-lint/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}

	res, err := c.Create(as("grant"), "", "", string(golden))
	if err != nil {
		t.Fatal(err)
	}
	cr := res.Created
	if cr == nil || cr.Toolchain != "golangci-lint" || cr.Pull != 1 || !strings.HasPrefix(cr.Branch, "toolchain/golangci-lint_") || !cr.Written || cr.Source != "acme-tools" {
		t.Fatalf("created = %+v (%s)", cr, res.Message)
	}
	if got := remote.Files(acmeTools, cr.Branch)["toolchains/golangci-lint/Dockerfile"]; string(got) != string(golden) {
		t.Errorf("committed Dockerfile = %q", got)
	}
	pr := remote.PullRequests()[0]
	if pr.Title != "feat(golangci-lint): add the golangci-lint toolchain" || pr.Base != "main" ||
		!strings.Contains(pr.Body, "`golangci-lint`: `golangci-lint --version`") {
		t.Errorf("pull request = %+v", pr)
	}

	if _, err := c.Create(as("grant"), "acme/tools", "", string(golden)); err == nil || !strings.Contains(err.Error(), "open pull request, "+pr.URL) {
		t.Errorf("a second create = %v, want the open pull request", err)
	}

	// The pull request closed unmerged: a new create opens one on a branch
	// of its own, without the closed one's commits.
	if err := remote.Close(t.Context(), pr.PullRequest, false); err != nil {
		t.Fatal(err)
	}
	again, err := c.Create(as("grant"), "", "", string(golden))
	if err != nil || again.Created.Pull != 2 || again.Created.Branch == cr.Branch {
		t.Fatalf("create after a closed pull request = %+v, %v", again.Created, err)
	}
	if commits := remote.Commits(acmeTools, again.Created.Branch); len(commits) != 1 {
		t.Errorf("the new branch carries %d commits, want its own one", len(commits))
	}
}

func TestCreateHoldsAHandWrittenDockerfileToItsName(t *testing.T) {
	c, f, remote := acmeCatalog(t, nil)
	goDockerfile := strings.ReplaceAll(handWritten, `name="go"`, `name="gotools"`)
	helmGolden, err := os.ReadFile("../api/testdata/golden/toolchains/helm/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct{ name, dockerfile, err string }{
		"no name":               {dockerfile: goDockerfile, err: "name the toolchain"},
		"name and label differ": {name: "golang", dockerfile: goDockerfile, err: `"gotools", want "golang"`},
		"the source has it":     {name: "helm", dockerfile: strings.ReplaceAll(handWritten, `name="go"`, `name="helm"`), err: "already has toolchain helm"},
		"not a toolchain name":  {name: "Go", dockerfile: goDockerfile, err: "want [a-z0-9-]"},
		"a written one renamed": {name: "other", dockerfile: string(helmGolden), err: "is toolchain helm, not other"},
		"its own name":          {name: "gotools", dockerfile: goDockerfile},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := c.Create(as("grant"), "", tc.name, tc.dockerfile)
			if tc.err == "" {
				if err != nil {
					t.Errorf("err = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("err = %v, want %q", err, tc.err)
			}
		})
	}
	committed := false
	for _, pr := range remote.PullRequests() {
		committed = committed || remote.Files(acmeTools, pr.Head)["toolchains/gotools/Dockerfile"] != nil
	}
	if !committed {
		t.Error("the hand-written gotools was not committed")
	}

	f.push = false
	if _, err := c.Create(as("grant"), "", "jq", strings.ReplaceAll(handWritten, `name="go"`, `name="jq"`)); err == nil || !strings.Contains(err.Error(), "cannot push") {
		t.Errorf("create without push access = %v", err)
	}
	if _, err := c.Create(as(""), "", "jq", strings.ReplaceAll(handWritten, `name="go"`, `name="jq"`)); !errors.Is(err, githubgrant.ErrNotGranted) {
		t.Errorf("without the grant = %v", err)
	}
}

func TestBuildStatusFollowsThePullRequestToItsRelease(t *testing.T) {
	c, f, _ := acmeCatalog(t, nil)
	pr := f.addPull("toolchain/jq", "head")
	step := func(want string) *Build {
		t.Helper()
		res, err := c.BuildStatus(as("grant"), "", "jq", 0, false)
		if err != nil {
			t.Fatal(err)
		}
		if res.Build.State != want {
			t.Fatalf("state = %s (%s), want %s", res.Build.State, res.Message, want)
		}
		return res.Build
	}

	step(StateQueued)
	f.jobs["head"] = `[{"name":"Toolchain contract","status":"queued"},{"name":"Lint","status":"completed","conclusion":"skipped"}]`
	step(StateQueued)
	f.jobs["head"] = `[{"name":"Toolchain contract","status":"in_progress","html_url":"https://github.com/acme/tools/actions/runs/1/job/2"}]`
	b := step(StateChecking)
	if len(b.Jobs) != 1 || b.Commit != "head" || b.Pull != 7 {
		t.Errorf("checking = %+v", b)
	}
	f.jobs["head"] = `[{"name":"Toolchain contract","status":"completed","conclusion":"failure","html_url":"https://github.com/acme/tools/actions/runs/1/job/2"}]`
	if b := step(StateFailed); b.Log != "https://github.com/acme/tools/actions/runs/1/job/2" {
		t.Errorf("failed without the job's log: %+v", b)
	}
	f.jobs["head"] = `[{"name":"Toolchain contract","status":"completed","conclusion":"success"}]`
	f.statuses["head"] = `[{"context":"ci/circleci: lint","state":"pending","target_url":"https://circleci.com/1"}]`
	step(StateChecking)
	f.statuses["head"] = `[{"context":"ci/circleci: lint","state":"success"}]`
	step(StateChecked)

	merged := time.Date(2026, 10, 23, 10, 0, 0, 0, time.UTC)
	pr["state"], pr["merged_at"], pr["merge_commit_sha"] = "closed", merged, "merge"
	step(StateQueued)
	f.jobs["merge"] = `[{"name":"Release","status":"in_progress"}]`
	step(StateBuilding)
	f.tags = `[{"ref":"refs/tags/jq/v0.1.0","object":{"type":"commit","sha":"older"}},{"ref":"refs/tags/jq/v0.2.0","object":{"type":"commit","sha":"merge"}}]`
	step(StateBuilding) // tagged, no release yet
	f.releases["jq/v0.2.0"] = `{"tag_name":"jq/v0.2.0","html_url":"https://github.com/acme/tools/releases/tag/jq/v0.2.0"}`
	images := images{}
	c.Registry = images
	step(StateBuilding) // released, the image not pushed yet
	images["registry.acme.io/acme-tools/jq:0.2.0"] = nil
	step(StateBuilding) // the image pushed, its job still runs
	f.jobs["merge"] = `[{"name":"Release","status":"completed","conclusion":"success"}]`
	b = step(StatePublished)
	if b.Version != "v0.2.0" || b.Image != "registry.acme.io/acme-tools/jq:0.2.0" || b.ReleaseURL == "" {
		t.Errorf("published = %+v", b)
	}

	// A registry that wants credentials: published once every job passed.
	images["registry.acme.io/acme-tools/jq:0.2.0"] = registry.ErrUnknown
	step(StatePublished)
	f.jobs["merge"] = `[{"name":"Release","status":"in_progress"}]`
	step(StateBuilding)
	f.jobs["merge"] = `[{"name":"Release","status":"completed","conclusion":"success"}]`

	f.tags = `[]`
	step(StateUnreleased)
	f.jobs["merge"] = `[{"name":"Release","status":"completed","conclusion":"failure","html_url":"https://github.com/acme/tools/actions/runs/3/job/4"}]`
	step(StateFailed)

	pr["merged_at"] = nil
	step(StateClosed)
}

// images are the image tags that exist, or the error asking for one gives.
type images map[string]error

func (i images) Exists(_ context.Context, image string) (bool, error) {
	err, ok := i[image]
	return ok && err == nil, err
}

func TestBuildStatusWaitsForTheStateToMove(t *testing.T) {
	poll, maxWait := statusPoll, statusMaxWait
	statusPoll, statusMaxWait = 10*time.Millisecond, time.Second
	t.Cleanup(func() { statusPoll, statusMaxWait = poll, maxWait })

	c, f, _ := acmeCatalog(t, nil)
	f.addPull("toolchain/jq_a1", "head")
	go func() {
		time.Sleep(50 * time.Millisecond)
		f.mu.Lock()
		f.jobs["head"] = `[{"name":"Toolchain contract","status":"in_progress"}]`
		f.mu.Unlock()
	}()
	res, err := c.BuildStatus(as("grant"), "acme-tools", "jq", 7, true)
	if err != nil || res.Build.State != StateChecking {
		t.Errorf("waited = %+v, %v, want checking", res.Build, err)
	}

	start := time.Now()
	res, err = c.BuildStatus(as("grant"), "", "jq", 0, true)
	if err != nil || res.Build.State != StateChecking || time.Since(start) < 900*time.Millisecond {
		t.Errorf("an unmoved state = %+v, %v after %s, want checking after the wait", res.Build, err, time.Since(start))
	}
}

func TestBuildStatusRefuses(t *testing.T) {
	c, _, _ := acmeCatalog(t, nil)
	for name, tc := range map[string]struct {
		name string
		pull int
		err  string
	}{
		"no pull request": {name: "jq", err: "no pull request from toolchain/jq"},
		"unknown number":  {name: "jq", pull: 99, err: "no pull request 99"},
		"unnamed":         {err: "name the toolchain"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := c.BuildStatus(as("grant"), "", tc.name, tc.pull, false); err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("err = %v, want %q", err, tc.err)
			}
		})
	}
	if _, err := c.BuildStatus(as(""), "", "jq", 0, false); !errors.Is(err, githubgrant.ErrNotGranted) {
		t.Errorf("without the grant = %v", err)
	}
	two := newCatalog(t, platform)
	if _, err := two.BuildStatus(as("grant"), "", "jq", 0, false); err == nil || !strings.Contains(err.Error(), "name the source") {
		t.Errorf("two offered sources = %v", err)
	}
}

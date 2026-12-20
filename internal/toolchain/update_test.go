package toolchain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/giantswarm/gitops-commit/forge/forgetest"

	"github.com/giantswarm/toolchain-manager/api/v1alpha1"
	"github.com/giantswarm/toolchain-manager/internal/binaries"
	"github.com/giantswarm/toolchain-manager/internal/dockerfile"
	"github.com/giantswarm/toolchain-manager/internal/github"
	"github.com/giantswarm/toolchain-manager/internal/packages"
	"github.com/giantswarm/toolchain-manager/internal/packages/alpine"
	"github.com/giantswarm/toolchain-manager/internal/update"
)

// newUpdater checks against the recorded Alpine indexes and a GitHub whose
// golangci-lint's latest release is latest.
func newUpdater(t *testing.T, latest string) *update.Updater {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/golangci/golangci-lint/releases/latest" {
			_, _ = w.Write([]byte(`{"tag_name":"` + latest + `"}`))
			return
		}
		tag, ok := strings.CutPrefix(r.URL.Path, "/repos/golangci/golangci-lint/releases/tags/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		var assets []map[string]string
		for _, arch := range []string{"amd64", "arm64"} {
			name := "golangci-lint-" + strings.TrimPrefix(tag, "v") + "-linux-" + arch + ".tar.gz"
			assets = append(assets, map[string]string{"name": name, "digest": "sha256:" + strings.Repeat("c", 64),
				"browser_download_url": "https://github.com/golangci/golangci-lint/releases/download/" + tag + "/" + name})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": assets})
	}))
	t.Cleanup(srv.Close)
	reg, err := packages.NewRegistry(alpine.New(alpine.Config{Fetcher: alpine.DirFetcher("../packages/alpine/testdata/apkindex")}))
	if err != nil {
		t.Fatal(err)
	}
	return &update.Updater{Packages: reg, Writer: dockerfile.Writer{Sources: reg}, Binaries: binaries.Resolver{Releases: &github.Client{API: srv.URL, HTTP: srv.Client()}, Client: srv.Client()},
		GitHub: &github.Client{API: srv.URL, HTTP: srv.Client()}}
}

// lintDockerfile is a written toolchain lint: helm at helm, golangci-lint at
// golangci.
func lintDockerfile(t *testing.T, u *update.Updater, helm, golangci string) string {
	t.Helper()
	v := strings.TrimPrefix(golangci, "v")
	asset := func(arch string) binaries.Asset {
		return binaries.Asset{Arch: arch, SHA256: strings.Repeat("1", 64),
			URL: "https://github.com/golangci/golangci-lint/releases/download/" + golangci + "/golangci-lint-" + v + "-linux-" + arch + ".tar.gz"}
	}
	d, err := u.Writer.Write(dockerfile.Spec{
		Name: "lint", Source: "alpine", Branch: "v3.24", Harnesses: []string{"kagent"},
		Packages: []packages.Pin{{Name: "helm", Version: helm}},
		Binaries: []binaries.Binary{{Name: "golangci-lint", Version: golangci, From: "golangci/golangci-lint", Assets: []binaries.Asset{asset("amd64"), asset("arm64")}}},
		Tools:    []packages.Tool{{Name: "helm", Version: "helm version"}, {Name: "golangci-lint", Path: "usr/local/bin/golangci-lint", Version: "golangci-lint --version"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(d)
}

// updateCatalog is acme/tools publishing lint v0.1.0 from dockerfile, its
// team team-tools in C0123ABCDE.
func updateCatalog(t *testing.T, latest, helm, golangci string) (*Catalog, *fakeSource, *forgetest.Remote) {
	t.Helper()
	c, f, remote := acmeCatalog(t, nil)
	c.Updater = newUpdater(t, latest)
	ctx := context.Background()
	var src v1alpha1.ToolchainSource
	if err := c.Sources.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: "acme-tools"}, &src); err != nil {
		t.Fatal(err)
	}
	src.Spec.Team, src.Spec.SlackChannel = "team-tools", "C0123ABCDE"
	if err := c.Sources.Client.Update(ctx, &src); err != nil {
		t.Fatal(err)
	}
	d := lintDockerfile(t, c.Updater, helm, golangci)
	f.files["lint/v0.1.0:toolchains/lint/Dockerfile"] = d
	if err := remote.Commit(ctx, acmeTools, "main", "feat(lint): add the lint toolchain", map[string][]byte{"toolchains/lint/Dockerfile": []byte(d)}); err != nil {
		t.Fatal(err)
	}
	f.list = `[{"tag_name":"lint/v0.1.0","html_url":"https://github.com/acme/tools/releases/tag/lint/v0.1.0"}]`
	return c, f, remote
}

func TestUpdateOpensAMinorUpdateThatMergesOnceReviewedAndGreen(t *testing.T) {
	c, _, remote := updateCatalog(t, "v2.15.0", "3.19.0-r1", "v2.14.0")

	res, err := c.Update(as("grant"), "", "lint", nil)
	if err != nil {
		t.Fatal(err)
	}
	u := res.Update
	if u == nil || u.Pull != 1 || !strings.HasPrefix(u.Branch, "toolchain-update/lint_") || u.Major || !u.AutoMerge || u.From != "v0.1.0" || len(u.Changes) != 2 || u.Note != "" {
		t.Fatalf("update = %+v (%s)", u, res.Message)
	}
	pr := remote.PullRequests()[0]
	if pr.Title != "feat(lint): update helm 3.19.0-r1 → 3.19.0-r9, golangci-lint v2.14.0 → v2.15.0" ||
		!strings.Contains(pr.Body, "| binary `golangci-lint` | v2.14.0 | v2.15.0 |") {
		t.Errorf("pull request = %+v", pr)
	}
	committed, err := dockerfile.Read(remote.Files(acmeTools, u.Branch)["toolchains/lint/Dockerfile"])
	if err != nil || committed.Packages[0].Version != "3.19.0-r9" || committed.Binaries[0].Version != "v2.15.0" {
		t.Errorf("committed spec = %+v, %v", committed, err)
	}
	if !pr.AutoMerge || len(pr.Approvals) != 0 {
		t.Errorf("auto-merge %v, approvals %q: the update merges on its own reviews and checks", pr.AutoMerge, pr.Approvals)
	}

	if _, err := c.Update(as("grant"), "", "lint", nil); err == nil || !strings.Contains(err.Error(), "open update, "+pr.URL) {
		t.Errorf("a second update = %v", err)
	}
}

func TestUpdateOfAMajorIsReviewedLikeAnyOther(t *testing.T) {
	c, _, remote := updateCatalog(t, "v2.15.0", "3.19.0-r9", "v1.64.8")

	res, err := c.Update(as("grant"), "acme/tools", "lint", nil)
	if err != nil {
		t.Fatal(err)
	}
	pr := remote.PullRequests()[0]
	if u := res.Update; u == nil || !u.Major || !u.AutoMerge || u.Note != "" || pr.Title != "feat(lint)!: update golangci-lint v1.64.8 → v2.15.0" {
		t.Fatalf("update = %+v, title %v (%s)", u, pr.Title, res.Message)
	}
	if !strings.Contains(pr.Body, "next major version") || !strings.Contains(pr.Body, "required reviews and checks") {
		t.Errorf("body = %s", pr.Body)
	}
	if !pr.AutoMerge || len(pr.Approvals) != 0 {
		t.Errorf("auto-merge %v, approvals %q", pr.AutoMerge, pr.Approvals)
	}
}

func TestUpdateRefusals(t *testing.T) {
	c, _, _ := updateCatalog(t, "v2.15.0", "3.19.0-r9", "v2.15.0")
	if res, err := c.Update(as("grant"), "", "lint", nil); err != nil || res.Update != nil || !strings.Contains(res.Message, "up to date") {
		t.Errorf("an up-to-date toolchain = %+v, %v", res, err)
	}

	c, f, _ := updateCatalog(t, "v2.15.0", "3.19.0-r1", "v2.15.0")
	f.files["lint/v0.1.0:toolchains/lint/Dockerfile"] = strings.ReplaceAll(handWritten, `name="go"`, `name="lint"`)
	if _, err := c.Update(as("grant"), "", "lint", nil); err == nil || !strings.Contains(err.Error(), "hand-written") {
		t.Errorf("a hand-written toolchain = %v", err)
	}

	c, _, remote := updateCatalog(t, "v2.15.0", "3.19.0-r1", "v2.15.0")
	changed := append(remote.Files(acmeTools, "main")["toolchains/lint/Dockerfile"], '\n')
	if err := remote.Commit(t.Context(), acmeTools, "main", "fix(lint): a newline", map[string][]byte{"toolchains/lint/Dockerfile": changed}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Update(as("grant"), "", "lint", nil); err == nil || !strings.Contains(err.Error(), "changed since lint v0.1.0") {
		t.Errorf("a Dockerfile changed since its release = %v", err)
	}

	c, f, _ = updateCatalog(t, "v2.15.0", "3.19.0-r1", "v2.15.0")
	f.push = false
	if _, err := c.Update(as("grant"), "", "lint", nil); err == nil || !strings.Contains(err.Error(), "cannot push") {
		t.Errorf("an update without push access = %v", err)
	}
}

func TestListAndDescribeCarryTheOutdatedMark(t *testing.T) {
	c, _, _ := updateCatalog(t, "v2.15.0", "3.19.0-r1", "v2.15.0")
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	notified := &noticeLog{}
	c.Updates = &update.Watch{Updater: c.Updater, Client: fake.NewClientBuilder().WithScheme(scheme).Build(), Namespace: ns,
		Name: "toolchain-manager-updates", Notifier: notified}
	ctx := as("grant")

	list, err := c.List(ctx, ListOptions{Name: "lint"})
	if err != nil || len(list.Toolchains) != 1 || list.Toolchains[0].Outdated != nil {
		t.Fatalf("list before a check = %+v, %v", list, err)
	}
	if err := c.checkUpdates(t.Context(), "grant"); err != nil {
		t.Fatal(err)
	}
	list, err = c.List(ctx, ListOptions{Name: "lint"})
	if err != nil {
		t.Fatal(err)
	}
	o := list.Toolchains[0].Outdated
	if o == nil || len(o.Outdated) != 1 || o.Outdated[0].Name != "helm" || !strings.Contains(o.Message, "update_toolchain") {
		t.Fatalf("mark = %+v", o)
	}
	if len(notified.channels) != 1 || notified.channels[0] != "team-tools C0123ABCDE" {
		t.Errorf("notices = %q", notified.channels)
	}
	d, err := c.Describe(ctx, "lint", "", "")
	if err != nil || d.Toolchain.Outdated == nil || d.Toolchain.Outdated.Outdated[0].To != "3.19.0-r9" {
		t.Errorf("describe = %+v, %v", d.Toolchain, err)
	}
}

type noticeLog struct{ channels []string }

func (n *noticeLog) Notice(_ context.Context, team, channel, _, _, _ string) error {
	n.channels = append(n.channels, team+" "+channel)
	return nil
}

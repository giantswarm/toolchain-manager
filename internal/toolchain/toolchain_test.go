package toolchain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/providers"

	"github.com/giantswarm/toolchain-manager/api/v1alpha1"
	"github.com/giantswarm/toolchain-manager/internal/github"
	"github.com/giantswarm/toolchain-manager/internal/githubgrant"
	"github.com/giantswarm/toolchain-manager/internal/source"
)

const ns = "agent-platform"

var alice = &providers.UserInfo{ID: "a", Email: "alice@example.com", EmailVerified: true}

// handWritten is a hand-written Dockerfile's tail, as giantswarm/agent-toolchains'
// go toolchain labels its image.
const handWritten = `FROM alpine:3.24 AS build
LABEL stage="build"
# The image is the mount directory.
FROM scratch
COPY --from=build /opt/kagent/tools/go/ /
LABEL io.giantswarm.toolchain.name="go" \
      io.giantswarm.toolchain.harnesses="kagent,claude,codex,omp" \
      io.giantswarm.toolchain.egress="https://proxy.golang.org,https://sum.golang.org" \
      io.giantswarm.toolchain.tool.go="go version && go env GOROOT" \
      io.giantswarm.toolchain.tool.gofmt="echo 'package p' | gofmt" \
      io.giantswarm.toolchain.tool.say="echo \"hi\" \$HOME"
`

// gitHubFor answers the token "grant": giantswarm/agent-toolchains publishes
// go (two versions, a draft and a pre-release beside them), acme/tools
// publishes helm and go, acme/pending publishes jq, acme/gone is not reached.
func gitHubFor(t *testing.T) *github.Client {
	t.Helper()
	written, err := os.ReadFile("../api/testdata/golden/toolchains/helm/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer grant" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path + "?" + r.URL.RawQuery {
		case "/repos/giantswarm/agent-toolchains/releases?per_page=100":
			_, _ = w.Write([]byte(`[
				{"tag_name":"go/v0.10.0","html_url":"https://github.com/giantswarm/agent-toolchains/releases/tag/go/v0.10.0","published_at":"2026-10-22T16:29:00Z"},
				{"tag_name":"go/v0.11.0","draft":true},
				{"tag_name":"go/v0.12.0-rc.1","prerelease":true},
				{"tag_name":"go/v0.9.0","published_at":"2026-10-20T10:00:00Z"},
				{"tag_name":"v1.0.0"}
			]`))
		case "/repos/acme/tools/releases?per_page=100":
			_, _ = w.Write([]byte(`[{"tag_name":"helm/v0.1.0","published_at":"2026-10-23T08:00:00Z"},{"tag_name":"go/v0.1.0"}]`))
		case "/repos/acme/pending/releases?per_page=100":
			_, _ = w.Write([]byte(`[{"tag_name":"jq/v0.1.0"}]`))
		case "/repos/giantswarm/agent-toolchains?":
			_, _ = w.Write([]byte(`{"full_name":"giantswarm/agent-toolchains","default_branch":"main","permissions":{"push":true}}`))
		case "/repos/acme/tools?":
			_, _ = w.Write([]byte(`{"full_name":"acme/tools","default_branch":"main","permissions":{"pull":true}}`))
		case "/repos/giantswarm/agent-toolchains/contents/toolchains/go/Dockerfile?ref=go%2Fv0.9.0",
			"/repos/giantswarm/agent-toolchains/contents/toolchains/go/Dockerfile?ref=go%2Fv0.10.0":
			_, _ = w.Write(fileContent(handWritten))
		case "/repos/acme/tools/contents/toolchains/helm/Dockerfile?ref=helm%2Fv0.1.0":
			_, _ = w.Write(fileContent(string(written)))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &github.Client{API: srv.URL, HTTP: srv.Client()}
}

// fileContent is GitHub's contents answer for a file holding content.
func fileContent(content string) []byte {
	b, _ := json.Marshal(map[string]any{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))})
	return b
}

func newCatalog(t *testing.T, configured ...source.Configured) *Catalog {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	src := func(name, repo string, phase v1alpha1.Phase) client.Object {
		return &v1alpha1.ToolchainSource{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
			Spec:       v1alpha1.ToolchainSourceSpec{Repository: repo, URL: "https://github.com/" + repo, Registry: "registry.acme.io/" + name},
			Status:     v1alpha1.ToolchainSourceStatus{Phase: phase},
		}
	}
	gh := gitHubFor(t)
	m := &source.Manager{
		Client: fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&v1alpha1.ToolchainSource{}).WithObjects(
			src("acme-tools", "acme/tools", v1alpha1.PhaseApproved),
			src("acme-pending", "acme/pending", v1alpha1.PhasePending),
		).Build(),
		Namespace:   ns,
		Configured:  configured,
		GitHub:      gh,
		Credentials: githubgrant.New(nil, nil),
	}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	return &Catalog{Sources: m, GitHub: gh}
}

var platform = source.Configured{Repository: "giantswarm/agent-toolchains", Registry: "gsoci.azurecr.io/giantswarm/agent-toolchains"}

func as(grant string) context.Context {
	return githubgrant.ContextWithMusterToken(handler.ContextWithUserInfo(context.Background(), alice), grant)
}

func TestListShowsTheOfferedSourcesPublishedToolchains(t *testing.T) {
	c := newCatalog(t, platform, source.Configured{Repository: "acme/gone", Registry: "registry.acme.io/gone"})
	res, err := c.List(as("grant"), ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ name, source, version, image string }
	var got []row
	for _, tc := range res.Toolchains {
		got = append(got, row{tc.Name, tc.Source, tc.Version, tc.Image})
	}
	want := []row{
		{"go", "acme-tools", "v0.1.0", "registry.acme.io/acme-tools/go:0.1.0"},
		{"go", "giantswarm-agent-toolchains", "v0.10.0", "gsoci.azurecr.io/giantswarm/agent-toolchains/go:0.10.0"},
		{"helm", "acme-tools", "v0.1.0", "registry.acme.io/acme-tools/helm:0.1.0"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("toolchains = %+v, want %+v (the pending source's jq not offered)", got, want)
	}
	platformGo := res.Toolchains[1]
	if got := platformGo.versionNames(); !reflect.DeepEqual(got, []string{"v0.10.0", "v0.9.0"}) {
		t.Errorf("versions = %v, want v0.10.0, v0.9.0: no draft, no pre-release", got)
	}
	if platformGo.PublishedAt == nil || platformGo.ReleaseURL == "" {
		t.Errorf("go = %+v, want its release", platformGo)
	}
	if len(res.Unreachable) != 1 || res.Unreachable[0].Repository != "acme/gone" {
		t.Errorf("unreachable = %+v, want acme/gone", res.Unreachable)
	}

	one, err := c.List(as("grant"), ListOptions{Source: "acme/tools"})
	if err != nil {
		t.Fatal(err)
	}
	if len(one.Toolchains) != 2 || one.Toolchains[0].Source != "acme-tools" {
		t.Errorf("acme/tools = %+v", one.Toolchains)
	}
	if _, err := c.List(as("grant"), ListOptions{Source: "acme-pending"}); err == nil || !strings.Contains(err.Error(), "no offered source") {
		t.Errorf("a pending source listed: %v", err)
	}
}

func TestListNeedsTheGrant(t *testing.T) {
	c := newCatalog(t, platform)
	for name, grant := range map[string]string{"no grant": "", "grant refused": "revoked"} {
		t.Run(name, func(t *testing.T) {
			res, err := c.List(as(grant), ListOptions{})
			if !errors.Is(err, githubgrant.ErrNotGranted) || len(res.Toolchains) != 0 {
				t.Errorf("res = %+v, %v, want the grant asked for", res, err)
			}
		})
	}
	if _, err := c.List(context.Background(), ListOptions{}); err == nil || !strings.Contains(err.Error(), "no verified caller") {
		t.Errorf("listed without a caller: %v", err)
	}
}

func TestDescribeReadsTheVersionsLabels(t *testing.T) {
	c := newCatalog(t, platform)

	res, err := c.Describe(as("grant"), "go", "giantswarm/agent-toolchains", "0.9.0")
	if err != nil {
		t.Fatal(err)
	}
	d := res.Toolchain
	if d.Version != "v0.9.0" || d.Image != "gsoci.azurecr.io/giantswarm/agent-toolchains/go:0.9.0" || d.Written {
		t.Errorf("go = %+v", d)
	}
	if d.Dockerfile != "https://github.com/giantswarm/agent-toolchains/blob/go/v0.9.0/toolchains/go/Dockerfile" {
		t.Errorf("dockerfile = %s", d.Dockerfile)
	}
	wantTools := []Tool{{"go", "go version && go env GOROOT"}, {"gofmt", "echo 'package p' | gofmt"}, {"say", `echo "hi" $HOME`}}
	if !reflect.DeepEqual(d.Tools, wantTools) {
		t.Errorf("tools = %+v, want %+v", d.Tools, wantTools)
	}
	if !reflect.DeepEqual(d.Harnesses, []string{"kagent", "claude", "codex", "omp"}) || len(d.Egress) != 2 {
		t.Errorf("declaration = %+v", d.Declaration)
	}

	helm, err := c.Describe(as("grant"), "helm", "", "")
	if err != nil {
		t.Fatal(err)
	}
	h := helm.Toolchain
	if !h.Written || h.Version != "v0.1.0" || h.Packages["helm"] != "3.19.0-r9" || len(h.Tools) != 1 || h.Tools[0].Name != "helm" {
		t.Errorf("helm = %+v", h)
	}

	for name, tc := range map[string]struct{ name, source, version, err string }{
		"two sources publish it": {name: "go", err: "name the source"},
		"not published":          {name: "jq", err: "no published toolchain jq"},
		"no such version":        {name: "helm", version: "v9.9.9", err: "no published version v9.9.9"},
		"unnamed":                {err: "name the toolchain"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := c.Describe(as("grant"), tc.name, tc.source, tc.version); err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("err = %v, want %q", err, tc.err)
			}
		})
	}

	if _, err := c.Describe(as(""), "helm", "", ""); !errors.Is(err, githubgrant.ErrNotGranted) {
		t.Errorf("without the grant = %v", err)
	}
}

func TestListReadsReleaseMetadataWithoutDockerfiles(t *testing.T) {
	c := newCatalog(t, platform)
	transport := c.GitHub.HTTP.Transport
	c.GitHub.HTTP.Transport = catalogRoundTrip(func(request *http.Request) (*http.Response, error) {
		if strings.Contains(request.URL.Path, "/contents/") {
			t.Errorf("list read a Dockerfile at %s", request.URL.Path)
		}
		return transport.RoundTrip(request)
	})
	res, err := c.List(as("grant"), ListOptions{Name: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Toolchains) != 2 {
		t.Fatalf("go = %+v, want the two sources' go", res.Toolchains)
	}
	platformGo := res.Toolchains[1]
	if !reflect.DeepEqual(platformGo.Versions, []string{"v0.10.0", "v0.9.0"}) {
		t.Errorf("versions = %v, want the names, newest first", platformGo.Versions)
	}
	for _, v := range platformGo.Published {
		if v.Image != "gsoci.azurecr.io/giantswarm/agent-toolchains/go:"+strings.TrimPrefix(v.Version, "v") {
			t.Errorf("go %s image = %s", v.Version, v.Image)
		}
	}
}

type catalogRoundTrip func(*http.Request) (*http.Response, error)

func (roundTrip catalogRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func TestDeprecateRequiresConfirmationAndLeavesTheList(t *testing.T) {
	c := newCatalog(t, platform)
	ctx := as("grant")
	in := DeprecateInput{Name: "go", Source: "giantswarm/agent-toolchains", Version: "0.10.0", Reason: "go 1.25 is out of support"}

	preview, err := c.Deprecate(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Changed || preview.Deprecated {
		t.Errorf("preview = %+v, want no change", preview)
	}
	if !strings.Contains(preview.Message, "Preview usage") || !strings.Contains(preview.Message, "confirm") {
		t.Errorf("message = %s", preview.Message)
	}
	offered := func() Toolchain {
		t.Helper()
		res, err := c.List(as("grant"), ListOptions{Name: "go", Source: "giantswarm/agent-toolchains"})
		if err != nil || len(res.Toolchains) != 1 {
			t.Fatalf("list = %+v, %v", res, err)
		}
		return res.Toolchains[0]
	}
	if got := offered().Version; got != "v0.10.0" {
		t.Fatalf("a preview deprecated it: newest = %s", got)
	}

	in.Confirm = true
	done, err := c.Deprecate(ctx, in)
	if err != nil || !done.Changed || !done.Deprecated {
		t.Fatalf("deprecate = %+v, %v", done, err)
	}
	if got := offered(); got.Version != "v0.9.0" || !reflect.DeepEqual(got.Versions, []string{"v0.9.0"}) || len(got.Published) != 1 {
		t.Errorf("offered = %s %v, want v0.9.0 alone: the deprecated version left the list", got.Version, got.Versions)
	}
	all, err := c.List(as("grant"), ListOptions{Name: "go", Source: "giantswarm/agent-toolchains", Deprecated: true})
	if err != nil {
		t.Fatal(err)
	}
	if v := all.Toolchains[0].Published[0]; v.Version != "v0.10.0" || v.Deprecated == nil || v.Deprecated.By != "alice@example.com" || v.Deprecated.Reason != in.Reason {
		t.Errorf("listed with the deprecated = %+v", v)
	}
	described, err := c.Describe(as("grant"), "go", "giantswarm/agent-toolchains", "v0.10.0")
	if err != nil || !strings.Contains(described.Message, "deprecated by alice@example.com") {
		t.Errorf("describe = %+v, %v", described, err)
	}
	if again, err := c.Deprecate(ctx, in); err != nil || again.Changed || !again.Deprecated {
		t.Errorf("deprecated twice = %+v, %v", again, err)
	}

	whole, err := c.Deprecate(ctx, DeprecateInput{Name: "go", Source: "giantswarm/agent-toolchains", Confirm: true})
	if err != nil || !whole.Changed {
		t.Fatalf("whole = %+v, %v", whole, err)
	}
	if res, _ := c.List(as("grant"), ListOptions{Name: "go"}); len(res.Toolchains) != 1 || res.Toolchains[0].Source != "acme-tools" {
		t.Errorf("list = %+v, want only acme's go", res.Toolchains)
	}
	if _, err := c.Deprecate(ctx, DeprecateInput{Name: "go", Source: "giantswarm/agent-toolchains", Version: "v0.9.0", Confirm: true}); err == nil || !strings.Contains(err.Error(), "every version already") {
		t.Errorf("a version of a deprecated toolchain: %v", err)
	}

	for _, restore := range []DeprecateInput{
		{Name: "go", Source: "giantswarm/agent-toolchains", Restore: true},
		{Name: "go", Source: "giantswarm/agent-toolchains", Version: "v0.10.0", Restore: true},
	} {
		if res, err := c.Deprecate(ctx, restore); err != nil || !res.Changed || res.Deprecated {
			t.Errorf("restore %+v = %+v, %v", restore, res, err)
		}
	}
	if got := offered(); got.Version != "v0.10.0" || len(got.Versions) != 2 || len(got.Published) != 2 {
		t.Errorf("restored = %+v", got)
	}
}

func TestDeprecateNeedsPushOrAnOwner(t *testing.T) {
	c := newCatalog(t, platform)
	in := DeprecateInput{Name: "helm", Confirm: true}
	if _, err := c.Deprecate(as("grant"), in); err == nil || !strings.Contains(err.Error(), "only a person who can push to acme/tools") {
		t.Errorf("deprecated without push: %v", err)
	}
	c.Sources.Owners = source.Owners{Emails: []string{"alice@example.com"}}
	if res, err := c.Deprecate(as("grant"), in); err != nil || !res.Changed {
		t.Errorf("an owner = %+v, %v", res, err)
	}
	if _, err := c.Deprecate(as("grant"), DeprecateInput{Name: "helm", Version: "v9.9.9"}); err == nil || !strings.Contains(err.Error(), "no published version v9.9.9") {
		t.Errorf("an unpublished version: %v", err)
	}
}

func TestDeprecateActsOnlyOnTheDeprecationItRecords(t *testing.T) {
	c := newCatalog(t, platform)
	// A record under the name of acme/tools' helm that records another
	// repository's toolchain.
	if err := c.Sources.Client.Create(context.Background(), &v1alpha1.ToolchainDeprecation{
		ObjectMeta: metav1.ObjectMeta{Name: deprecationName("acme/tools", "helm", ""), Namespace: ns},
		Spec:       v1alpha1.ToolchainDeprecationSpec{Repository: "other/repo", Toolchain: "helm", DeprecatedBy: "mallory"},
	}); err != nil {
		t.Fatal(err)
	}
	c.Sources.Owners = source.Owners{Emails: []string{"alice@example.com"}}
	for _, in := range []DeprecateInput{{Name: "helm", Restore: true}, {Name: "helm", Confirm: true}} {
		if _, err := c.Deprecate(as("grant"), in); err == nil || !strings.Contains(err.Error(), "records helm all of other/repo") {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

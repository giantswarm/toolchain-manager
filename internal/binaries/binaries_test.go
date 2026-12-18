package binaries

import (
	"context"
	"testing"

	"github.com/giantswarm/toolchain-manager/internal/github"
)

func TestResolveRefuses(t *testing.T) {
	r := Resolver{Releases: &github.Client{API: "https://api.github.invalid"}}
	for name, req := range map[string]Request{
		"a path in the repository":  {Name: "x", Repository: "owner/../../user", Version: "v1", Asset: "x"},
		"a path in the version":     {Name: "x", Repository: "owner/repo", Version: "v1/../../x", Asset: "x"},
		"a plain-HTTP URL":          {Name: "x", URL: "http://example.com/x", Version: "1.0"},
		"a command name with a /":   {Name: "../x", URL: "https://example.com/x", Version: "1.0"},
		"both a repository and URL": {Name: "x", Repository: "owner/repo", URL: "https://example.com/x", Version: "v1", Asset: "x"},
	} {
		if _, err := r.Resolve(context.Background(), req); err == nil {
			t.Errorf("%s: resolved", name)
		}
	}
}

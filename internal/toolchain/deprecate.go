package toolchain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/providers"

	"github.com/giantswarm/toolchain-manager/api/v1alpha1"
	"github.com/giantswarm/toolchain-manager/internal/github"
	"github.com/giantswarm/toolchain-manager/internal/source"
)

// A deprecated toolchain, or a version of it, leaves the offered list: it is
// a ToolchainDeprecation in the manager's namespace. Its releases and images
// stay, so a Session that holds its digest keeps resuming on it; a new
// Session cannot name it, since agent-manager starts only what the list
// carries.

// DeprecateInput is deprecate_toolchain's input.
type DeprecateInput struct {
	Name string
	// Version is one version, vX.Y.Z; empty is the whole toolchain.
	Version string
	// Source names the source when two publish the toolchain.
	Source string
	Reason string
	// Confirm deprecates; without it the operation previews the change.
	Confirm bool
	// Restore takes the deprecation back.
	Restore bool
}

// DeprecateResult is deprecate_toolchain's answer.
type DeprecateResult struct {
	Toolchain  string `json:"toolchain,omitempty"`
	Version    string `json:"version,omitempty"`
	Repository string `json:"repository,omitempty"`
	// Deprecated says whether it is deprecated now.
	Deprecated bool `json:"deprecated"`
	// Changed says whether this call changed it.
	Changed bool `json:"changed"`
	Answer
}

// Deprecate deprecates the toolchain in.Name, or its version in.Version,
// when in.Confirm is set. Only a person who
// can push to its source, or an installation owner, deprecates it or takes
// the deprecation back.
func (c *Catalog) Deprecate(ctx context.Context, in DeprecateInput) (DeprecateResult, error) {
	user, ok := handler.UserInfoFromContext(ctx)
	if !ok || user == nil {
		return DeprecateResult{}, errors.New("no verified caller")
	}
	t, err := c.find(ctx, in.Name, in.Source)
	if err != nil {
		return DeprecateResult{}, err
	}
	version := normalizeVersion(in.Version)
	if version != "" {
		if _, ok := t.releases[version]; !ok {
			return DeprecateResult{}, fmt.Errorf("toolchain %s has no published version %s; it has %s", t.Name, version, strings.Join(t.versionNames(), ", "))
		}
	}
	res := DeprecateResult{Toolchain: t.Name, Version: version, Repository: t.Repository}
	what := t.Name
	if version != "" {
		what += " " + version
	}
	if version != "" && t.Deprecated != nil && !in.Restore {
		return DeprecateResult{}, fmt.Errorf("toolchain %s is deprecated with every version already, by %s", t.Name, t.Deprecated.By)
	}
	if err := c.mayDeprecate(ctx, user, t.Repository); err != nil {
		return DeprecateResult{}, err
	}
	key := client.ObjectKey{Namespace: c.Sources.Namespace, Name: deprecationName(t.Repository, t.Name, version)}
	var existing deprecation
	err = c.Sources.Client.Get(ctx, key, &existing.ToolchainDeprecation)
	if err != nil && !apierrors.IsNotFound(err) {
		return DeprecateResult{}, fmt.Errorf("read the deprecation of %s: %w", what, err)
	}
	found := err == nil
	if found && !existing.matches(t.Repository, t.Name, version) {
		return DeprecateResult{}, fmt.Errorf("deprecation %s records %s %s of %s, not %s of %s: an installation owner resolves it", key.Name,
			existing.Spec.Toolchain, orAll(existing.Spec.Version), existing.Spec.Repository, what, t.Repository)
	}

	if in.Restore {
		res.Deprecated = false
		if !found {
			res.Message = fmt.Sprintf("%s of %s is not deprecated", what, t.Repository)
			return res, nil
		}
		if err := c.Sources.Client.Delete(ctx, &existing.ToolchainDeprecation); err != nil && !apierrors.IsNotFound(err) {
			return DeprecateResult{}, fmt.Errorf("take back the deprecation of %s: %w", what, err)
		}
		res.Changed = true
		res.Message = fmt.Sprintf("%s of %s is offered again", what, t.Repository)
		return res, nil
	}
	if found {
		res.Deprecated = true
		res.Message = fmt.Sprintf("%s of %s is deprecated already, by %s", what, t.Repository, existing.Spec.DeprecatedBy)
		return res, nil
	}

	if !in.Confirm {
		res.Message = fmt.Sprintf("%s of %s is offered. Preview usage with the session manager before confirming deprecation.", what, t.Repository)
		return res, nil
	}
	dep := &v1alpha1.ToolchainDeprecation{
		ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace},
		Spec: v1alpha1.ToolchainDeprecationSpec{
			Repository: t.Repository, Toolchain: t.Name, Version: version,
			Reason: strings.TrimSpace(in.Reason), DeprecatedBy: source.CallerName(user),
		},
	}
	if err := c.Sources.Client.Create(ctx, dep); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			return DeprecateResult{}, fmt.Errorf("deprecate %s: %w", what, err)
		}
		if err := c.Sources.Client.Get(ctx, key, &existing.ToolchainDeprecation); err != nil {
			return DeprecateResult{}, fmt.Errorf("read concurrent deprecation of %s: %w", what, err)
		}
		if !existing.matches(t.Repository, t.Name, version) {
			return DeprecateResult{}, fmt.Errorf("deprecation %s records another toolchain or version", key.Name)
		}
		res.Deprecated = true
		res.Message = fmt.Sprintf("%s of %s is deprecated already, by %s", what, t.Repository, existing.Spec.DeprecatedBy)
		return res, nil
	}
	res.Deprecated, res.Changed = true, true
	res.Message = fmt.Sprintf("deprecated %s of %s for new sessions; existing sessions retain their image", what, t.Repository)
	return res, nil
}

// mayDeprecate allows an installation owner, and a person who can push to
// the source, as their App token shows.
func (c *Catalog) mayDeprecate(ctx context.Context, user *providers.UserInfo, repository string) error {
	if c.Sources.Owners.Owns(user) {
		return nil
	}
	token, err := c.Sources.Credentials.Token(ctx)
	if err != nil {
		return err
	}
	repo, err := c.GitHub.Repository(ctx, token, repository)
	switch {
	case errors.Is(err, github.ErrRefused):
		return c.Sources.Credentials.TokenRejected(ctx, token)
	case errors.Is(err, github.ErrNotFound):
		return fmt.Errorf("the toolchain-manager's GitHub App does not reach %s with your sign-in: it is not installed there, or you have no access", repository)
	case err != nil:
		return err
	case !repo.Writable():
		return fmt.Errorf("only a person who can push to %s, or an installation owner, deprecates its toolchains", repository)
	}
	return nil
}

// deprecationName is a deprecation's object name: one per toolchain of a
// repository, and per version.
func deprecationName(repository, name, version string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(repository)))
	return name + "-" + orAll(version) + "-" + hex.EncodeToString(sum[:16])
}

func orAll(version string) string {
	if version == "" {
		return "all"
	}
	return version
}

// deprecation is a ToolchainDeprecation the tools read back.
type deprecation struct{ v1alpha1.ToolchainDeprecation }

// matches reports whether it records the toolchain name of repository at
// version: an object name is a hash, so what it records decides.
func (d deprecation) matches(repository, name, version string) bool {
	return strings.EqualFold(d.Spec.Repository, repository) && d.Spec.Toolchain == name && d.Spec.Version == version
}

// deprecationSet is the installation's deprecations, by repository,
// toolchain and version ("" the whole toolchain).
type deprecationSet map[string]*Deprecated

func deprecationKey(repository, name, version string) string {
	return strings.ToLower(repository) + "/" + name + "@" + version
}

// deprecations reads the installation's deprecations.
func (c *Catalog) deprecations(ctx context.Context) (deprecationSet, error) {
	var list v1alpha1.ToolchainDeprecationList
	if err := c.Sources.Client.List(ctx, &list, client.InNamespace(c.Sources.Namespace)); err != nil {
		return nil, fmt.Errorf("list the deprecations: %w", err)
	}
	out := deprecationSet{}
	for _, d := range list.Items {
		at := d.CreationTimestamp.UTC()
		dep := &Deprecated{By: d.Spec.DeprecatedBy, Reason: d.Spec.Reason}
		if !at.IsZero() {
			dep.At = &at
		}
		out[deprecationKey(d.Spec.Repository, d.Spec.Toolchain, d.Spec.Version)] = dep
	}
	return out, nil
}

// mark marks t and its versions deprecated as the set has them.
func (s deprecationSet) mark(t Toolchain) Toolchain {
	t.Deprecated = s[deprecationKey(t.Repository, t.Name, "")]
	t.Published = slices.Clone(t.Published)
	for i := range t.Published {
		t.Published[i].Deprecated = s[deprecationKey(t.Repository, t.Name, t.Published[i].Version)]
	}
	return t
}

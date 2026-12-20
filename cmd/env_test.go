package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnvRenamedPrefersTheNewName(t *testing.T) {
	t.Setenv(updatesTokenEnv, "")
	t.Setenv("TOOLCHAIN_UPDATES_GITHUB_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	require.Empty(t, envRenamed(updatesTokenEnv, "TOOLCHAIN_UPDATES_GITHUB_TOKEN", "GITHUB_TOKEN"))

	t.Setenv("GITHUB_TOKEN", "oldest")
	require.Equal(t, "oldest", envRenamed(updatesTokenEnv, "TOOLCHAIN_UPDATES_GITHUB_TOKEN", "GITHUB_TOKEN"))
	t.Setenv("TOOLCHAIN_UPDATES_GITHUB_TOKEN", "old")
	require.Equal(t, "old", envRenamed(updatesTokenEnv, "TOOLCHAIN_UPDATES_GITHUB_TOKEN", "GITHUB_TOKEN"))
	t.Setenv(updatesTokenEnv, "new")
	require.Equal(t, "new", envRenamed(updatesTokenEnv, "TOOLCHAIN_UPDATES_GITHUB_TOKEN", "GITHUB_TOKEN"))
}

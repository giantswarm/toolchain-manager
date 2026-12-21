# The tools

Generated from the registered tools (`TOOLS_DOC_UPDATE=1 go test ./internal/api -run TestToolsDocIsCurrent`). Without OAuth only search_packages, add_packages, add_binary and init_source are served.

| Tool | Kind |
|---|---|
| `add_binary` | read-only |
| `add_packages` | read-only |
| `add_source` | write |
| `approve_source` | write |
| `create_toolchain` | write |
| `deprecate_toolchain` | write |
| `describe_toolchain` | read-only |
| `init_source` | read-only |
| `list_sources` | read-only |
| `list_toolchains` | read-only |
| `remove_source` | write, destructive |
| `search_packages` | read-only |
| `toolchain_build_status` | read-only |
| `update_toolchain` | write |

## `add_binary`

```text
Add a release binary or a download to a toolchain, pinned by version and SHA-256, and return its Dockerfile.

Writes to no repository. The binary is a GitHub release asset or an https URL, installed per architecture (amd64, arm64) as usr/local/bin/<binary> under the mount directory with a bin/ wrapper. An archive (.tar.gz, .tgz, .tar.xz, .zip) is unpacked and path, or the file named binary, installed. asset and url are templates of {version} (no leading v), {tag}, {arch} and {machine} (x86_64, aarch64). The checksum is the asset's digest, else the given one, else the download's.
```

```json
{
  "properties": {
    "asset": {
      "description": "With repository: the release asset's name, such as golangci-lint-{version}-linux-{arch}.tar.gz",
      "type": "string"
    },
    "binary": {
      "description": "Command name the binary installs as",
      "type": "string"
    },
    "branch": {
      "description": "Branch of the package source a new toolchain builds on; default the source's newest",
      "type": "string"
    },
    "dockerfile": {
      "description": "The toolchain's current Dockerfile, as add_packages or add_binary returned it; omit for a new toolchain",
      "type": "string"
    },
    "env": {
      "additionalProperties": {
        "type": "string"
      },
      "description": "Environment the wrapper sets; {prefix} is the mount directory",
      "properties": {},
      "type": "object"
    },
    "harnesses": {
      "description": "Harnesses the toolchain serves (kagent, claude, codex, omp); default the source's",
      "items": {
        "type": "string"
      },
      "type": "array"
    },
    "name": {
      "description": "Toolchain name ([a-z0-9-]), the directory toolchains/<name> and the mount directory /opt/kagent/tools/<name>; required for a new toolchain",
      "type": "string"
    },
    "path": {
      "description": "The binary's file within an archive",
      "type": "string"
    },
    "repository": {
      "description": "GitHub repository of the release, owner/name; or url",
      "type": "string"
    },
    "sha256": {
      "additionalProperties": {
        "type": "string"
      },
      "description": "Known SHA-256 checksums by architecture",
      "properties": {},
      "type": "object"
    },
    "source": {
      "description": "Package source, alpine; default alpine",
      "type": "string"
    },
    "url": {
      "description": "Download URL instead of a GitHub release (https)",
      "type": "string"
    },
    "version": {
      "description": "Release tag (v2.5.0) or, with url, the version the URL takes",
      "type": "string"
    },
    "versionCommand": {
      "description": "Version command, run by /bin/sh -c; default <binary> --version",
      "type": "string"
    }
  },
  "required": [
    "binary",
    "version"
  ],
  "type": "object"
}
```

## `add_packages`

```text
Add pinned packages from a package source to a toolchain and return its Dockerfile; writes to no repository.

Each package is pinned to its version on the toolchain's branch and installed with its dependencies under the mount directory, with a bin/ wrapper and a version command per tool. Pass dockerfile to change an existing toolchain, name for a new one. Without tools, each package declares the command of its own name, else every command it provides.
```

```json
{
  "properties": {
    "branch": {
      "description": "Branch of the package source a new toolchain builds on; default the source's newest",
      "type": "string"
    },
    "dockerfile": {
      "description": "The toolchain's current Dockerfile, as add_packages or add_binary returned it; omit for a new toolchain",
      "type": "string"
    },
    "harnesses": {
      "description": "Harnesses the toolchain serves (kagent, claude, codex, omp); default the source's",
      "items": {
        "type": "string"
      },
      "type": "array"
    },
    "name": {
      "description": "Toolchain name ([a-z0-9-]), the directory toolchains/<name> and the mount directory /opt/kagent/tools/<name>; required for a new toolchain",
      "type": "string"
    },
    "packages": {
      "description": "Packages, name or name=version (the branch's version; another is refused)",
      "items": {
        "type": "string"
      },
      "type": "array"
    },
    "source": {
      "description": "Package source, alpine; default alpine",
      "type": "string"
    },
    "tools": {
      "description": "Tools to declare instead of the packages' default ones",
      "items": {
        "properties": {
          "env": {
            "additionalProperties": {
              "type": "string"
            },
            "description": "Environment the wrapper sets; {prefix} is the mount directory",
            "type": "object"
          },
          "name": {
            "description": "Command name, its wrapper bin/<name>",
            "type": "string"
          },
          "path": {
            "description": "The command's file relative to the prefix; default: found in usr/local/bin, usr/bin, bin, usr/sbin or sbin",
            "type": "string"
          },
          "version": {
            "description": "Version command, run by /bin/sh -c",
            "type": "string"
          }
        },
        "required": [
          "name",
          "version"
        ],
        "type": "object"
      },
      "type": "array"
    }
  },
  "required": [
    "packages"
  ],
  "type": "object"
}
```

## `add_source`

```text
Add a GitHub repository as a toolchain source, as you; it waits for an owner's approval unless you are one.

The toolchain-manager's GitHub App must be installed on the repository, which grants it what it needs, and you must be able to push to it: status install_required names where the App is installed. The source's CI builds and publishes its toolchains to its registry with its own credentials. Its toolchains are offered once approve_source approved it.
```

```json
{
  "properties": {
    "registry": {
      "description": "Image repository prefix the source's toolchains publish under, <registry>/<name>, such as registry.example.com/team/toolchains",
      "type": "string"
    },
    "repository": {
      "description": "The repository, owner/name or its https://github.com/ URL",
      "type": "string"
    },
    "slackChannel": {
      "description": "The owning team's Slack channel: its ID (C0123ABCDE), which receives the outdated notices, or a name such as #team-toolchains, shown only",
      "type": "string"
    },
    "team": {
      "description": "The owning GitHub team's slug, such as team-toolchains",
      "type": "string"
    }
  },
  "required": [
    "repository",
    "registry",
    "slackChannel"
  ],
  "type": "object"
}
```

## `approve_source`

```text
Approve an added toolchain source, as an installation owner, so its toolchains are offered.

Its contract-checked toolchains are then offered with no further approval. Approving an approved source changes nothing.
```

```json
{
  "properties": {
    "etag": {
      "description": "The source's etag list_sources answered: refused when it changed since, or was removed and added again; read it again with list_sources",
      "type": "string"
    },
    "source": {
      "description": "The source's name or repository (owner/name), as list_sources shows it",
      "type": "string"
    }
  },
  "required": [
    "source"
  ],
  "type": "object"
}
```

## `create_toolchain`

```text
Open a pull request, as you, that adds a new toolchain to an offered source.

Writes to the source: its Dockerfile at toolchains/<name>/Dockerfile on a branch toolchain/<name>_<suffix>. Pass the Dockerfile add_packages or add_binary returned, or a hand-written one whose final stage labels io.giantswarm.toolchain.name with the name. The source's CI checks the toolchain contract, and the merge publishes <registry>/<name>:X.Y.Z and latest; toolchain_build_status follows it. A toolchain the source has, or one with an open pull request, is refused. Needs push access.
```

```json
{
  "properties": {
    "dockerfile": {
      "description": "The toolchain's Dockerfile, as add_packages or add_binary returned it, or hand-written",
      "type": "string"
    },
    "name": {
      "description": "The toolchain's name ([a-z0-9-]); default the name of a Dockerfile the manager wrote, required for a hand-written one",
      "type": "string"
    },
    "source": {
      "description": "The source to open it in: its name or repository (owner/name), as list_sources shows it; required when more than one is offered",
      "type": "string"
    }
  },
  "required": [
    "dockerfile"
  ],
  "type": "object"
}
```

## `deprecate_toolchain`

```text
Deprecate a published toolchain or one of its versions, as you, so new sessions no longer start it.

Writes to the installation. It leaves list_toolchains while its release and image stay, so a session that holds its digest keeps resuming on it. Without confirm the change is only previewed; check which sessions use it before confirming. restore takes a deprecation back. Needs push access to its source, or an installation owner.
```

```json
{
  "properties": {
    "confirm": {
      "description": "Deprecate it; without it, preview the change (default false)",
      "type": "boolean"
    },
    "name": {
      "description": "The toolchain's name, as list_toolchains shows it",
      "type": "string"
    },
    "reason": {
      "description": "Why, for the people whose agents name it",
      "type": "string"
    },
    "restore": {
      "description": "Take its deprecation back: it is offered again (default false)",
      "type": "boolean"
    },
    "source": {
      "description": "Only this source: its name or repository (owner/name), as list_sources shows it",
      "type": "string"
    },
    "version": {
      "description": "One published version, vX.Y.Z; default the whole toolchain with every version",
      "type": "string"
    }
  },
  "required": [
    "name"
  ],
  "type": "object"
}
```

## `describe_toolchain`

```text
Describe a published toolchain at one version: its image, Harnesses, tools, pins and egress.

Read-only. The newest version by default. Each tool comes with its version command, and the pinned packages and binaries and the egress its tools need as the version's Dockerfile labels the image, with whether the toolchain-manager wrote that Dockerfile (add_packages and add_binary change it) or it is hand-written.
```

```json
{
  "properties": {
    "name": {
      "description": "The toolchain's name, as list_toolchains shows it",
      "type": "string"
    },
    "source": {
      "description": "Only this source: its name or repository (owner/name), as list_sources shows it",
      "type": "string"
    },
    "version": {
      "description": "A published version, vX.Y.Z; default the newest (latest)",
      "type": "string"
    }
  },
  "required": [
    "name"
  ],
  "type": "object"
}
```

## `init_source`

```text
Render the files of a new toolchain source repository; writes to no repository.

README.md, the toolchain contract check as a required CI workflow on every pull request, the release workflow that checks, publishes (multi-arch, its version and latest) and tags each changed toolchain on a merge, renovate.json5 when renovate is true, and one example toolchain (jq) whose Dockerfile the manager wrote.
```

```json
{
  "properties": {
    "registry": {
      "description": "Image repository prefix the toolchains publish under, <registry>/<name>, such as registry.example.com/team/toolchains",
      "type": "string"
    },
    "renovate": {
      "description": "Write renovate.json5 (default false)",
      "type": "boolean"
    },
    "repository": {
      "description": "The source's repository, owner/name",
      "type": "string"
    }
  },
  "required": [
    "repository",
    "registry"
  ],
  "type": "object"
}
```

## `list_sources`

```text
List the installation's toolchain sources and whether their toolchains are offered.

Read-only. The sources the configuration names, approved by being named there, and those people added, each with its repository, the registry its toolchains publish under, its owning team's Slack channel, and who added and approved it.
```

```json
{
  "properties": {},
  "required": [],
  "type": "object"
}
```

## `list_toolchains`

```text
List the toolchains the installation offers, each with its published versions and images.

Read-only. Every toolchain an offered source (list_sources) published, which its CI does only once it keeps the toolchain contract, and nobody deprecated: its source, the newest offered version with its image <registry>/<name>:X.Y.Z, and under published every version, newest first, with its image, publication time and release link. A session starts a toolchain at a version listed here only. Sources your authorization does not reach are listed under unreachable.
```

```json
{
  "properties": {
    "deprecated": {
      "description": "List the deprecated toolchains and versions too, marked deprecated (default false)",
      "type": "boolean"
    },
    "name": {
      "description": "Only this toolchain",
      "type": "string"
    },
    "names": {
      "description": "Only these toolchains. Omit to list all names. Use either name or names.",
      "items": {
        "type": "string"
      },
      "type": "array"
    },
    "source": {
      "description": "Only this source: its name or repository (owner/name), as list_sources shows it",
      "type": "string"
    }
  },
  "required": [],
  "type": "object"
}
```

## `remove_source`

```text
Remove an added toolchain source, as the person who added it or an installation owner.

Its toolchains are no longer offered. Nothing in the repository or its registry changes. A source the installation's configuration names is removed there.
```

```json
{
  "properties": {
    "etag": {
      "description": "The source's etag list_sources answered: refused when it changed since, or was removed and added again; read it again with list_sources",
      "type": "string"
    },
    "source": {
      "description": "The source's name or repository (owner/name), as list_sources shows it",
      "type": "string"
    }
  },
  "required": [
    "source"
  ],
  "type": "object"
}
```

## `search_packages`

```text
Search a package source for packages by name, with their versions per branch and dependency closures.

Read-only. Matches carry their version on every branch the source offers, the exact name first. For a package named exactly as query, closures holds its dependency closure per branch: every package the install adds, with what pulled it in, and the shared libraries they need with their providers.
```

```json
{
  "properties": {
    "query": {
      "description": "Package name or part of it, such as helm",
      "type": "string"
    },
    "source": {
      "description": "Package source, alpine; default alpine",
      "type": "string"
    }
  },
  "required": [
    "query"
  ],
  "type": "object"
}
```

## `toolchain_build_status`

```text
Follow a toolchain's pull request from its checks to its published image.

Read-only. The newest pull request create_toolchain opened for the toolchain, or the one pull names, is queued, checking (its checks, the toolchain contract among them, run), checked (waits for its merge), building (merged, the release runs), published (with version, image and release), failed (with the failing job's log), unreleased (merged, no release) or closed. With wait it waits up to 25 seconds for the state to move.
```

```json
{
  "properties": {
    "name": {
      "description": "The toolchain's name",
      "type": "string"
    },
    "pull": {
      "description": "The pull request's number; default the newest create_toolchain opened for it",
      "type": "number"
    },
    "source": {
      "description": "The source: its name or repository (owner/name), as list_sources shows it; required when more than one is offered",
      "type": "string"
    },
    "wait": {
      "description": "Wait for the state to move, up to 25 seconds (default false)",
      "type": "boolean"
    }
  },
  "required": [
    "name"
  ],
  "type": "object"
}
```

## `update_toolchain`

```text
Open a pull request, as you, that re-pins a toolchain's outdated packages and binaries.

Writes to the source, on a branch toolchain-update/<name>_<suffix>: every outdated pin of its newest offered version, or those packages names, moves to its newest version, its tools, Harnesses and egress unchanged. Auto-merge is armed, so the source's required reviews and checks decide; the toolchain-manager never approves it. A hand-written toolchain, or one with an open update, is refused. Needs push access.
```

```json
{
  "properties": {
    "name": {
      "description": "The toolchain's name, as list_toolchains shows it",
      "type": "string"
    },
    "packages": {
      "description": "Only these outdated packages or binaries, by name; default every outdated one",
      "items": {
        "type": "string"
      },
      "type": "array"
    },
    "source": {
      "description": "Only this source: its name or repository (owner/name), as list_sources shows it",
      "type": "string"
    }
  },
  "required": [
    "name"
  ],
  "type": "object"
}
```

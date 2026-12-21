# Distribution and release verification

Use the [release archives](https://github.com/aytzey/showagent/releases) or the
shell installer for the published CLI. Confirm `showagent --version` and use the
README from that tag when reproducing a command. `main` may document work that
has not been released yet.

## Channel snapshot

Checked on 2026-12-21.

| Channel | Observed version | What to verify |
|---|---|---|
| GitHub latest / shell installer | v0.21.0 | All 17 release assets passed checksum and build provenance verification. The installer produced the same Linux amd64 binary as the release. [Release workflow](https://github.com/aytzey/showagent/actions/runs/50838278299) |
| `go install ...@latest` | v0.21.0 | The public Go module proxy resolves v0.21.0. The installed CLI reports `showagent v0.21.0`. |
| Homebrew tap | 0.21.0 | The formula uses the four verified archive checksums. Ubuntu and macOS installed and tested the formula. [Formula](https://github.com/aytzey/homebrew-tap/blob/main/Formula/showagent.rb) · [Install checks](https://github.com/aytzey/homebrew-tap/actions/runs/50839376964) |
| MCP bundles, MCP Registry and repository `server.json` | 0.21.0 | The registry lists this version as active and latest. All five bundle URLs and hashes match the release manifest. [Registry publication](https://github.com/aytzey/showagent/actions/runs/50839324455) |

Features differ between versions, so compare the feature a channel actually
advertises rather than requiring unrelated packages to have identical version
numbers:

- Starting with v0.21.0, [`showagent wrapped`](cli-reference.md#showagent-wrapped) turns
  a year of local sessions into a skyline with PNG and SVG downloads.
- Starting with v0.20.0, the picker loads [Codex sessions in batches](discovery.md#the-picker-fills-as-scans-finish),
  supports AngelX and keeps recent Claude Code projects grouped when a session returns home.
- Starting with v0.19.0, `showagent resume` and Enter in the picker can keep the
  same Claude Code session ID after a [previously approved organization switch](../README.md#resume-a-claude-code-session-after-changing-organizations).
- The three workspace views, the offline demo and the session list filters are available in v0.18.0.
- In-place history trimming (`D` in the picker) arrives with v0.17.0.
- `convert --open`, `transcript --markdown`, the picker's `c` key, and the MCP
  `preview_conversion` tool with the `max_turns` hand-off scope arrive with
  v0.16.0. A channel still serving 0.15.x does not have them.
- `branch`, `--before-user` on `branch` and `convert`, `messages --all`, the
  chooser's full user-message list with `/` search and `tab` leave-out, MCP
  `before_user`, and `get_user_messages` paging (`older_than`, `has_older`)
  also arrive with v0.16.0.
- The continuation chooser (`messages`, `--through-user`) needs v0.15.0 or newer.
- The v0.11.0 CLI does not have the `transcript` CLI command. Its MCP server
  already exposes `get_transcript`; missing a CLI subcommand does **not** mean
  the MCP transcript tool is absent.

A desktop bundle installs an MCP server for its host application; it does not
install the interactive CLI onto the user's PATH.

## What the release workflow builds

The tag workflow builds Linux and macOS `amd64`/`arm64` and experimental Windows
`amd64`. Each target has an archive, a standalone binary, and a `.mcpb` bundle.
Python 3.10+ is a release/test dependency only; the installed Go binary needs no
Python runtime. The MCPB ZIP contains the same binary bytes as the CLI archive,
a manifest, the license, and the README from the tagged source.

Bundles follow the [MCPB binary manifest specification](https://github.com/modelcontextprotocol/mcpb/blob/main/MANIFEST.md).
Their command is the bundled executable with `mcp`, not an executable looked up
on PATH. The manifest uses `win32` for Windows and records the supported OS.
Choose the filename matching your CPU architecture as well; MCPB v0.3's platform
field does not encode CPU selection. Linux bundle availability also does not
promise that a particular desktop host supports Linux.

From a repository checkout, after building the matching binary:

```sh
python3 scripts/release_artifacts.py pack \
  --tag vX.Y.Z --goos linux --goarch amd64 \
  --binary stage/showagent --dist dist
```

Replace `vX.Y.Z` with the actual numeric release tag. The script accepts only
stable `vMAJOR.MINOR.PATCH` tags, matching the release workflow. It never builds,
downloads, executes, or publishes a binary.

After all five targets' archives, standalone binaries and bundles are in `dist`:

```sh
python3 scripts/release_artifacts.py finalize --tag vX.Y.Z --dist dist
python3 scripts/release_artifacts.py verify --tag vX.Y.Z --dist dist
```

`finalize` rejects missing, unexpected, empty or inconsistent payloads before
generating `dist/server.json` and `dist/SHA256SUMS`. The registry manifest's
version and immutable release URLs come from the tag; its hashes come from the
actual bundles. `verify` checks the complete inventory, checksums, registry URLs
and package hashes, native entry points, executable permissions, and byte
equality between the archives, bundles and standalone binaries. It reads archive
members without extracting their paths. It is a release contract checker, not a
general-purpose MCPB or JSON Schema validator.

The workflow also runs the Linux/amd64 release binary's version check and the
isolated `scripts/verify-handoff.py` fixture smoke test. Payload equality checks
cover every packaged target; cross-compilation and archive checks are **not**
native runtime tests on macOS, ARM or Windows. The fixture smoke does not prove
an authenticated agent can continue the conversation; see
[compatibility evidence](compatibility.md).

## Publishing the other channels

`dist/server.json` is a release artifact for later registry publication. The
committed root `server.json` intentionally remains a snapshot of already
published bundles. Do not update it to future URLs or submit the new registry
manifest until the GitHub release and every referenced bundle are publicly
available and their hashes have been checked. The tag workflow does not publish
to the MCP Registry or update the Homebrew tap.

For the registry, dispatch `publish-mcp.yml` from `main` with the existing stable
release tag. This separate workflow downloads and verifies the entire published
artifact set, validates `server.json` with a pinned official publisher, then
uses GitHub OIDC to publish under this repository's namespace. It needs no
stored personal token and rejects draft or prerelease assets. A successful
GitHub release alone does not mean this registry step has run.

After the release exists, prepare the separate Homebrew formula change using
the four published `.tar.gz` URLs and their actual SHA256SUMS entries. Review and
test the formula in Homebrew before publishing it. Neither a successful local
packaging run nor editing a formula patch changes the installed public channel.

## Local checks

```sh
python3 -B -m unittest discover -s scripts -p test_release_artifacts.py
python3 scripts/verify-handoff.py --binary /absolute/path/to/showagent
```

The packaging tests use disposable fake binary bytes and synthetic documents;
they do not launch a coding agent or inspect user sessions. Meaningful failure
cases include absent platform files, differing bundle/archive binary bytes,
invalid tags, unexpected assets, changed checksums and a registry hash mismatch
even after the enclosing manifest is rechecksummed.

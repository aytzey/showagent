# Compatibility evidence

showagent implements adapters for Codex, Claude Code, Gemini CLI, Antigravity,
OpenCode, MiMoCode, jcode, and Pi. An implemented adapter is not a promise that every released
CLI version, platform, and transfer direction has passed a native-resume
test. This page distinguishes the checks we can report.

## What each check proves

| Check | What a pass establishes | What it does not establish |
|---|---|---|
| Source tests | The tested source behavior passes its automated fixtures | A real provider CLI accepted a converted session |
| Cross-compile | The source builds for that OS and architecture | The binary ran there or native resume worked |
| Synthetic conversion | Sample messages produce a new session file and can be rediscovered | The target CLI loaded or continued the conversation |
| Native load/resume | A specific target CLI version opens the converted session | A model used information from the earlier conversation |
| Model continuation | A target model uses a fact supplied only in the source conversation | Complete tool/runtime-state portability or compatibility with other versions |

## Recorded checks

### Finding and handing off a session, 2026-12-02

On Linux amd64, the filtered CLI list selected the intended Codex ID from
12 sample Codex, Claude Code, and Gemini sessions. Its conversion preview
reported the expected 11 transferable turns. With empty agent homes and no
agent executable on `PATH`, `showagent demo` wrote and read back the three
sample turns in Claude format and removed the temporary store.

In a separate native-reader check, **Codex CLI 0.172.0** opened the converted
Claude-format fixture through `app-server thread/read` with `includeTurns`
and returned three turns. To repeat that check with a local build:

```sh
python3 scripts/verify-handoff.py --binary ./showagent --codex "$(command -v codex)"
```

### OpenCode 2.x adapter, 2026-11-11

The `opencode-2.x` branch was checked on Linux amd64 with OpenCode **2.2.6**.
The adapter explicitly detects `opencode --version`: 0.x/1.x keep the existing
database CLI and export/import formats, while 2.x uses the global paginated API
through `opencode api` and `opencode session export/import`. MiMoCode keeps its
existing adapter. Unrecognized output or a major version above 2 fails closed.

The wire format was checked against the tagged OpenCode sources:
[CLI handlers](https://github.com/anomalyco/opencode/tree/v2.2.6/packages/cli/src/commands/handlers/session),
[session API](https://github.com/anomalyco/opencode/blob/v2.2.6/packages/protocol/src/groups/session.ts),
[message API](https://github.com/anomalyco/opencode/blob/v2.2.6/packages/protocol/src/groups/message.ts),
and [typed messages](https://github.com/anomalyco/opencode/blob/v2.2.6/packages/schema/src/session-message.ts).
Development guidance was reviewed in OpenCode's tagged
[AGENTS.md](https://github.com/anomalyco/opencode/blob/v2.2.6/AGENTS.md) and
[CONTRIBUTING.md](https://github.com/anomalyco/opencode/blob/v2.2.6/CONTRIBUTING.md),
alongside this repository's Go contribution rules and CI/release workflows.

| Check | Result | Scope |
|---|---|---|
| Existing local discovery | Passed | 15 top-level, unarchived sessions across four workspaces; only listing/transcript reads |
| Isolated native conversion | Passed | Fabricated Codex conversation imported into a separate OpenCode data/config/state/cache home, with its own service port |
| Native export and transcript | Passed | Three user/assistant messages, Unicode and indentation preserved; source fixture unchanged |
| Rediscovery and deletion | Passed | Imported fixture rediscovered by showagent and removed through OpenCode's session delete CLI |
| Version and malformed-data fixtures | Passed | Legacy and 2.x selection, unsupported versions, pagination, preview redaction, isolated preview failures, provider-wide errors and CLI/WAL cache invalidation |
| Preview reuse | Passed | WAL updates refetch only changed sessions; unrelated updates reuse all previews; CLI replacement invalidates reused previews |
| Relative native CLI path | Passed | Smoke accepts a relative OpenCode executable path and resolves it before changing directories |
| Model continuation and interactive resume | Not run | No model call; resume/delete argument shapes remain compatible with 2.2.6 |

Reproduce the native smoke with a real 2.x CLI and fabricated data only:

```sh
go build -o showagent ./cmd/showagent
python3 scripts/verify-opencode2.py --binary ./showagent
```

The smoke creates and stops its own managed service; it does not use the live
service's port or provider homes. These checks establish compatibility with the
tested CLI version, not every OpenCode 2.x release. The existing CI retains its
race/coverage, lint, vulnerability and cross-platform build jobs. Workflow triggers
remain unchanged. The first CI run exposed
GO-2026-6859 in the inherited Go 1.26.10 pin, so the minimum toolchain is now
Go 1.26.11, the patch already used for local verification.

### Local discovery candidate, 2026-11-09

The unreleased `fix/fast-session-discovery` branch was checked on Linux Mint
amd64 after incorporating the current main branch. These checks cover discovery
and picker behavior; they add no new provider-resume compatibility claim.

| Check | Result | Scope |
|---|---|---|
| Existing archive discovery | Passed | All 651 listed rows matched the original v0.14.2 binary's provider, ID, workspace, and first/latest previews, including duplicate rows |
| Local listing time | Measured | Original: 18.042 s; first scan with an empty application cache: 12.900 s; three warm scans: 0.441, 0.446, 0.494 s (median 0.446 s) |
| Exit during an unfinished database scan | Passed | An isolated terminal showed a ready provider while a fixture CLI and its child were still running; quit returned in 6 ms, both processes stopped, temporary output was removed, and the source fixture was unchanged |
| Cache invalidation | Passed | Same-length rewrites with restored modification times, atomic replacement, concurrent edits, database/WAL changes, corrupt envelopes, and deletion of cached previews |
| Picker continuity | Passed | Late providers retain search, selection, provider shortcuts, and pending actions; a rescan removes deleted rows |
| Linux source checks | Passed | Race/shuffled tests, coverage floors, vet, golangci-lint, govulncheck, workflow/shell checks, isolated handoff and demo checks |
| Five release targets | Built | Linux and macOS amd64/arm64, Windows amd64; cross-compilation does not establish native runtime behavior |
| macOS and Windows cache behavior | Not run locally | Targeted native CI jobs were added; their results remain a release check |

These are observations from one archive and host, not a portable speed claim.
The operating-system cache and original session stores were not reset between
runs. Two active Codex sessions advanced their timestamps during the comparison;
the identity, workspace, and preview comparison above excludes that changing
`updated` field. An empty application cache still requires the first full scan
of each provider; progress is delivered per provider, not per session file.

Reproduce the fixture checks without personal agent stores:

```sh
go test ./... -race -shuffle=on -covermode=atomic -coverprofile=coverage.out
go test ./internal/session -run '^$' -bench '^BenchmarkCachedDiscoveryLargeHistory$'
go build -o showagent ./cmd/showagent
python3 scripts/verify-handoff.py --binary ./showagent
SHOWAGENT_DEMO_BINARY="$PWD/showagent" python3 demo/test_demo.py -v
```

### Local Antigravity CLI build, 2026-10-16

On Linux, an unreleased showagent build from the `feat/antigravity` branch
was checked against Antigravity CLI (`agy`) **1.4.0**, signed in with a
consumer Google account. Sample conversations only; no project content.

| Check | Result | Scope |
|---|---|---|
| Discovery of `agy` conversations | Passed | Interactive and print-mode conversations listed with their workspace (read from `jetbox_summaries_proto.pb`), first/latest prompt and time; `<USER_REQUEST>` wrappers and injected metadata stripped from previews |
| Native resume | Passed | `agy --conversation <id> -p` reopened a listed conversation and recalled its earlier content |
| Antigravity → Claude Code model continuation | Passed | An `agy` conversation converted to Claude Code; `claude -p --resume` recalled the codeword that existed only in the `agy` conversation |
| Compound pass | Passed | `agy --conversation <id> --prompt-interactive <prompt>` reopened the conversation and submitted the prompt |
| Antigravity IDE conversations | Fixtures only | The local IDE data predates the transcript mirror; IDE rows are covered by source tests, not by a real IDE install |
| Converting into Antigravity | Withheld | See below |

Antigravity's step databases (`conversations/<id>.db`) and its SQLite summary
store were never opened. Delete stays with `agy`'s own `/resume` picker.

Converting *into* Antigravity was prototyped and withheld. `agy` can only
create a conversation by running a model turn (`agy -p`, here over stream-json
stdin). The prototype passed model-continuation checks from Claude Code and
Codex. In that turn, though, `write_to_file` ran without approval, even
for a path outside the workspace, when the handed-off text asked for it; only
shell commands were auto-denied. `--mode plan` did not prevent the write. A
deny-all `PreToolUse` hook or a tool-less custom agent did block every tool.
But the hook only loads from the workspace's `.agents/` directory, and the
conversation keeps the custom agent on every later resume. So neither is
usable without editing the user's project or leaving the conversation without
tools. showagent therefore offers Antigravity as a hand-off source until `agy`
provides an import path that does not need a model turn.

The same build also found that a symlinked `~/.claude/projects` (used on this
machine to share stores) had hidden every Claude Code session from discovery;
the walk now follows a symlinked store root.

### Local MiMoCode build, 2026-09-26

On Linux, the local showagent build discovered 34 sessions from MiMoCode 0.1.15.
A two-message synthetic Codex session was converted through `mimo import` and
read back through `mimo export`. `mimo run --session` without a model flag then
answered the source conversation's codeword, and its new assistant message
recorded `devpass/mimo-v2.6-pro`. The local session and source tests passed.
This check covers this direction and installed MiMoCode version.

### Local web-import build, 2026-09-08

These checks used the unreleased `feat/web-conversation-import` branch on
Windows 11. They describe the tested local build, not a published release.

| Source / operation | Check | Result | Scope |
|---|---|---|---|
| Labelled text file → Codex | Isolated native-session creation | Passed | Dry-run wrote nothing; two roles, Unicode and code indentation survived native rediscovery; identical retry was a verified no-op |
| Public ChatGPT share | Live parse and dry-run | Passed | Current React Router snapshot format; two visible user/assistant messages; no session write |
| Public Claude share | Live parse and dry-run | Passed | Current public snapshot JSON; 20 visible human/assistant messages; no session write |
| Text → existing Codex **0.153.4** session | Actual native context injection | Passed | Kept the exact session ID and original file prefix; identical retry wrote no records; the real app-server exchange was not instrumented for model-call observation |
| Updated Codex session → Codex **0.153.4** | Actual native reader | Passed | `thread/read(includeTurns: true)` still loaded the session; injected context was persisted but is not claimed as visible chat bubbles |
| Claude Code, Gemini CLI, OpenCode, jcode, Pi existing session | Context injection | Disabled | No verified same-ID, no-model native append contract is available in this build |

The link checks used already-public conversations and returned only message
counts in the recorded command output. Public page and snapshot schemas are not
documented as stable provider APIs, so fixture tests and fail-closed parsing do
not guarantee future page compatibility. No private URL, browser cookie,
credential, attachment, tool state, or model response was used.

The fake app-server contract test records every requested method and verifies
that import uses `thread/inject_items` without `turn/start`. The real Codex
harness verifies identity, file-prefix preservation, persistence, retry
idempotence, and native readability; it does not observe that method exchange.

### Published v0.11.3, 2026-09-07

The [release workflow](https://github.com/aytzey/showagent/actions/runs/34168549236)
passed Linux race/shuffled tests, built all five targets, and passed the Linux
amd64 binary's isolated handoff smoke. All 17 published files were downloaded
after publication and passed inventory, checksum, and archive/MCPB byte checks.

The published Windows amd64 executable's GitHub build attestation was verified.
That exact `showagent v0.11.3` binary passed all six isolated fixture checks on
Windows 11, and the actual Codex **0.153.4** reader returned three visible turns
from the converted Claude-format fixture. Its SHA256 is
`809d550a497da22712c63abd4229d9dd67bb85fa4a4e907613c6002a567777d5`.
No model call, real Claude CLI resume, or MCP desktop-host installation was
performed. These checks preserve the distinctions in the table above.

[Homebrew CI](https://github.com/aytzey/homebrew-tap/actions/runs/34168872534)
also installed the published formula on Linux and macOS, passed its test, and
reported `showagent v0.11.3` from both hosts. This is native CLI installation
evidence, not an agent-resume check.

### Local growth-readiness build, 2026-09-07

These checks used the unreleased Windows amd64 build
`showagent growth-review-6d841e3`, based on commit `6d841e3` with the growth
readiness changes. They do not describe an already published release.

| Direction / surface | Check | Result | Scope |
|---|---|---|---|
| CLI discovery and transcript | Isolated binary smoke | Passed | Empty discovery, fabricated session, secret redaction, historical-data warning |
| Codex → Claude | Synthetic conversion | Passed | Dry-run changes no files; five user/assistant messages, Unicode and code formatting preserved |
| Claude → Codex | Synthetic return trip | Passed | Same transferable messages rediscovered; original fixture hash unchanged |
| Codex → Pi | Scoped conversion | Passed | `--scope last:2` and bounded transcript return the selected messages |
| Claude-format fixture → Codex **0.153.4** | Actual native reader | Passed | `app-server thread/read` with `includeTurns: true` returned three visible turns containing a unique decision from earlier history |
| Codex → real Claude CLI | Native loading | Not run | Claude CLI was unavailable in the isolated environment |
| Either direction | Model continuation | Not run | No model call or account credentials were used |
| Codex writer | Focused Go regression | Passed | Display events and model messages retain ordered text, including scoped/consecutive roles |
| Full Go suite on Windows | Baseline suite | Failed | Existing POSIX permissions, HOME and executable-stub assumptions fail on Windows; this is not a green full-suite claim |

The native check found a compatibility defect: response messages alone did
not populate Codex's visible history. Converted sessions now also contain the
matching user/assistant display events, without importing tool or task state.
The event contract was checked against the
[Codex 0.153.3 history builder](https://github.com/openai/codex/blob/rust-v0.153.3/codex-rs/app-server-protocol/src/protocol/thread_history.rs);
the actual passing binary check used **Codex 0.153.4**. This is a native reader
check of synthetic conversation data, not a real-source-CLI or model-resume test.

### Earlier installed binary, 2026-09-06

The earlier synthetic checks below used an installed
**showagent v0.11.0 Windows amd64 binary**, not a build of the current source.
All provider roots, including Pi's session root, were redirected to fabricated
fixtures; no real agent CLI, user session, or model call was used.

| Artifact / direction | Check | Result | Scope |
|---|---|---|---|
| v0.11.0 / Windows amd64 | Empty `list --json` | Passed | Exit 0 and an empty array |
| v0.11.0 / sample Codex session | Discovery and preview | Passed | Fixture discovered; password-like preview value redacted |
| v0.11.0 / Codex → Claude | `convert --dry-run` | Passed | Five transferable turns reported; no session copy written |
| v0.11.0 / Codex → Claude | Synthetic conversion | Passed | New file written and rediscovered; original SHA256 unchanged |
| v0.11.0 / Codex → Pi | Synthetic conversion | Passed | New file written and rediscovered; resume recipe printed |
| v0.11.0 / Windows amd64 | Standalone `transcript` command | Unsupported | Exit 2; this build does not contain that command |
| v0.11.0 / Codex → Claude or Pi | Native load and model continuation | Not run | No real target CLI was launched |

The fixture workspace included spaces and an apostrophe. This is evidence for
the listed sample case, not a platform-wide compatibility certification.
Installation channel versions and available commands are documented in
[distribution details](distribution.md).

The CI run for source commit
[`6d841e3abf3721e28ffdcb70bfd952be8e2cfb3c`](https://github.com/aytzey/showagent/commit/6d841e3abf3721e28ffdcb70bfd952be8e2cfb3c)
[passed](https://github.com/aytzey/showagent/actions/runs/34042175666).
That run used Ubuntu for automated tests and cross-compiled the published
targets. It does not certify later changes or native provider compatibility
on Linux, macOS, or Windows. Windows remains **experimental**.

## The README demo

The [README GIF](demo.gif) was recorded on Linux with VHS 0.11.0 in
[this run](https://github.com/aytzey/showagent/actions/runs/43853987766).
It uses fabricated sessions and the real showagent binary for the continuation
chooser, preview, and conversion. The target CLI is an explicitly labeled stub
with no model response. The 23-second, 1200×700 GIF is about 950 KB. It is an
illustration, not evidence that a real model loaded or continued an imported
conversation. See the [recording instructions](../demo/README.md).

## Recording a native check

The reusable smoke harness requires Python 3.10+, creates its own temporary stores and strips inherited
credentials, executable paths, and provider overrides. It never calls a model:

```sh
go build -o showagent ./cmd/showagent
python3 scripts/verify-handoff.py --binary ./showagent --report handoff-result.json
# Optional: use an absolute path to an actual Codex executable for its local reader.
python3 scripts/verify-handoff.py --binary ./showagent --codex /absolute/path/to/codex
```

On Windows use the built `.exe` paths. The optional reader's version and result
are recorded separately from synthetic conversion. Keep generated reports local;
they are evidence for the tested build, not a compatibility certification.

Record the showagent commit/version, OS/architecture, source and target CLI
versions, date, direction, command, and outcome separately for each check.
Keep `passed`, `failed`, `skipped`, and `not run` distinct.

1. Create an owned temporary workspace and isolate every provider home/session
   root, including both Pi overrides and any project-local session settings.
   Disable showagent's startup update check. Do not point discovery or cleanup
   at personal agent stores.
2. Create a synthetic conversation through the source CLI. Include a unique
   decision value that is safe to publish. Record the source file's hash.
3. Preview and convert that explicit source session. Check the carried message
   count, new session ID, and unchanged original hash.
4. Open the new session with the real target CLI. Record this as a native-load
   check separately from a model call.
5. To test continuation, ask the target for the earlier decision value without
   supplying it again. Capture the actual response and exact provider version.
6. Clean up only files under the resolved, owned temporary roots. Report a
   missing CLI, unavailable isolated sign-in, or model limit as such; do not
   substitute a scripted response.

The existing [`scripts/e2e-real.sh`](../scripts/e2e-real.sh) predates this
isolation requirement: it creates and deletes test sessions in real provider
stores. Do not run it as an isolated check without adapting its storage and
cleanup boundaries. Its presence is not a recorded test result.

## Conversion boundaries

Conversion carries extracted user and assistant messages within the selected
scope, preserving their text formatting. Tool calls/results, permission and
approval state, provider attachments, encrypted reasoning, and other runtime
metadata are not transferred. Both agents use the existing workspace; files
and git history are not copied or restored. See the
[handoff guide](handoff-guide.md) for the complete preview/write/resume flow.

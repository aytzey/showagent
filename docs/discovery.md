# Discovery and caching

showagent reads each agent's own session store. This page describes how the
picker fills, what is cached, and how to reset it.

## Workspace views

Press `v` to cycle views. The picker opens in **Folders** each time.

| View | When to use it | What you see |
|---|---|---|
| Folders | Return to the directory where you were working | The folder name comes first. Beside it, a short parent path distinguishes folders with the same name. The most recently active folder appears first. |
| Tree | Follow the structure of a project | A folder's own sessions, then its child folders. Counts include descendants. The shared leading path appears once. |
| Repos | Catch up on work spread across a repository | One group per Git checkout, ordered by recent activity. `./` marks the root and `↳ apps/api` identifies a session started in a subfolder. |

![Folders view showing two api folders distinguished by shop/services and studio/services](workspace-folders.png)

Select a folder header to see its path in the detail panel.

![Tree view showing checkout sessions under shop, apps, api and payments](workspace-tree.png)

In Tree, press `←` on a session to select its folder. On an open folder,
`←` folds it. On a folded folder, `←` selects its parent. Press `→` to
expand a folder or move to its first entry. In every view, `space` or
`enter` toggles a selected group. On a session, `enter` resumes it.

![Repository view showing the shop root and relative paths, with the nested postage repository in its own group](workspace-repos.png)

Repos uses the nearest local Git checkout. Nested repositories, submodules,
and linked worktrees have their own headers. Workspaces outside a detected
checkout keep their folder header. Press `r` after moving or creating a
repository to refresh the grouping.

Search with `/` across workspaces, including folded branches. Clear the
search with `esc` to reveal the selected result in the current view.
Changing views keeps the selected session. Each view remembers its folds
until you close the picker.

## The picker fills as scans finish

Codex sessions appear in batches, starting with recent rollout directories.
You can open a session while older files and native revisions are still
loading. Search covers the rows already on screen and updates as more arrive.
The CLI and MCP return the complete sorted results after the scan.

Other agents appear as their scans finish. Press `r` to rescan in place.
The picker keeps your selection, search, and filters.

When a Claude Code session returns to your home directory, the picker checks
the last MiB for a recorded change from the project directory. It can group
the session under that project while keeping Claude's original launch path.

A missing or malformed session preview is skipped while healthy sessions
remain visible. Leaving the picker cancels unfinished read-only database scans
and cleans up their temporary output.

## What is cached

| Agent | Cache behavior |
|---|---|
| Codex, Claude Code, AngelX | Session summaries are cached by file identity, change time, size, and modification time. |
| OpenCode, MiMoCode | Listings refresh when the agent's database or its write-ahead log changes. |
| OpenCode 2.x | Unchanged sessions reuse their cached previews after a database update. |

Private metadata caches redact common secret patterns and live in the OS cache
directory under `showagent/discovery-v3` (`~/.cache/showagent/discovery-v3` on
Linux). Deleting this directory is safe: the next scan rebuilds it. Deleting a
session in the picker also removes its cached preview.

## OpenCode versions

OpenCode's installed version selects the adapter:

- **Before 2.x:** showagent reads sessions through OpenCode's database CLI.
- **2.x:** showagent uses OpenCode's global paginated API and its native
  session import and export commands. API reads may start OpenCode's managed
  background service.
- **Unknown versions** are skipped during discovery and produce an error for
  transcript or conversion operations.

Both paths run through your own `opencode` CLI; showagent never writes into
the database directly. The [compatibility record](compatibility.md) lists the
OpenCode versions that have been checked.

## When a session is missing

If one agent is missing from an otherwise populated list, run
`showagent list --provider opencode` (or substitute your agent). It scans
that agent and, if the plain list is empty, shows its configured storage
location and environment override. Remove any workspace or query filters
before checking the store.

Run `showagent list`. With no sessions found, it prints exactly which
directories were scanned and which environment variables override them. The
[supported agents table](../README.md#supported-agents) lists every store and
its override.

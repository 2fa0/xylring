<p align="center">
  <img src="cmd/xylring-main/resources/logo.png" alt="Xylring icon" width="96" height="96" />
</p>
<h1 align="center">Xylring</h1>
<h3 align="center">Lightweight Git cockpit for AI-assisted coding.</h3>
<p align="center">
  Inspect commit graphs, AI model/agent provenance, code reviews, cross-repo boards, and lingering worktrees—without opening a heavy IDE.
</p>
<p align="center">
  <a href="https://2fa0.github.io/xylring/en/">Website</a> •
  <a href="#why-xylring">Why Xylring</a> •
  <a href="#key-features">Features</a> •
  <a href="#screenshots">Screenshots</a> •
  <a href="#installation">Installation</a> •
  <a href="#cli-usage">CLI Usage</a> •
  <a href="#roadmap">Roadmap</a> •
  <a href="./README.md">简体中文</a>
</p>
<p align="center">
  <a href="https://github.com/2fa0/xylring/releases/latest"><img src="https://img.shields.io/github/v/release/2fa0/xylring?style=flat-square&label=Release" alt="Release" /></a>
  <img src="https://img.shields.io/badge/Go-1.27.3+-00ADD8.svg?style=flat-square&logo=go" alt="Go Version" />
  <img src="https://img.shields.io/badge/Platform-macOS%20%7C%20Windows-brightgreen.svg?style=flat-square" alt="Platforms" />
  <a href="https://github.com/2fa0/xylring/actions/workflows/test.yml"><img src="https://img.shields.io/github/actions/workflow/status/2fa0/xylring/test.yml?style=flat-square" alt="Tests" /></a>
  <img src="https://img.shields.io/badge/License-Apache%202.0-blue.svg?style=flat-square" alt="License" />
</p>
<p align="center">
  <img src="docs/images/showcase-en.png" alt="Xylring showcase — lightweight native Git cockpit for AI-assisted coding" width="850" />
</p>

---

## Why Xylring?

Xylring started from a very specific workflow: building Snapover without writing a single line of code by hand.

When AI models and coding agents are writing the code across multiple parallel projects, you don't always want to open an IDE just to answer basic questions:

- How much progress has actually been made?
- How many files did that last commit touch?
- Which AI model and agent authored each commit?
- Which branch am I on across my parallel repos, and how many `git worktree`s did I forget to delete?

The visual inspiration came from VS Code's Git Graph—great for reading history, but VS Code's memory footprint is far too heavy just to check Git state. Zed keeps memory well under control, but its built-in Git Graph felt rough and hard to use.

So Xylring was stitched together as a lightweight, Go-native desktop companion—named after the growth rings of a tree, recording every code change and AI collaboration step at a glance.

---

## Key Features

### Track AI Collaboration

- **My Coding Rings**: Explore a year of commits across open local repositories (with cross-repo annual summary). Each concentric ring represents a month, colored by origin; select a month for active days, line counts, and agent/model breakdowns, or click a commit to jump back to the graph.
- **AI Commit Attribution**: Show commit provenance from `AI-Agent`, `AI-Model`, and recognized tool signatures. Commits without attribution appear as unknown.
- **Change-Scaled Commit Graph**: Node sizes scale with the files and lines touched, paired with smooth Bezier lanes so big refactors stand out from small fixes at a glance.
- **Cross-Project Board**: Organize tasks from multiple repositories across To Do, In Progress, In Review, On Hold, and Done statuses with drag-and-drop, priorities, due dates, multi-repo commit links, and note timelines—synced with `xylring board` in the terminal.

### Review & Navigation

- **Timeline & Review Modes**: On wide windows, the right-side inspector docks beside the graph. Click a file or press `⌘⇧E` / `Ctrl+Shift+E` to enter Review Mode, where a single-file reader unifies Diff, Source, and line Blame with hunk/line staging and discard.
- **Single-Key Review & Quick Navigation**: Navigate Review Mode with single-key shortcuts (`j`/`k`, `n`/`p`, `d`/`b`/`s`/`v`/`r`/`u`), an unread-only filter, breadcrumbs, back/forward history (`⌘[` / `⌘]`), and quick toggle (`Ctrl+Tab`).
- **Inline Merge Conflict Resolution**: Conflicted files are pinned in a dedicated group with per-hunk and batch decisions, special conflict decision cards, and an operation progress banner.
- **Arbitrary Diffs & Rich Previews**: Compare any two commits, branches, or tags (two-dot snapshot or three-dot `...` merge-base diff), read syntax-highlighted full files, preview Markdown, and compare images side by side.
- **Omni-Search & Command Palette**: Jump with the command palette (`⌘K` / `Ctrl+K`), quick open (`⌘P` / `Ctrl+P` with `path:line`), repository content search (`⌘⇧F` / `Ctrl+Shift+F`), and history filter prefixes (`code:`, `author:`, `path:`).

### Native, Lightweight & Safe

- **Worktree Awareness & Safety Guards**: Surface active and undeleted `git worktree`s in real time. Working-tree discards are undoable, and branch switches guard uncommitted changes.
- **Local Docker Container Repositories**: Pick a running Linux container on this machine and enter a path inside it to browse history, compare diffs, stage, and commit using the container's own Git, identity, and hooks.
- **Native Cross-Platform & CLI Integration**: Built with Go and MyGo for macOS and Windows with dark, light, and high-contrast themes. Open any repo from the terminal with `xylring .`, and configure your preferred external terminal and CLI Agent in Settings.
- **Local Repository Workflows**: Local operations invoke the system Git installation; fetch, pull, and push communicate with your configured Git remotes.

---

## Screenshots

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/screenshot_viewtree_main.png" alt="Xylring commit graph, provenance column, and docked right inspector" />
      <br /><sub>Commit graph, dedicated provenance column, and docked inspector</sub>
    </td>
    <td width="50%">
      <img src="docs/images/screenshot_my_xylring.png" alt="Xylring My coding rings with agent and model breakdown" />
      <br /><sub>My coding rings and agent / model breakdown</sub>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="docs/images/screenshot_diffview_diff.png" alt="Xylring Review mode side-by-side diff" />
      <br /><sub>Review mode · Side-by-side diff</sub>
    </td>
    <td width="50%">
      <img src="docs/images/screenshot_diffview_blame.png" alt="Xylring Review mode full-file line blame" />
      <br /><sub>Review mode · Full-file line blame</sub>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="docs/images/screenshot_task_dashboard.png" alt="Xylring cross-project task board" />
      <br /><sub>Cross-project board (expandable On Hold and Done sections)</sub>
    </td>
    <td width="50%">
      <img src="docs/images/screenshot_sourcecode_markdown_preview.png" alt="Xylring Source view Markdown preview" />
      <br /><sub>Source view · Markdown preview</sub>
    </td>
  </tr>
</table>

<details>
  <summary>More screenshots (6)</summary>
  <table>
    <tr>
      <td width="50%">
        <img src="docs/images/screenshot_darkside.png" alt="Xylring dark mode main interface with docked inspector" />
        <br /><sub>Dark mode · Commit graph and docked inspector</sub>
      </td>
      <td width="50%">
        <img src="docs/images/screenshot_main.png" alt="Xylring main timeline view with date, author, and hash columns" />
        <br /><sub>Main timeline view · Date, author, and hash columns</sub>
      </td>
    </tr>
    <tr>
      <td width="50%">
        <img src="docs/images/screenshot_diffview_filehistory.png" alt="Xylring Review mode single-file history and diff" />
        <br /><sub>Review mode · Single-file history and diff</sub>
      </td>
      <td width="50%">
        <img src="docs/images/screenshot_viewtree_filehistory.png" alt="Xylring timeline single-file history list" />
        <br /><sub>Timeline · Single-file history list</sub>
      </td>
    </tr>
    <tr>
      <td width="50%">
        <img src="docs/images/screenshot_sourcecode.png" alt="Xylring Source view with syntax highlighting" />
        <br /><sub>Source view · Syntax-highlighted code</sub>
      </td>
      <td width="50%">
        <img src="docs/images/screenshot_sourcecode_image_preview.png" alt="Xylring Source view image preview" />
        <br /><sub>Source view · Image preview</sub>
      </td>
    </tr>
  </table>
</details>

---

## Installation

### macOS

Requires macOS 13 or later.

Download the `.dmg` matching your architecture from the [latest Release](https://github.com/2fa0/xylring/releases/latest):

- **Apple Silicon (M1/M2/M3/M4)**: `xylring-<version>-arm64.dmg`
- **Intel x86_64**: `xylring-<version>-amd64.dmg`

Or grab the `.app.tar.gz` archive if you prefer to place the app yourself. Open the disk image and drag **Xylring** into your `Applications` folder.

> [!NOTE]
> **First launch on macOS**: if a build is distributed without Apple notarization, right-click (or Control-click) `Xylring.app` in Finder and choose **Open** the first time. Or run:
> ```sh
> xattr -cr /Applications/Xylring.app
> ```

Once installed, Xylring checks for new versions itself and offers to update in its own window. Versions up to 0.8.2 have no updater yet, so install a build with it once by hand.

### Windows

Download the `.exe` installer or the standalone `.zip` archive from the [latest Release](https://github.com/2fa0/xylring/releases/latest):

- **Installer**: run `xylring-setup-<version>-amd64.exe` (installs to your user directory, no admin rights required).
- **Portable**: extract `xylring-<version>-windows-x64.zip` and run `Xylring.exe`.

### Build from Source

Requirements: **Go 1.27.3+**, system **Git**, and the platform build dependencies for the MyGo v1.0.0-beta native desktop runtime.

```sh
# Clone the repository, then run from its root
# Run directly
go run ./cmd/xylring-main /path/to/your/repo

# Or build a native macOS .app
cd cmd/xylring-main
go tool mygo build -skip-dmg -skip-notarize
```

---

## CLI Usage

Open the current directory in Xylring, just like `code .`:

```sh
xylring .
```

Open a specific repository path, or several at once:

```sh
xylring /path/to/repository
xylring repoA repoB

# Just focus the running Xylring window
xylring
```

The board also works from the terminal, so an agent can file tasks and their commits as it works:

```sh
xylring board list
xylring board add "Fix the login timeout" --priority high --due 2026-11-30
xylring board link <ID> <COMMIT_HASH>
xylring board note <ID> "Traced it to the token refresh path"
```

The app and the command share one `board.json`. After upgrading the app, upgrade the `xylring` command on the same machine: an older command rewrites that file whole and drops fields it does not know, such as the pinned state. When both versions are in use, check the board again from the new command before relying on it.

### Install CLI Helper in PATH

- **From the GUI menu**: `File` → `Install 'xylring' Command Line Tool in PATH...`
- **From the terminal**:
  ```sh
  xylring install-cli
  ```

---

## Container repositories (first version)

"Open Container Repository…" on the home screen (or File → Open Container Repository…) lists running Linux containers from the local Docker daemon and asks for a path inside the container, such as `/workspace/api`. Working and mount directories are suggested automatically, with Git repository detection. The repository may live on the container filesystem or a mounted volume; the host does not need to read that directory.

After a rebuild, offline tabs can switch to a running container with the same name on the same connection once the original repository path is verified, keeping the commit draft. Unconfirmed writes require recovery first; drafts in an already open replacement tab are never overwritten.

- **Available**: history, search and filters, file history, commit details, any two-version comparison, text/image preview, stage/unstage one or all files, discard file changes, switch existing branches, regular commits, and entering a container terminal. Ring status is read from existing stamps and hooks; hooks already inside the container run normally.
- **Not available yet**: branch create/delete, tags, amend, reset/stash/merge/rebase/cherry-pick, fetch/pull/push, opening files in an external editor, board associations, opening from the CLI, editing container Git configuration, writing hooks or stamps, linked worktrees / bare repos / submodules as standalone repositories, remote Docker and Windows containers.
- Only the local Docker daemon (Unix socket) is supported; macOS is the first verified platform. Container names are display-only; identities always use the full container ID.
- Container file reads require `sh`, `env`, `stat`, `head`, `base64`, `tr`, `readlink`, and `/proc` file descriptors. Missing tools are never installed automatically.

---

## Roadmap

- [x] High-performance commit graph with cubic Bezier lanes
- [x] Commit node sizing by change volume & inline AI provenance display
- [x] Omni-search across messages, authors, files, refs, and SHAs
- [x] Hunk-level stage/unstage, whole-file discard, hunk discard, and line-level stage/unstage (review dialog)
- [x] Dual-point and triple-point (`...`) commit comparisons
- [x] Single-key review shortcuts (`j`/`k`, `n`/`p`, `d`/`b`/`s`/`v`/`r`/`u`), unread-only filter, external terminal & CLI Agent settings
- [x] Syntax-highlighted full-file viewer, Markdown preview, and image diffing
- [x] CLI `xylring .` terminal integration & macOS/Windows support
- [x] Cross-project board synced with `xylring board`
- [x] Local Docker container repositories (browse, stage, commit)
- [x] Command palette (`⌘K` / `Ctrl+K`), quick file open (`⌘P` / `Ctrl+P` with `path:line`), repository content search (`⌘⇧F` / `Ctrl+Shift+F`), and shortcut cheatsheet
- [x] Read-only Reflog browsing with recovery branch creation, Review Mode (unified Diff / Source / Blame single-file reader, `⌘[`/`⌘]` navigation history, `Ctrl+Tab` quick toggle, repository tree `⌘⇧E` / `Ctrl+Shift+E`)
- [x] Review inbox, worktree overview (overlapping file detection & offline isolation), inline merge conflict resolution in Review Mode (block-by-block/batch actions, special conflict decision cards, and operation progress banner), and commit squash with backup refs
- [x] Undoable discards, branch-switch guard, cross-repo annual report, and docked/floating right inspector
- [ ] Interactive Rebase UI (Reorder, Drop)
- [ ] Linux desktop support (X11 / Wayland)
- [ ] Custom themes (Solarized, Nord, Catppuccin)
- [ ] Vim-style keyboard navigation

---

## Privacy and local data

Xylring stores diagnostic logs under `~/Library/Application Support/Xylring/logs/`
on macOS and `%AppData%\Xylring\logs\` on Windows. The normal log
(`xylring.log`) and crash log (`crash.log`) can contain local repository paths,
operation errors, and crash details. They rotate at approximately 1 MiB and are
cleaned under a seven-day retention policy; active files or cleanup failures may
remain longer. macOS may also create its own diagnostic reports.

The application stores recent repository paths and session state locally,
including unsent commit-message drafts, in `recent.json` and `session.json`
under the same `Xylring` configuration directory. Xylring does not implement
automatic telemetry or log uploads. Explicit remote Git operations use the
system Git configuration and communicate with the configured remote. Review
logs and session files before sharing them.

---

## Reporting security vulnerabilities

Please report potential vulnerabilities privately, following the
[security policy](SECURITY.md), rather than opening a public issue.

---

## Feedback

Bugs, feature ideas and pull requests are welcome in the
[issue tracker](https://github.com/2fa0/xylring/issues). See
[CONTRIBUTING.md](CONTRIBUTING.md) for how to build and test a change.

---

## Thanks

Xylring's interface is built with [MyGo](https://github.com/egoist/mygo), a
native Go desktop UI toolkit that keeps the app small and fast without shipping
a browser engine. Thanks to [@egoist](https://github.com/egoist) and every MyGo
contributor—the commit graph, diff viewer, and menus all sit on top of it.

---

## License

Xylring is released under the [Apache License 2.0](LICENSE).

In short: you may use, copy, modify and distribute this software, for commercial
or non-commercial purposes, and you may distribute modified versions, as long as
you keep the copyright and license notices, state which files you changed, and
include a copy of the [LICENSE](LICENSE) and the [NOTICE](NOTICE) file. The
license also grants an express patent license from contributors. The software is
provided "as is", without warranty of any kind.

Third-party components retain their own licenses; see the
[third-party notices](cmd/xylring-main/resources/THIRD_PARTY_NOTICES.txt).

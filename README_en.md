<p align="center">
  <img src="cmd/xylring-main/resources/logo.png" alt="Xylring icon" width="96" height="96" />
</p>
<h1 align="center">Xylring</h1>
<h3 align="center">Lightweight Git cockpit for AI-assisted coding.</h3>
<p align="center">
  Track AI commit volume, model/agent provenance, cross-repo boards, and lingering worktrees—without opening a heavy IDE.
</p>
<p align="center">
  <a href="https://2fa0.github.io/xylring/en/">Website</a> •
  <a href="#-why-xylring">Why Xylring</a> •
  <a href="#-key-features">Features</a> •
  <a href="#-installation">Installation</a> •
  <a href="#-cli-usage">CLI Usage</a> •
  <a href="#-roadmap">Roadmap</a> •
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

## 🔍 Why Xylring?

Xylring started from a very specific workflow: building Snapover without writing a single line of code by hand.

When AI models and coding agents are writing the code across multiple parallel projects, you don't always want to open an IDE just to answer basic questions:

- How much progress has actually been made?
- How many files did that last commit touch?
- Which AI model and agent authored each commit?
- Which branch am I on across my parallel repos, and how many `git worktree`s did I forget to delete?

The visual inspiration came from VS Code's Git Graph—great for reading history, but VS Code's memory footprint is far too heavy just to check Git state. Zed keeps memory well under control, but its built-in Git Graph felt rough and hard to use.

So Xylring was stitched together as a lightweight, Go-native desktop companion—named after the growth rings of a tree, recording every code change and AI collaboration step at a glance.

---

## ✨ Key Features

- 🗂️ **Cross-Project Board for AI Work**: Track tasks from many repositories in To do, In progress, Review, and Done columns. Drag cards between columns, set priority and due dates, link commits from several repos, and keep a timeline of notes—the same board is readable and writable from the terminal with `xylring board`.
- 📊 **Commit Nodes Scaled by Change Volume**: The more files and lines a commit touches, the larger its node appears on the graph. One glance at the tree tells big refactors apart from small fixes.
- 🌳 **My coding rings** shows a year of commits across open local repositories (with cross-repo annual summary). Each ring represents a month, with colors for commit origins. Select a month to explore activity, line counts, agents and models. Select a commit to jump to the graph.
- 🤖 **Commit attribution** uses `AI-Agent`, `AI-Model` and recognized tool signatures. Commits without attribution appear as unknown.
- 🌿 **Lingering Worktree Awareness**: Keep track of active and undeleted `git worktree`s when running parallel agent tasks, so temporary workspaces never pile up unnoticed.
- 🧭 **Multi-Project Orientation Without an IDE**: Stay oriented across parallel repositories and branches with direct Go-native repository access and smooth custom Bezier commit graph rendering.
- ✂️ **Timeline & Review Modes**: Timeline mode keeps focus on the commit graph and floating inspector; opening a file or pressing `⌘⇧E` / `Ctrl+Shift+E` switches to Review mode, where a single-file reader unifies Diff, Source, and line Blame with breadcrumb navigation, back/forward history (`⌘[` / `⌘]`), quick toggle (`Ctrl+Tab`), and hunk/line staging and discard. Working-tree discards are undoable, and branch switches guard uncommitted changes.
- ⚡ **Omni-Search & CLI Helper**: Filter history by commit message, author, changed files, ref names, or commit hash (including `code:`, `author:`, and `path:` prefixes), and jump straight into any repo from the terminal with `xylring .`.
- 🖼️ **Full-File Source View & Image Diff**: Read full-file snapshots with syntax highlighting and compare images side by side.
- ⚖️ **Arbitrary Snapshots & Merge-Base Comparison**: Compare any two commits, branches, or tags—two-dot snapshot diffing or three-dot (`...`) fork-point diffing.
- 🛡️ **Local Repository Workflows**: Local operations use the system Git installation. Fetch, pull, and push communicate with the configured Git remote.
- 🐳 **Open repositories inside containers**: pick a running Linux container on this machine and enter the path inside it. History, diffs, staging and commits work as with a local repository, using the container's Git, identity and hooks.
- 🎨 **Native Cross-Platform UI**: Runs natively on macOS and Windows with dark, light, and high-contrast themes.

---

## 🚀 Installation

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

Requirements: **Go 1.27.3+**, system **Git**, and the platform build dependencies for the MyGo 1.0 native desktop runtime.

```sh
# Clone the repository, then run from its root
# Run directly
go run ./cmd/xylring-main /path/to/your/repo

# Or build a native macOS .app
cd cmd/xylring-main
go tool mygo build -skip-dmg -skip-notarize
```

---

## 💻 CLI Usage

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

---

## 🐳 Container repositories (first version)

"Open Container Repository…" on the home screen (or File → Open Container Repository…) lists running Linux containers from the local Docker daemon and asks for a path inside the container, such as `/workspace/api`. Working and mount directories are suggested automatically, with Git repository detection. The repository may live on the container filesystem or a mounted volume; the host does not need to read that directory.

After a rebuild, offline tabs can switch to a running container with the same name on the same connection once the original repository path is verified, keeping the commit draft. Unconfirmed writes require recovery first; drafts in an already open replacement tab are never overwritten.

- **Available**: history, search and filters, file history, commit details, any two-version comparison, text/image preview, stage/unstage one or all files, discard file changes, switch existing branches, regular commits, and entering a container terminal. Ring status is read from existing stamps and hooks; hooks already inside the container run normally.
- **Not available yet**: branch create/delete, tags, amend, reset/stash/merge/rebase/cherry-pick, fetch/pull/push, opening files in an external editor, board associations, opening from the CLI, editing container Git configuration, writing hooks or stamps, linked worktrees / bare repos / submodules as standalone repositories, remote Docker and Windows containers.
- Only the local Docker daemon (Unix socket) is supported; macOS is the first verified platform. Container names are display-only; identities always use the full container ID.
- Container file reads require `sh`, `env`, `stat`, `head`, `base64`, `tr`, `readlink`, and `/proc` file descriptors. Missing tools are never installed automatically.

### Install CLI Helper in PATH

- **From the GUI menu**: `File` → `Install 'xylring' Command Line Tool in PATH...`
- **From the terminal**:
  ```sh
  xylring install-cli
  ```

---

## 🗺️ Roadmap

- [x] High-performance commit graph with cubic Bezier lanes
- [x] Commit node sizing by change volume & inline AI provenance display
- [x] Omni-search across messages, authors, files, refs, and SHAs
- [x] Hunk-level stage/unstage, whole-file discard, hunk discard, and line-level stage/unstage (review dialog)
- [x] Dual-point and triple-point (`...`) commit comparisons
- [x] Syntax-highlighted full-file viewer and image diffing
- [x] CLI `xylring .` terminal integration & macOS/Windows support
- [x] Local Docker container repositories (browse, stage, commit)
- [x] Command palette (`⌘K` / `Ctrl+K`), quick file open (`⌘P` / `Ctrl+P` with `path:line`), repository content search (`⌘⇧F` / `Ctrl+Shift+F`), and shortcut cheatsheet
- [x] Read-only Reflog browsing with recovery branch creation, Review Mode (unified Diff / Source / Blame single-file reader, `⌘[`/`⌘]` navigation history, `Ctrl+Tab` quick toggle, repository tree `⌘⇧E` / `Ctrl+Shift+E`)
- [x] Review inbox, worktree overview (overlapping file detection & offline isolation), inline merge conflict resolution in Review Mode (block-by-block/batch actions, special conflict decision cards, and operation progress banner), and commit squash with backup refs
- [x] Undoable discards, branch-switch guard, cross-repo annual report, and floating details pane
- [ ] Interactive Rebase UI (Reorder, Drop)
- [ ] Linux desktop support (X11 / Wayland)
- [ ] Custom themes (Solarized, Nord, Catppuccin)
- [ ] Vim-style keyboard navigation

---

## 🔒 Privacy and local data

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

## 🛡️ Reporting security vulnerabilities

Please report potential vulnerabilities privately, following the
[security policy](SECURITY.md), rather than opening a public issue.

---

## 🤝 Feedback

Bugs, feature ideas and pull requests are welcome in the
[issue tracker](https://github.com/2fa0/xylring/issues). See
[CONTRIBUTING.md](CONTRIBUTING.md) for how to build and test a change.

---

## 🙏 Thanks

Xylring's interface is built with [MyGo](https://github.com/egoist/mygo), a
native Go desktop UI toolkit that keeps the app small and fast without shipping
a browser engine. Thanks to [@egoist](https://github.com/egoist) and every MyGo
contributor—the commit graph, diff viewer, and menus all sit on top of it.

---

## 📄 License

Xylring is released under the [Apache License 2.0](LICENSE).

In short: you may use, copy, modify and distribute this software, for commercial
or non-commercial purposes, and you may distribute modified versions, as long as
you keep the copyright and license notices, state which files you changed, and
include a copy of the [LICENSE](LICENSE) and the [NOTICE](NOTICE) file. The
license also grants an express patent license from contributors. The software is
provided "as is", without warranty of any kind.

Third-party components retain their own licenses; see the
[third-party notices](cmd/xylring-main/resources/THIRD_PARTY_NOTICES.txt).

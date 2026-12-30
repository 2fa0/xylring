## 0.13.3 - 2026-12-30

### 更新内容

- 年轮工具栏恢复「导出脱敏卡片」图标按钮，有统计数据的年份可以直接打开预览、复制或保存 PNG。
- 修复年轮分享卡片的分布条：占比极小的分类不再被挤出裁剪区，各段改为按最小分段优先分配宽度。
- 修复导出保存的收尾状态：取消保存或写入失败后重新打开预览，旧回调不会清掉新预览的状态，也不再串写错误提示。
- 修复侧栏残留：关闭未打开的仓库或不活跃标签后，仓库列表立即刷新。
- 打包结束时只移除本次放进 `resources/<平台>/` 的 Mermaid 渲染器并还原原有同名文件，不再整目录删除。

### Changes

- Restore the "Export redacted card" icon button in the annual toolbar; a year with data opens the preview, copy, and save PNG directly.
- Fix the share card distribution bar so tiny categories are no longer pushed out of the clipped area; widths are allocated from the smallest segment first.
- Fix the save teardown: cancelling the save dialog or a failed write no longer clears the state of a preview opened afterwards, and no longer writes its error into the new preview.
- Fix stale sidebar entries: closing an unopened repository or an inactive tab refreshes the repository list immediately.
- The build script removes only the Mermaid renderer it staged under `resources/<platform>/` and restores the previous file, instead of deleting the whole directory.

## 0.13.2 - 2026-12-29

### 更新内容

- 界面刷新改为按依赖局部更新：侧栏仓库列表与颜色筛选、提交行与工作树徽章、文件列表与文件树、源码树脏标记、看板任务墙与选中任务抽屉、命令面板与快速打开都不再随无关状态重建整块内容；仓库摘要只在内容变化时发版，侧栏滚动到新仓库立即补一次摘要刷新。
- 修复命令日志面板在命令结束后停在「进行中」的问题，现在原位刷新。
- 修复审阅布局不随窗口宽度变化的问题：宽屏缩到断点以下时隐藏文件栏，重新放大后恢复。
- 修复工作区刷新在审阅模式下清空阅读器与选中项、重新发起 diff 的问题。
- 年度统计展开或收起分布时只重建对应卡片，不再重建整页。
- 官网补齐 SEO 元数据与结构化数据。

### Changes

- Refresh the UI by dependency instead of rebuilding whole blocks: the sidebar repository list and color filter, commit rows and worktree badges, the file list and file tree, source tree dirty markers, the board task wall and selected task drawer, and the command palette and quick open no longer rebuild on unrelated state. Repository summaries are versioned only when their content changes, and scrolling to a new repository in the sidebar triggers a summary refresh right away.
- Fix the command log panel staying on "in progress" after a command finished; it now refreshes in place.
- Fix the review layout not following window width: the file pane hides when a wide window drops below the breakpoint and comes back when it grows again.
- Fix workspace refresh clearing the reader and selection in review mode and re-requesting the diff.
- Expanding or collapsing a distribution in the annual report rebuilds only that card instead of the whole page.
- Complete the website SEO metadata and structured data.

## 0.13.1 - 2026-12-29

### 更新内容

- 新增审查模式与视图层级：时间线选中提交后先在右侧检视栏看详情，单击文件进入审查；Esc 退出当前层级，后退恢复上一个阅读位置。主区域宽度 ≥1100px 时检视栏停靠，提交表按剩余宽度重算列宽。
- 合并冲突可在审查模式内解决：冲突文件在工作区列表置顶为「冲突」分组，支持逐块决策、批量决策与特殊冲突决策卡；解决草稿纳入退出与关闭仓库守卫，操作进度以横幅呈现。
- 审查提速：新增 `j` `k`、`n` `p`、`d` `b` `s` `v` `r` `u` 单键快捷键与「仅看未读」筛选；暂存与取消暂存即时反馈并按索引串行执行；相邻文件按方向预取，支持跨视图行号映射、淡出高亮与深度追溯。
- 设置页新增「终端」分组：可选择外部终端（自动探测 Terminal、iTerm2、Ghostty、WezTerm、Kitty 等，也支持自定义路径）与 CLI Agent 路径，仓库右键菜单按所选终端或 Agent 打开；补齐 Codex、Kiro 编辑器预设，Windows 下终端以独立控制台启动。
- 界面收敛：顶栏视图切换、文件视图与源码子模式统一为同一种分段选择器；分支显示范围移入「筛选分支」菜单；折行、忽略空白与连接带收进「显示选项」菜单；侧栏入口与卡片改为无边框紧凑样式，关闭按钮仅在悬停或聚焦时出现。
- 修复拉取失败后工作区仍显示旧行的问题。
- 收敛磁盘写入失败路径与日志噪声：年轮缓存加锁合并写盘、内容无变化时跳过重写；会话保存失败按指数退避重试；Docker 名称缓存加防抖；看板过期锁只在持有者进程已退出时回收；崩溃日志写失败后按退避重开文件；文件日志对重复告警按 key 去重。

### Changes

- Add review mode and view hierarchy: selecting a commit shows its details in a right-hand inspector, and a single click on a file enters review. Esc leaves the current level while Back restores the previous reading position. The inspector docks when the main area is at least 1100px wide, and the commit table recalculates column widths from the remaining space.
- Resolve merge conflicts inside review mode: conflicted files are pinned as a "Conflicts" group in the working-tree list, with per-hunk decisions, bulk decisions, and special conflict cards. Resolution drafts are covered by the exit and close-repository guards, and progress is shown in a banner.
- Faster review: add `j` `k`, `n` `p`, `d` `b` `s` `v` `r` `u` single-key shortcuts and an unread-only filter; stage and unstage give immediate feedback and run serialized per index; adjacent files are prefetched directionally, with cross-view line mapping, fade highlight, and deep trace.
- Add a "Terminal" settings group: pick an external terminal (auto-detects Terminal, iTerm2, Ghostty, WezTerm, Kitty, and others, or a custom path) and a CLI Agent path, then open repositories from the context menu with the chosen terminal or agent. Add Codex and Kiro editor presets, and launch the terminal in its own console window on Windows.
- UI consolidation: the top-bar view switch, file view, and source sub-modes share one segmented control; the branch scope moved into the "Filter branches" menu; wrap, ignore-whitespace, and connector band moved into a "Display options" menu; sidebar entries and cards are borderless and compact, and the close button appears only on hover or focus.
- Fix stale working-tree rows after a failed pull.
- Consolidate disk-write failure paths and log noise: the provenance cache writes under a lock and skips unchanged content; session saves retry with exponential backoff; the Docker name cache is debounced; stale board locks are reclaimed only when the holder process has exited; the crash log reopens its file with backoff after a write failure; file logs deduplicate repeated warnings by key.

## 0.13.0 - 2026-12-28

### 更新内容

- 新增源码视图（`⌘⇧E` / `Ctrl+Shift+E`），支持文件树筛选、源码/行追溯/变更历史切换；原有行内 Blame 弹窗升级为整文件行追溯标签页，支持查找、忽略空白、追踪重命名与跳到提交。
- 丢弃改动支持撤销，切换分支前增加守卫确认；看板删备注不再二次确认，支持直接删除并撤销。
- 年度报告支持跨仓库汇总一年的提交与生长环渲染；审阅弹窗支持按行暂存、取消暂存与按块丢弃。
- 新增命令面板（`⌘K`）、快速打开（`⌘P`）、仓库内容搜索（`⌘⇧F`）、审阅收件箱、工作树总览、文本冲突逐块解决、连续提交合并（Squash）与 Reflog 只读浏览。
- 统一字号字重、焦点环与动效曲线（180ms EaseOut），提交详情栏改为浮层覆盖；修复从文件标签页切回提交历史时主区位移动画导致标签被侧栏遮挡的问题。
- 新增官网静态站与 GitHub Pages 部署工作流；macOS 发布构建优先使用本地自签证书（`XYLRING_SIGN_IDENTITY` → `Xylring Code Signing` → ad-hoc 回退）。

### Changes

- Add Source view (`⌘⇧E` / `Ctrl+Shift+E`) with file tree filtering and Source / Line Blame / History switching; replace the inline Blame popup with full-file line blame tabs supporting search, whitespace ignore, rename following, and commit jumps.
- Make working-tree discards undoable, add a branch-switch guard, and allow immediate board note deletion with undo.
- Add cross-repo annual commit aggregation with growth-ring rendering, and line-level stage/unstage plus hunk discard in the review dialog.
- Add command palette (`⌘K`), quick open (`⌘P`), repository content search (`⌘⇧F`), review inbox, worktree overview, in-app text conflict resolution, commit squash with backup refs, and read-only Reflog browsing.
- Unify typography, focus rings, and 180ms EaseOut motion, convert commit details to a floating overlay, and fix the workspace slide animation that covered file tabs when returning from a file tab to history.
- Add the static website and GitHub Pages deployment workflow; macOS release builds now prefer a local code-signing identity (`XYLRING_SIGN_IDENTITY` → `Xylring Code Signing` → ad-hoc fallback).

## 0.13.0-beta.1 - 2026-12-21

### 更新内容

- 运行时迁移到 MyGo v1.0.0-beta，界面改用新的 UI API。此版本单独走测试通道，与 0.12.x 稳定版分开下载和更新。
- 旧的 0.11 界面仍可通过 `scripts/build-mygo-preview.py` 在 beta 运行时下生成本地预览，用于对照。

### Changes

- Move to the MyGo v1.0.0-beta runtime and its new UI API. This version ships on a separate beta channel from the 0.12.x stable line.
- The 0.11 UI stays available through `scripts/build-mygo-preview.py`, which builds a local preview on the beta runtime for comparison.

## 0.12.2 - 2026-12-10

### 更新内容

- 提交表表头右键可自定义显示哪些列并记住选择，「恢复默认列」同时清除列宽与排序；修复拖动改宽后描述列被钉成固定像素宽、宽窗口右侧留白的问题，窄窗口也能启用年轮列。
- 差异审阅更顺手：进入差异视图后文件栏固定在右侧不再跳变，用 `[` `]` 在当前可见文件间切换并滚动到视野内，窄窗口自动收起侧栏；退出统一走「关闭详情」，回顶按钮移回提交列表右下角的悬浮胶囊。
- Windows 下设置页新增界面字体与等宽字体选项，并让窗口标题栏与原生菜单跟随应用外观主题；关闭主窗口时先确认一次，正在执行写操作时说明当前操作。
- 工作树路径解析在一次刷新内共用缓存，标签页与侧栏里重复出现的路径只查一次文件系统。

### Changes

- Right-click commit table headers to choose visible columns and keep the choice; "Reset default columns" now also clears widths and sorting. Fix the subject column being pinned to a fixed pixel width after resizing other columns, and allow the provenance column on narrow windows.
- Review diffs with the file pane fixed on the right, switch between visible files with `[` and `]`, and collapse the sidebar in narrow windows. Exit only through "Close details", and move the scroll-to-top button back to the floating pill at the bottom right of the commit list.
- Add interface and monospace font settings on Windows and sync the window title bar and native menu with the app appearance. Confirm before closing the main window from its close button, and describe the running write when one is in progress.
- Share worktree path resolution within one refresh so paths repeated in tabs and the sidebar hit the filesystem only once.

## 0.12.1 - 2026-12-04

### 更新内容

- 看板按状态排列任务，新增挂起状态。挂起区和已完成区展开后可拖动调整高度，双击分隔线恢复默认高度。宽窗口中两区并排，窄窗口中上下排列，各区可独立滚动。
- 修复看板切换和恢复时可能写入错误数据的问题。看板位置配置损坏时，可在应用内修复。
- 完善仓库颜色分组与筛选，加强关联工作树的身份校验、清理和会话恢复。
- 修复单文件历史窄栏布局以及切换父提交时的差异对比。

### Changes

- Group board tasks by status and add an On Hold status. Drag the divider to resize the expanded On Hold and Done sections, or double-click it to reset their height. The sections scroll independently and appear side by side in wide windows or stacked in narrow windows.
- Prevent unintended writes when switching or restoring boards. Repair damaged board location settings from within the app.
- Improve repository color grouping and filtering, and strengthen linked worktree identity checks, cleanup, and session restore.
- Fix the narrow layout in file history and diff comparisons when switching parents.

## 0.12.0 - 2026-12-03

### 更新内容

- 提交详情移到右侧检视栏，保留图谱上下文。打开文件时可展开差异审阅区，支持长行折行、改动块间切换、标记文件已读和复制行级审阅笔记。
- 恢复多个仓库时优先加载上次活动的仓库，其余仓库在切入时再读取历史。提交草稿和原来的审阅位置随会话恢复。
- 减少侧栏摘要、提交文件统计和 Git 设置的 Git 命令调用。大文件列表滚动时复用分组、筛选和已读计数，提交图谱也会复用已读出的增减行统计。

### Changes

- Move commit details to a right-side inspector so the graph stays in context. Expand file diffs for review with line wrapping, hunk navigation, viewed status, and copyable line notes.
- Restore the last active repository first and load other histories when selected. Session restore keeps commit drafts and the previous review position.
- Reduce Git calls for sidebar summaries, commit file statistics, and Git settings. Reuse grouping, filtering, and viewed counts when scrolling large file lists, and reuse cached graph line statistics.

## 0.11.3 - 2026-12-02

### 更新内容

- 全面精修界面与动效：提炼全局弹簧动效，升级顶栏胶囊、侧边栏层次与暖木年轮状态条、首页迎宾画布、提交表格语义徽章与哈希复制反馈，以及底部审阅工作台与平滑提交卡。
- 提交图谱「年轮」标识独立成列：当仓库存在年轮记录且窗口宽度充足时单独展示「年轮」列，避免与分支、标签及提交说明拥挤，并优化「哈希」列边距。
- 隔离远程获取（fetch）与本地状态刷新及本地写操作，优化看板瀑布流高度缓存与侧栏列表样式。
- 完成 `internal/app`、`internal/gitx`、`internal/uikit` 与 `internal/i18n` 内部包拆分，并将 `cmd/xylring-main` 收薄为纯入口。

### Changes

- Polish UI and motion across the app: extract shared spring motion, refine top-bar capsules, sidebar hierarchy with warm wood provenance status bar, welcome canvas, commit table semantic badges and hash copy feedback, and the bottom inspection workbench.
- Separate the commit graph provenance badge into a dedicated `Provenance` column when provenance records exist on standard widths, preventing crowding with branch/tag badges and commit subjects, and adjust `Hash` column margin.
- Isolate remote fetch from local status refresh and write operations, and optimize board masonry height caching and sidebar list styling.
- Complete internal package extraction (`internal/app`, `internal/gitx`, `internal/uikit`, `internal/i18n`) and slim `cmd/xylring-main` down to a thin entrypoint.

## 0.11.2 - 2026-11-27

### 更新内容

- 重构看板为并行 Agent 上下文墙：采用自适应多列瀑布流与状态聚焦胶囊，默认折叠已完成任务，支持任务置顶、按状态着色、卡片内勾选 Markdown 清单、最新提交跳图谱及一键复制 Agent 上下文。
- 看板新增快速新建任务、排序偏好持久化、外部更新提示与可见区虚拟化渲染，并修复并发勾选、归档范围、搜索与窄窗口工具栏适配等审计缺陷。
- 提交历史顶栏新增一键回顶按钮，回顶后保留列表焦点与当前选中项。
- 抽离 `internal/board`、`internal/i18n` 与 `internal/provenance` 子包并拆分大型 UI 文件，优化代码结构。

### Changes

- Redesign the board as a parallel Agent context wall with adaptive masonry columns, status focus pills, collapsed completed tasks, pinning, semantic status colors, inline Markdown checklist toggling, latest commit graph jump, and one-click Agent context copy.
- Add quick task creation, persisted board sort preferences, external update indicators, and visible-range masonry virtualization, while fixing concurrent checklist writes, archive scope, search state, and narrow toolbar layout.
- Add a scroll-to-top button to the commit history top bar while preserving list focus and selection.
- Extract `internal/board`, `internal/i18n`, and `internal/provenance` packages and split large UI files for cleaner structure.

## 0.11.1 - 2026-11-26

### 更新内容

- 重构设置界面：新增侧栏导航、项目设置页与内联提交引用支持。
- 修复仓库列表颜色筛选、排序及嵌套工作树归属，颜色标签与排序仅作用于顶层仓库分组。
- 增强工作树移除与失效记录清理的安全校验。
- 修复命令行启动时覆盖既有会话的问题，并支持配置目录增量迁移。
- 修复 Windows 外部编辑器启动及非工作区右键菜单文案。
- 完善发布产物校验与原子替换流程，更新 README 品牌名称与动态版本下载链接。

### Changes

- Refactor Settings with sidebar navigation, a project settings page, and inline commit reference support.
- Fix repository list color filtering, sorting, and nested worktree grouping so color tags and sorting apply only to top-level repository groups.
- Strengthen safety checks for worktree removal and stale record cleanup.
- Preserve existing sessions when launching from the CLI and support incremental config directory migration.
- Fix external editor launching on Windows and context menu labels outside workspaces.
- Improve release artifact verification and atomic replacement, and update README branding and dynamic download links.

## 0.11.0

### 更新内容

- 仓库可按颜色打标签、筛选和排序。
- 侧栏显示关联工作树，支持清理失效记录，以及在检查当前状态后移除工作树。
- 提交图谱增加独立引用列，保留折叠引用的操作入口，并改进并行分支的连线。
- 错误提示补充失败步骤和相关仓库，设置页新增项目主页入口。

### Changes

- Add repository color tags with filtering and sorting.
- Show linked worktrees in the sidebar and support stale record cleanup and worktree removal with safety checks.
- Add a dedicated refs column with actions for collapsed refs and improve parallel branch connections in the commit graph.
- Add failing steps and repository details to error messages and link to the project page from Settings.

## 0.10.0 - 2026-11-23

### 更新内容

- 新增 Windows WSL 仓库支持：可通过 `wsl.exe` 直接打开与运行 WSL 发行版中的 Git 仓库，支持 WSL 路径与 Linux 路径双向映射、UTF-16LE 输出解码以及通过文件管理器、终端和编辑器（VS Code / Cursor）打开 WSL 仓库。
- 优化 WSL 仓库扫描：默认定位 WSL 用户主目录，通过 WSL 内 `find -xdev` 快速发现仓库并跳过常见依赖/缓存目录与系统挂载点，同时对 `wsl.exe` / `find` 异常退出做准确分类与回退。
- 优化文件夹导入体验：打开非仓库目录时提供「初始化 Git 仓库」确认弹窗；打开包含多个 Git 仓库的目录时弹出列表供勾选导入（支持全选），取消后保持当前界面不变。
- 修复看板界面不显示全局告警横幅以及看板详情抽屉在 Windows 标题栏下顶部被遮挡的问题；当前未打开的仓库加载失败时，告警横幅也会在当前窗口正常提示。
- Git 失败日志与崩溃面包屑新增脱敏后的 stderr 摘要；新增 `build-dev.command` 用于快速构建开发测试包。
- 优化看板内存占用与写入效率：看板文件改为逐任务流式编码写入，加载时不再整份复制文件，离开看板时释放筛选后的列缓存。

### Changes

- Added Windows WSL repository support: open and run Git repositories inside WSL distributions via `wsl.exe`, with bidirectional UNC/Linux path mapping, UTF-16LE output decoding, and WSL integration for file manager, terminal, and editors (VS Code / Cursor).
- Improved WSL repository scanning: resolve the WSL user's home directory as the default root, discover repositories with `find -xdev` while pruning dependency/cache directories and root mount points, and classify `wsl.exe` / `find` failures cleanly.
- Improved folder import workflow: prompt to initialize a Git repository when opening a non-repository directory, and present a selectable repository list (with Select All) when opening a folder containing multiple repositories.
- Fixed the global alert banner not appearing on the board view and the board detail drawer overlapping custom Windows title bars; failed loads for repositories not yet in a tab now surface their banner properly.
- Added redacted stderr summaries to Git failure logs and crash breadcrumbs, and added `build-dev.command` for quick local dev builds.
- Reduced board memory footprint and write overhead: board persistence now streams tasks during encoding, loads without copying the whole file, and releases filtered column caches when leaving the board.

## 0.9.2 - 2026-11-19

### 更新内容

- 正在提交、推送、拉取、暂存或跑批量操作时，关窗口和 ⌘Q 会先问一句再退：可以留下等它跑完，也可以仍要退出；确认框里的操作名跟着实际进度变，操作跑完就改说「操作已完成。」
- 写操作记在应用级状态里而不是仓库标签上，关掉仓库不会停下已经发起的 Git，退出保护也不会跟着消失；只认真正改仓库或远端状态的调用，fetch、读历史、看 diff 这类能干净取消的不拦。
- 未提交改动只有一侧时不再显示分组标题，全部暂存 / 全部取消暂存移到文件列表行尾；是否分组只由仓库状态决定，筛选不会让标题和按钮跳位置，按钮提示写明作用于整个仓库。
- 取消暂存改用一条路径级 reset：还没有第一次提交的空仓库和有 HEAD 的仓库走同一条命令，后台不再读界面缓存的 HEAD，终端在别处切了分支也不会挑错命令。
- 分组标题不再抢键盘焦点，滚动时标题自己铺底色；行级笔记按「路径 + 侧」判断换行，同一文件两侧切换不再误清草稿；非重命名的行清掉旧路径，取消暂存不会去还原一个不存在的路径。
- 修掉一处数据竞争：读取仓库时后台线程复用了上一个回调正在读的变量。

### Changes

- Quitting with the window close button or ⌘Q now asks first when a commit, push, pull, staging or batch operation is running: stay and let it finish, or quit anyway. The dialog follows the actual progress and switches to "the operation has finished" once it completes.
- Running Git writes are tracked on the app rather than on the repository tab, so closing a repository does not drop the guard, and those writes keep going as before. Only calls that change the repository or a remote hold the window; fetch, history and diff reads, which cancel cleanly, do not.
- A worktree with changes on only one side no longer shows a group header, and Stage all / Unstage all move to the end of the file list row. Grouping now depends on the repository state alone, so filtering no longer moves the header or the buttons, and the button tooltip states that it covers the whole repository.
- Unstaging uses one path-level reset: a repository without its first commit and one with HEAD take the same command, the background no longer reads a cached HEAD from the UI, and switching branches in a terminal cannot pick the wrong command.
- Group headers no longer take keyboard focus and paint their own background while scrolling; line notes compare row identity (path and side) so switching between the two sides of one file keeps the draft; rows that are not renames drop their old path so unstaging cannot restore a path that no longer exists.
- Fixed a data race where reading a repository reused a variable the previous callback was still reading.

## 0.9.1 - 2026-11-18

### 更新内容

- 看板任务的编辑、拖拽、归档与删除改为按提交顺序在后台写入，操作不再等磁盘，界面也不再跟着卡一下。
- 看板列改为虚拟滚动，任务很多时滚动依然顺滑；关闭窗口前会先保存抽屉里还没提交的标题和描述。
- 提交列表首屏只统计可见条目的改动行数，仓库刚打开时更快出图；部分克隆的仓库跳过统计，不为了显示数字去联网。
- 仓库状态轮询跟着变化走：检测到改动后 2 秒复查，一直稳定时逐步退到 16 秒，后台更安静。
- 工作区文件指纹改为分块读取，大文件不再整份读进内存；文件标签页的暂存快照读取时校验长度，损坏的快照直接放弃，而不是显示错位内容。
- 图片预览先校验分辨率，超过约 840 万像素的图片直接提示超限，不再试着解码出几百 MB 的位图。
- 侧栏里其他仓库的跟踪摘要（领先 / 落后、上游分支）在窗口失焦后不再丢失。
- 升级到 mygo 0.10.0，并把 Metal 帧缓冲上限设为 2，图形内存占用更低。
- 中文名「木年轮」写进 README，README 改为中英双版并补上双语展示海报。

### Changes

- Board edits, drags, archive, and delete now write in the background in submission order, so actions no longer wait on disk or make the window stutter.
- Board columns use virtual scrolling and stay smooth with long task lists, and unsaved title and description drafts are saved before the window closes.
- The first page of history only counts changed lines for the visible rows, so a repository opens with a graph sooner; partial clones skip the count instead of fetching over the network just for a number.
- Repository polling follows activity: a detected change is rechecked after 2 seconds, and a stable repository backs off to 16 seconds.
- Worktree fingerprints read files in chunks, so large files are no longer loaded whole, and file-tab snapshots validate their length before use instead of showing garbled content.
- Image previews check resolution first and report anything above roughly 8.4 megapixels instead of trying to decode a bitmap hundreds of megabytes large.
- Tracking summaries for other repositories in the sidebar (ahead / behind, upstream branch) no longer disappear when the window loses focus.
- Upgrade to mygo 0.10.0 and cap the Metal drawable count at 2 for lower graphics memory use.
- Add the Chinese name 木年轮 to the README, ship English and Chinese READMEs, and include bilingual showcase posters.

## 0.9.0 - 2026-11-17

### 更新内容

- 新增跨项目 AI 协作看板：待办 / 进行中 / 待审阅 / 已完成四列主视图，卡片可跨列拖拽、圆形勾选完成，并在一行里显示所属项目、关联提交数、备注数与 Agent 来源。
- 看板顶栏并入项目筛选、搜索、已归档开关、Agent 规则与新建任务，看板不再单独占一行工具栏；支持 `Esc` 关闭与 `⌘F` 聚焦搜索。
- 任务支持优先级与截止日期（日历选择），详情以右侧浮层抽屉展示：文档式标题与描述、分段控件切换状态、`⌘↩` 直接提交备注。
- 任务可关联多仓库的多个提交，既能在看板里选仓库与近期提交，也能在提交图谱右键把提交挂到任务上，并支持跳转到其他仓库的提交。
- 备注按时间线排列，可拖拽排序、编辑和删除；抽屉里的草稿按任务暂存，切换任务、关闭抽屉或外部同步都不会丢掉正在输入的内容。
- 看板数据目录可以自定义，并提供自动备份快照、从快照恢复、JSON 导入导出（合并或替换、按需重映射仓库路径、支持试运行）。
- 删除任务、清空标题等破坏性操作改为先确认，说明关联提交与备注会一并删除。
- 新增 `xylring board` 命令行：`list`、`show`、`add`、`update`、`link`、`unlink`、`note`、`delete`、`export`、`import`、`backups`、`restore`、`snippet`，多端同时读写走同一套文件锁。
- 通用设置新增「看板」分组，可直接打开数据目录、切换目录、导出导入与恢复快照。
- 源码目录 `cmd/gitclient` 改名为 `cmd/xylring-main`，构建脚本、文档与测试路径同步更新。

### Changes

- Add a cross-project AI collaboration board with To do, In progress, Review, and Done columns. Cards drag between columns, complete from a round check, and show project, linked commits, notes, and agent source in one line.
- Fold the board's project filter, search, archived toggle, agent rules, and new-task action into the top toolbar, and support `Esc` to close and `⌘F` to focus search.
- Tasks take a priority and a due date picked from a calendar. Details open in a right-side floating drawer with document-style title and description, a segmented status control, and `⌘↩` to post a note.
- Link a task to several commits across repositories, either from the board's repository and recent-commit pickers or from the commit graph's context menu, and jump to a commit in another repository.
- Notes are a timeline that can be reordered by dragging, edited, and deleted. Drafts are kept per task, so switching tasks, closing the drawer, or an external sync no longer drops what you were typing.
- The board data directory is configurable, with automatic backup snapshots, restore from a snapshot, and JSON export/import (merge or replace, optional repository path remapping, dry run).
- Deleting a task and clearing a title now confirm first and spell out that linked commits and notes go with it.
- Add a `xylring board` command line with `list`, `show`, `add`, `update`, `link`, `unlink`, `note`, `delete`, `export`, `import`, `backups`, `restore`, and `snippet`, sharing one file lock across processes.
- Add a Board section to General settings for opening the data directory, switching it, exporting, importing, and restoring snapshots.
- Rename the source directory `cmd/gitclient` to `cmd/xylring-main`, updating build scripts, docs, and test paths.

## 0.8.5 - 2026-11-16

### 更新内容

- 通用设置新增「默认编辑器」：内置 VS Code、Cursor、Zed、Windsurf、Trae、Antigravity、Sublime Text、GoLand、IntelliJ IDEA 预设，也可以填自己的命令；对比文件、文件标签页、侧栏和首页的右键菜单都按这个设置打开文件或仓库目录。
- 年轮会自动识别 `AGENTS.md`、`CLAUDE.md` 和 Cursor 规则文件是否已写入、是否已过期，规则预览的写入与移除更直接；侧栏的状态控件改用状态点加简短文案，完整说明放进悬停提示。
- 设置里取值固定的 Git 配置项（拉取方式、快进策略等）改成单个下拉选择；没覆盖时显示「继承全局设置」，选过之后显示可读的选项名，而不是原始配置值。
- 历史范围筛选、全局搜索和比较按钮并入顶部标题栏，宽窗口下一行放下；新增顶栏分支按钮，可以切换本地分支、新建分支和复制分支名。
- 全局搜索的分支、标签、Agent 与模型建议改为固定顺序，空查询或刷新时不再跳动；建议弹窗限制了高度，超出可滚动。
- 侧栏长分支名不再把改动和同步状态（`*`、`↑n ↓n`）挤出视野，分支名自己截断，状态标记保持完整。
- 界面图标改为直接引用 lobe-mygo 的 Lucide 图标，仓库里不再藏 37 个 SVG 文件；mygo 升级到 v0.9.1。

### Changes

- Add a default editor in General settings with presets for VS Code, Cursor, Zed, Windsurf, Trae, Antigravity, Sublime Text, GoLand, and IntelliJ IDEA, plus a custom command; file comparisons, file tabs, and the row menus in the sidebar and start page open files and repository folders with it.
- Detect whether `AGENTS.md`, `CLAUDE.md`, and Cursor rule files are written and up to date, and make previewing, writing, and removing the rules more direct. The sidebar control now shows a status dot with a short label and keeps the details in a tooltip.
- Fixed-value Git settings such as pull mode and fast-forward policy become a single dropdown; uncovered values read “Inherit global setting” and covered ones show the option name instead of the raw config value.
- Move the history range filter, global search, and compare button into the title bar so they fit on one line in wide windows, and add a branch button that switches local branches, creates one, or copies its name.
- Keep branch, tag, agent, and model suggestions in a fixed order so they no longer jump on an empty query or refresh, and cap the suggestion popup height with scrolling.
- Stop long branch names in the sidebar from crowding out the change and sync markers (`*`, `↑n ↓n`); the name truncates and the markers stay whole.
- Reference Lucide icons from lobe-mygo instead of 37 SVGs checked into the repository, and upgrade mygo to v0.9.1.

## 0.8.4 - 2026-11-13

### 更新内容

- 源码开源，改为 Apache 2.0 许可：https://github.com/2fa0/xylring。
- 安装包和更新文件改在源码仓库的 Release 发布，后续版本从 `2fa0/xylring` 获取。
- 修好一批只在 Windows 上失败的测试，Windows 版现在有 CI 覆盖。

### Changes

- The source is public, under the Apache License 2.0: https://github.com/2fa0/xylring.
- Installers and update files are published from the source repository from now on.
- Fix the tests that failed only on Windows; the Windows build is now covered by CI.

### 升级说明 / Upgrading

- 0.8.3 的客户端仍在旧仓库检查更新，看不到这一版，需要手动下载安装一次；装好之后自动更新恢复正常。
- The updater in 0.8.3 still points at the old release repository, so install this version by hand once. Automatic updates work again afterwards.

## 0.8.3 - 2026-11-13

### 更新内容

- 新增自动更新：启动后不久检查一次，之后每天一次；发现新版本时弹出更新窗口，可以安装并重启，也可以稍后提醒或跳过这一版。
- 新增「检查更新…」菜单项，随时手动检查，窗口里显示这一版的发布说明。
- 设置 → 通用 新增「更新」：可以关掉自动检查，查看当前版本和上次检查时间。
- 从磁盘镜像里直接运行、或安装目录不可写时，设置页会说明不能自动更新，而不是给出按下去没反应的开关。
- 安装包改在 `xylring-release` 仓库发布。

### Changes

- Check for updates shortly after launch and once a day, then install the new version from the update window and restart.
- Add "Check for Updates…" to the menu, and an Updates section in Settings showing the current version and turning automatic checks off.
- Explain in Settings when the app cannot update itself, such as from the disk image or a folder it cannot write.
- Publish installers from the `xylring-release` repository.

### 升级说明 / Upgrading

- 0.8.2 及更早的版本没有更新器，需要手动安装这一版一次；从 0.8.3 起的版本之间可以自动更新。
- Versions up to 0.8.2 have no updater: install this release by hand once. Updates work from 0.8.3 on.

## 0.8.2 - 2026-11-11

### 更新内容

- 删除 `.git` 后明确显示“仓库不可用”，清除旧图谱与差异缓存，暂停仓库操作并保留提交说明草稿。
- 恢复 `.git` 或重新初始化后自动重新加载仓库，清除旧分支筛选；`git init` 不会恢复已删除的提交历史。
- 阻止已打开仓库的 Git 命令回退到父仓库，保留首次打开目录和终端子目录命令的仓库查找能力。
- 修复从右键菜单进入文件历史时崩溃、返回后丢失对比列表的问题。
- 将获取、拉取和推送整合到工具栏的同步菜单，并显示分支领先和落后数量。
- 兼容不同 Git 版本对失效关联工作区的错误提示，及时清除旧仓库状态。
- 修复 Windows 上仓库会话恢复、仓库替换检测及文件差异比较的问题。

### Changes

- Show an unavailable state when Git metadata disappears, discard stale history and diffs, and pause repository actions while preserving the commit message draft.
- Reload restored or reinitialized repositories and reset stale branch filters. Running `git init` does not recover deleted history.
- Prevent commands on opened repositories from falling back to a parent repository, while preserving initial directory discovery and CLI commands from subdirectories.
- Fix a crash when opening file history from a row context menu and the comparison lost after returning.
- Combine fetch, pull, and push in the toolbar sync menu, with ahead and behind counts.
- Recognize invalid linked worktrees across Git versions and clear stale repository state.
- Fix repository session restoration, replacement detection, and file comparisons on Windows.

### 安装包 / Packages

| Platform | Architecture | File |
| --- | --- | --- |
| macOS | Apple Silicon | `xylring-0.8.2-arm64.dmg` |
| macOS | Intel x86_64 | `xylring-0.8.2-amd64.dmg` |
| Windows 10 / 11 | x64 installer | `xylring-setup-0.8.2-amd64.exe` |
| Windows 10 / 11 | x64 portable | `xylring-0.8.2-windows-x64.zip` |

SHA-256 hashes are provided in `checksums.txt` alongside the packages.

Install Git before running Xylring. macOS builds are not notarized; Windows builds are not code signed.

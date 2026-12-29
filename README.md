<p align="center">
  <img src="cmd/xylring-main/resources/logo.png" alt="Xylring 图标" width="96" height="96" />
</p>
<h1 align="center">Xylring · 年轮</h1>
<h3 align="center">AI 编程时代的轻量原生 Git 驾驶舱。</h3>
<p align="center">
  不用打开重型 IDE，直接查看提交图谱、AI 模型/Agent 归属、审查差异、跨项目看板与未清理的 Worktree。
</p>
<p align="center">
  <a href="https://2fa0.github.io/xylring/">官网</a> •
  <a href="#为什么做-xylring">设计初衷</a> •
  <a href="#核心特性">核心特性</a> •
  <a href="#界面预览">界面预览</a> •
  <a href="#安装方式">安装方式</a> •
  <a href="#命令行用法">命令行用法</a> •
  <a href="#路线图">路线图</a> •
  <a href="./README_en.md">English</a>
</p>
<p align="center">
  <a href="https://github.com/2fa0/xylring/releases/latest"><img src="https://img.shields.io/github/v/release/2fa0/xylring?style=flat-square&label=Release" alt="Release" /></a>
  <img src="https://img.shields.io/badge/Go-1.27.3+-00ADD8.svg?style=flat-square&logo=go" alt="Go Version" />
  <img src="https://img.shields.io/badge/平台-macOS%20%7C%20Windows-brightgreen.svg?style=flat-square" alt="Platforms" />
  <a href="https://github.com/2fa0/xylring/actions/workflows/test.yml"><img src="https://img.shields.io/github/actions/workflow/status/2fa0/xylring/test.yml?style=flat-square" alt="Tests" /></a>
  <img src="https://img.shields.io/badge/许可-Apache%202.0-blue.svg?style=flat-square" alt="License" />
</p>
<p align="center">
  <img src="docs/images/showcase.png" alt="Xylring 展示图 — AI 时代的轻量原生 Git 驾驶舱" width="850" />
</p>

---

## 为什么做 Xylring？

Xylring 诞生于一个很具体的真实需求：我想在不手写一行代码的前提下，靠 AI 完整做出 Snapover。

当 AI 和多个 Agent 在后台并行推进不同项目时，我不想为了看个状态打开 IDE，但我又迫切需要知道几件事：

- 现在整体进度推进到哪了？改了啥?
- 刚才那次提交到底改了多少个文件?
- 每次提交分别是哪个 AI 模型和 Agent 帮我干的活？
- 同时并行好几个项目时，现在我切回来之后, 我在哪个仓库? 哪个分支? 还有多少个 `git worktree` 忘了删? 是不是刚才AI又偷偷在我不知道的地方塞了一个worktree没提交?

界面交互的灵感最初来自 VS Code 的 Git Graph——图很直观，但只为了看 Git 状态就常驻一个 VS Code，内存开销实在太大；我也试过 Zed，Zed 的内存控制非常优秀(虽然现在有崩坏的嫌疑)，但自带的 Git Graph 既不好看也不顺手。

于是我干脆自己动手,  缝一个原生轻量的桌面工具出来。Xylring（年轮）取意树木的年轮——像年轮一样，把每一次代码演进和 AI 协作的印记清晰地刻在时间线上。

---

## 核心特性

### 看清 AI 协作

- **我的编程年轮**：侧栏打开即看已加载仓库的年度提交（支持跨仓库汇总）。每圈代表一个月，颜色区分提交来源；点击月份查看活跃天数、改动行数以及 Agent 与模型分布，点击提交回到图谱。
- **AI 提交溯源**：从 `AI-Agent`、`AI-Model` 和可识别的工具签名标注提交归属，缺失来源时记为未知。[查看识别和统计规则](docs/provenance.md)
- **按改动量缩放的提交图谱**：节点越大，说明单次提交改动的文件和代码越多；配合平滑的贝塞尔曲线，扫一眼即可区分大重构与小修补。
- **跨项目协作看板**：按「待办、进行中、待审阅、挂起、已完成」五种状态汇总多仓库任务，支持拖拽排序、优先级、截止日期、多仓库提交关联与时间线备注；也可通过 `xylring board` 在终端读写。

### 审阅与导航

- **时间线 + 审查模式**：宽屏下右侧检视栏停靠显示；单击文件或按 `⌘⇧E` / `Ctrl+Shift+E` 进入独立审查模式。单文件阅读器统一承载 Diff、源码与行追溯（Blame），支持按块/按行暂存与丢弃。
- **单键审查与快速导航**：审查模式提供 `j`/`k`、`n`/`p`、`d`/`b`/`s`/`v`/`r`/`u` 单键快捷键、仅看未读筛选、面包屑导航、前进/后退（`⌘[` / `⌘]`）和 `Ctrl+Tab` 快速切换。
- **内联解决合并冲突**：冲突文件在工作区置顶分组，支持逐块决策、批量决策、特殊冲突决策卡与操作进度横幅。
- **版本对比与多格式预览**：支持任意两个提交或分支的两点快照比较和三点（`...` 分叉点起）审查，内置语法高亮全文件源码、Markdown 预览与图片并排 Diff。
- **全局快搜与命令面板**：提供命令面板（`⌘K` / `Ctrl+K`）、文件直达（`⌘P` / `Ctrl+P`，支持 `path:line`）、仓库内容搜索（`⌘⇧F` / `Ctrl+Shift+F`），历史搜索支持 `code:`、`author:`、`path:` 等前缀。

### 轻量原生与安全边界

- **残留 Worktree 提醒与防误操作**：实时显示未清理的 `git worktree` 数量；工作区丢弃改动支持撤销，切分支前提供守卫确认。
- **本机 Docker 容器仓库**：选择本机运行中的 Linux 容器并输入容器内路径，即可像本地仓库一样查看历史、比较差异、暂存与提交，沿用容器内的 Git、身份和 Hook。
- **原生跨平台与终端集成**：基于 Go 与 MyGo 构建，支持 macOS 与 Windows，内置深色、浅色与高对比度主题；在终端输入 `xylring .` 即可打开当前仓库，并可在设置中指定外部终端与 CLI Agent。
- **本地仓库操作**：本地操作调用系统 Git；获取、拉取和推送会连接配置的 Git 远程仓库。

---

## 界面预览

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/screenshot_viewtree_main.png" alt="Xylring 提交图谱、独立年轮列与右侧停靠检视栏" />
      <br /><sub>提交图谱、独立「年轮」列与停靠检视栏</sub>
    </td>
    <td width="50%">
      <img src="docs/images/screenshot_my_xylring.png" alt="Xylring 我的编程年轮与 Agent 模型分布" />
      <br /><sub>我的编程年轮与 Agent / 模型分布</sub>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="docs/images/screenshot_diffview_diff.png" alt="Xylring 审查模式并排 Diff" />
      <br /><sub>审查模式 · 并排 Diff</sub>
    </td>
    <td width="50%">
      <img src="docs/images/screenshot_diffview_blame.png" alt="Xylring 审查模式整文件行追溯" />
      <br /><sub>审查模式 · 整文件行追溯（Blame）</sub>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="docs/images/screenshot_task_dashboard.png" alt="Xylring 跨项目任务看板" />
      <br /><sub>跨项目任务看板（支持挂起与已完成区展开）</sub>
    </td>
    <td width="50%">
      <img src="docs/images/screenshot_sourcecode_markdown_preview.png" alt="Xylring 源码视图 Markdown 预览" />
      <br /><sub>源码视图 · Markdown 预览</sub>
    </td>
  </tr>
</table>

<details>
  <summary>查看更多截图（6 张）</summary>
  <table>
    <tr>
      <td width="50%">
        <img src="docs/images/screenshot_darkside.png" alt="Xylring 深色主题主界面与停靠检视栏" />
        <br /><sub>深色主题 · 提交图谱与停靠检视栏</sub>
      </td>
      <td width="50%">
        <img src="docs/images/screenshot_main.png" alt="Xylring 主时间线视图（完整日期、作者与哈希列）" />
        <br /><sub>主时间线视图 · 完整日期、作者与哈希列</sub>
      </td>
    </tr>
    <tr>
      <td width="50%">
        <img src="docs/images/screenshot_diffview_filehistory.png" alt="Xylring 审查模式单文件历史与 Diff" />
        <br /><sub>审查模式 · 单文件历史与 Diff</sub>
      </td>
      <td width="50%">
        <img src="docs/images/screenshot_viewtree_filehistory.png" alt="Xylring 时间线单文件历史列表" />
        <br /><sub>时间线 · 单文件历史列表</sub>
      </td>
    </tr>
    <tr>
      <td width="50%">
        <img src="docs/images/screenshot_sourcecode.png" alt="Xylring 源码视图语法高亮" />
        <br /><sub>源码视图 · 语法高亮阅读</sub>
      </td>
      <td width="50%">
        <img src="docs/images/screenshot_sourcecode_image_preview.png" alt="Xylring 源码视图图片预览" />
        <br /><sub>源码视图 · 图片预览</sub>
      </td>
    </tr>
  </table>
</details>

---

## 安装方式

### macOS

需要 macOS 13 或更新版本。

根据芯片架构从 [最新 Release](https://github.com/2fa0/xylring/releases/latest) 下载对应的 `.dmg`：

- **Apple 芯片（M1/M2/M3/M4 系列）**：`xylring-<version>-arm64.dmg`
- **Intel 芯片（x86_64）**：`xylring-<version>-amd64.dmg`

也可以下载 `.app.tar.gz` 自行放置应用。双击打开 `.dmg`，把 **Xylring** 拖入「应用程序（Applications）」文件夹。

> [!NOTE]
> **macOS 首次打开安全提示**：如果发行版本未经过 Apple 开发者证书公证，初次打开提示「无法验证开发者」时，请在访达（Finder）里按住 **Control** 点按 `Xylring.app` 并选择「打开」，或在终端执行：
> ```sh
> xattr -cr /Applications/Xylring.app
> ```

装好之后，Xylring 会自己检查新版本：有新版本时弹出更新窗口，装完重启即可。0.8.2 及更早的版本还没有这项能力，需要手动装一次带自动更新的版本。

### Windows

从 [最新 Release](https://github.com/2fa0/xylring/releases/latest) 下载 `.exe` 安装程序或免安装 `.zip` 压缩包：

- **安装版**：运行 `xylring-setup-<version>-amd64.exe`（安装到当前用户目录，无需管理员权限）。
- **便携版**：解压 `xylring-<version>-windows-x64.zip`，直接双击 `Xylring.exe` 即可运行。

### 从源码构建

环境要求：**Go 1.27.3+**、系统 **Git**，以及 MyGo v1.0.0-beta 原生桌面运行时所需的系统构建依赖。

```sh
# 先克隆仓库，再在仓库根目录运行
# 直接运行
go run ./cmd/xylring-main /path/to/your/repo

# 或编译 macOS 原生 .app
cd cmd/xylring-main
go tool mygo build -skip-dmg -skip-notarize
```

---

## 命令行用法

像 VS Code 的 `code .` 一样，在终端随时打开当前目录的仓库：

```sh
xylring .
```

也可以打开指定路径的仓库，或一次打开多个：

```sh
xylring /path/to/repository
xylring repoA repoB

# 仅激活并聚焦当前运行的 Xylring 窗口
xylring
```

看板也能在终端里操作，AI Agent 可以直接把任务连同提交一起登记进去：

```sh
xylring board list
xylring board add "修好登录超时" --priority high --due 2026-11-30
xylring board link <ID> <COMMIT_HASH>
xylring board note <ID> "定位到 token 刷新逻辑"
```

桌面端与命令行共用同一份 `board.json`。升级桌面端后请同步升级同一台机器上的 `xylring` 命令：旧版命令会整份重写该文件，遇到它不认识的字段（例如置顶状态）会直接丢弃。混用新旧版本时，退出看板前先用新版命令确认结果。

### 将命令行工具添加到 PATH

- **通过界面菜单**：`File` → `Install 'xylring' Command Line Tool in PATH...`
- **通过终端命令**：
  ```sh
  xylring install-cli
  ```

---

## 容器仓库（第一版）

首页的「打开容器仓库…」或菜单「文件 → 打开容器仓库…」可以选择本机 Docker 里运行中的 Linux 容器，并填写容器内的仓库路径（例如 `/workspace/api`）。选中容器后会推荐默认工作目录和挂载目录，并探测 Git 仓库。仓库可以位于容器自身文件系统或已挂载的 volume 中，不要求本机能直接读取该目录。

容器重建后，离线标签会检测同一连接中的同名新容器；验证原路径后，可一键切换并保留提交草稿。未确认的写操作仍须先核对；已有新标签的草稿不会被覆盖。

- **可用**：历史、搜索与筛选、文件历史、提交详情、任意版本比较、文本/图片预览、暂存/取消暂存单文件与全部文件、丢弃文件改动、切换已有分支、普通提交、进入容器终端。年轮只读取已有印章与 Hook 状态，容器内已有 Hook 照常执行。
- **暂不提供**：分支创建/删除、标签写入、amend、reset/stash/merge/rebase/cherry-pick、fetch/pull/push、外部编辑器、看板关联、命令行打开、容器 Git 配置编辑、Hook 与印章写入、linked worktree / bare / submodule 作为独立仓库、远程 Docker 与 Windows 容器。
- 仅连接本机 Docker（Unix socket），首版先验收 macOS；容器名只用于显示，身份始终使用完整容器 ID。
- 容器文件读取需要 `sh`、`env`、`stat`、`head`、`base64`、`tr`、`readlink` 和 `/proc` 文件句柄支持；不自动安装工具。

---

## 路线图

年轮分享、跨仓库审阅和 Agent 反馈的开发计划与验收场景见[产品路线图](docs/产品路线图.md)。

- [x] 基于三次贝塞尔曲线的高性能提交树渲染
- [x] 提交节点按改动量缩放与图右侧 AI 来源展示
- [x] 覆盖提交信息、作者、文件、分支与 SHA 的全局快搜
- [x] 按块暂存、取消暂存、整文件丢弃、按块丢弃与选中行暂存/取消暂存（审阅弹窗）
- [x] 双点与三点（`...`）提交对比
- [x] 审查模式单键快捷键（`j`/`k`、`n`/`p`、`d`/`b`/`s`/`v`/`r`/`u`）、仅看未读筛选、外部终端与 CLI Agent 配置
- [x] 语法高亮全文件预览、Markdown 预览与图片 Diff 对比
- [x] 终端 `xylring .` 启动与 macOS / Windows 双端支持
- [x] 跨项目协作看板与命令行同步
- [x] 本机 Docker 容器仓库（查看、暂存、普通提交）
- [x] 命令面板（`⌘K` / `Ctrl+K`）、文件直达（`⌘P` / `Ctrl+P`，支持 `path:line`）、仓库内容搜索（`⌘⇧F` / `Ctrl+Shift+F`）与快捷键速查
- [x] Reflog 只读浏览与创建恢复分支、独立审查模式（统一 Diff / 源码 / 行追溯单文件阅读器、`⌘[`/`⌘]` 导航历史、`Ctrl+Tab` 快速切换、仓库文件树 `⌘⇧E` / `Ctrl+Shift+E`）
- [x] 审阅收件箱、工作树总览（重叠修改检测与离线隔离）、审查模式内联合并冲突解决（逐块/批量决策、特殊冲突决策卡与操作进度横幅）、连续提交合并（Squash，含备份引用）
- [x] 丢弃改动可撤销、切分支守卫、年度报告跨仓库汇总与右侧停靠/浮动检视栏
- [ ] 交互式 Rebase 界面（Reorder、Drop）
- [ ] Linux 桌面端支持（X11 / Wayland）
- [ ] 更多内置配色主题（Solarized、Nord、Catppuccin）
- [ ] Vim 风格键盘导航

---

## 隐私与本地数据

Xylring 会在本地保存诊断日志，macOS 位于 `~/Library/Application Support/Xylring/logs/`，Windows 位于 `%AppData%\Xylring\logs\`。常规日志（`xylring.log`）与崩溃日志（`crash.log`）可能包含本地仓库路径、操作报错及崩溃堆栈信息；单个日志文件约在 1 MiB 时轮转，并按 7 天保留策略自动清理（正在写入或清理失败的文件可能会保留更久）。macOS 系统本身也可能会生成系统级诊断报告。

应用还会在同一配置目录下的 `recent.json` 和 `session.json` 中保存最近打开的仓库路径与会话状态（包括尚未提交的 Commit 草稿）。Xylring 不包含任何自动遥测或日志上传逻辑；主动触发的远程 Git 操作会直接调用系统 Git 配置并与对应远程仓库通信。分享日志或配置文件前请先自行检查内容。

---

## 报告安全漏洞

如发现潜在安全漏洞，请遵循[安全策略](SECURITY.md)私下联系报告，不要直接在公开 Issue 中披露。

---

## 反馈与贡献

欢迎在 [Issue 列表](https://github.com/2fa0/xylring/issues) 反馈 Bug、提出建议或提交 Pull Request。构建与测试方式请参阅 [CONTRIBUTING.md](CONTRIBUTING.md)。

---

## 致谢

Xylring 的界面基于 [MyGo](https://github.com/egoist/mygo) 构建，因此不必内置浏览器内核，就能保持原生、轻量、启动即用。感谢 [@egoist](https://github.com/egoist) 与所有 MyGo 贡献者，提交图谱、Diff 视图和菜单都跑在它上面。

---

## 开源协议

Xylring 基于 [Apache License 2.0](LICENSE) 协议开源。

简而言之，你可以自由地将本软件用于商业或非商业用途，也可以修改并分发修改后的版本，但需保留原有的版权与协议声明、注明所修改的文件，并随分发附上 [LICENSE](LICENSE) 与 [NOTICE](NOTICE) 文件。协议同时包含贡献者的明确专利授权；软件按「现状」提供，不附带任何形式的担保。

内置第三方组件各自保留其原有协议，详见[第三方声明文件](cmd/xylring-main/resources/THIRD_PARTY_NOTICES.txt)。

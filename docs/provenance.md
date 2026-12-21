# 年轮：Agent 与模型溯源

提交列表、图谱外环、详情支持读取标准 `AI-Agent`、`AI-Model`、`AI-Attribution` Trailer。
可用 `agent:Cindy`、`model:GPT-5 Codex` 搜索，或右键徽章筛选。
模型别名仅用于展示与搜索，历史原文不变。只有明确声明 `AI-Agent: human` 的提交才计入人工。缺少来源或人工声明与 AI 标记冲突时，来源记为未知。
年轮可识别部分原生签名和 `AI-Generated-By` 中的已知工具名（Codex、Claude Code、Gemini CLI、GitHub Copilot）。协作者显示名不作为识别依据。

## 我的编程年轮

从侧栏打开，默认按已打开本地仓库的 Git 邮箱匹配作者，也可选择全部作者或单个仓库。按本地时区的提交时间归入年份，范围包含本地分支和 HEAD，跨仓库按提交哈希去重。浅克隆只能统计本机已有的历史。

图中从内到外依次为 1 至 12 月，每圈从正上方顺时针按天排列。点击年轮或月份查看当月数据，点击提交回到图谱。AI 参与率和溯源覆盖率都以筛选范围内的全部提交为分母，未知来源不计入任一分子。合并提交计入提交数，行数统计跳过合并提交和二进制文件。刷新时复用内存中的改动行数。

## GUI

展开提交面板，点击「记录 AI 协同…」填写 Agent 和实际模型名；AI 提交的模型必填，未知时先确认。
默认不选中任何组合，最近使用最多保留 8 项，仅供点击选择。
印章作为建议，点击后才应用。修改上次提交时回填年轮字段；清空年轮会移除 `AI-*`。
「修改说明…」也可编辑这些字段。GUI 提交始终设置 `XYLRING_GUI=1` 跳过自动盖章。

仓库侧栏和提交面板里的年轮入口管理同一个仓库的 Hook、印章与规则片段。
开启前需确认会修改 `.git/hooks`，且 Trailer 随推送公开。
关闭会还原备份的原 Hook；原 Hook 非零退出仍阻止提交。

## 终端

已安装旧版启动器时，先重新执行 `xylring install-cli`。

```sh
xylring ring install
xylring stamp --agent Cindy --model '确知的模型名'
xylring stamp --show
xylring stamp --clear
xylring ring status
xylring ring uninstall
```

印章默认有效 30 分钟，覆盖有效期内多次终端提交；`--ttl 10m` 可修改期限，
`--once` 表示单次消费。Linked worktree 各自持有印章。
创建 AI 印章必须同时提供 `--agent` 和 `--model`。旧的无模型印章不再自动盖章。
完全人工提交可创建 `xylring stamp --agent human` 印章，只写入 `AI-Agent: human`，不填写模型或 AI 归因来源。
只有显式安装 Hook 才会自动盖章，默认不推断进程、IDE、环境变量或模型。
Hook 为独立 POSIX sh 脚本，不依赖 Xylring 二进制。

### Git 的 Amend 边界

Git 在 `--amend --no-edit` 时给 Hook 的 source 是 `commit`，自动跳过；
但 `--amend -m` / `--amend -F` 的 source 是 `message`，与普通提交无法区分。
使用仍生效的印章时，请明确跳过：

```sh
XYLRING_RING=0 git commit --amend -m '修订说明'
```

GUI 的 Amend 不受这个限制。merge、squash source 也跳过。
Hook 写入失败会静默放行，不阻止 Git 提交。

### 可选严格模式

宽松模式保持上述行为。严格模式另行安装 `commit-msg` 检查，不依赖自动盖章：

```sh
xylring ring strict install
xylring ring strict status
xylring ring strict uninstall
```

更新后请重新执行 `xylring ring install` 和 `xylring ring strict install`，将已安装的 Hook 同步到新规则。

已有 `commit-msg` 会被备份并先执行；其非零退出码原样保留，卸载后恢复。
严格检查覆盖普通、GUI、amend、merge 和 squash 的提交，不因 `XYLRING_GUI=1`
或 `XYLRING_RING=0` 放行。GUI 可在 Agent 输入框填写 `human` 显式声明人工。
已配置 `core.hooksPath` 时需手动将 `xylring ring strict script` 输出的脚本
保存到独立文件，再在现有 `commit-msg` 最后调用，传入原参数并保留退出码。

每条新增提交必须有唯一的非空 `AI-Agent`；AI 提交还必须填写唯一的非空 `AI-Model`，未知时先确认模型名，不能省略或猜测。
重复、空值、模板占位值及无效归因来源会被拒绝。`Assisted-by` 不能代替标准字段。
完全人工提交显式写 `AI-Agent: human`，不能同时带模型、AI 归因来源或已识别的 AI 原生签名；
普通人类 `Co-authored-by` 不受影响。未标注的历史提交保留现有展示行为，不回写历史。
失败时会输出具体原因、提交说明模板、AI/人工重试命令和提交后核对步骤。
检查只能保证声明格式，不能证明自报身份真实。

本仓库的 `Commit provenance` 工作流检查 PR 相对目标分支的所有新增提交，包含中间提交，
使用与 Hook 同一份脚本，不检查既有历史。也可本地运行：

```sh
sh internal/app/ring_check.sh --range BASE..HEAD
```

本地 Hook 可被绕过。仓库管理员还需将 `Check commit provenance` 设为目标分支的
必需检查，要求通过 PR 合入，并限制直接推送及绕过权限。
工作流与检查脚本的改动也应接受审核；squash 合并时需保留最终提交的年轮字段。

### 自定义 Hook 路径

已设置 `core.hooksPath` 时，本版保守采用手动集成，包含仓库外个人目录。
通过设置窗口复制脚本，或运行 `xylring ring script`，保存为独立脚本，
再在现有 `prepare-commit-msg` 中用相同参数调用：

```sh
sh /absolute/path/to/xylring-ring-hook "$@"
```

### Agent 规则

`xylring ring snippet` 输出规则片段。也可在 GUI 复制。
GUI 支持预览并确认写入或移除 `AGENTS.md`、`CLAUDE.md`、
`.cursor/rules/xylring-provenance.mdc` 中的标记片段。
这些文件通常受版本控制，会影响协作者；不会自动改动全局配置。
若需要全局配置，请自行粘贴到 Agent 文档指定的全局规则文件。

## 当前验证范围

- 原生签名当前只启用有本仓库真实提交样本的 `Assisted-by: Cindy (https://cindy.app)`。
  Claude Code、Aider、Copilot、Cursor 及通用签名需补充真实样本后再启用；可先用显式 `AI-*`。
- 启动时探测实际 Git pretty-format 能力，不支持时降级为普通历史；详情仍可读取消息。
- 过期印章被忽略且不主动删除，以避免与其他进程刚写入的新印章发生竞争。
- 实验性推断和年轮统计（Phase 3）尚未实现。

## 性能验收记录（2026-11-09）

本机合成仓库含 10,000 条提交，其中 50% 带年轮；预热后连续三轮、每轮交替读取五次：
旧格式平均约 46–51ms，白名单 Trailer 格式约 55–60ms，增加约 17–18%。
提交结构估算内存增量为 0 字节（`uint16` 利用了原结构的对齐空隙），溯源表另行计量。
因此内存结构检查通过，**方案的读取耗时增幅 <5% 目标尚未达成**；该项仍需优化和进一步基准验证。
Windows 当前仅通过交叉编译，真实 Git Bash 测试由新增 CI 工作流执行，尚无本次运行回执。

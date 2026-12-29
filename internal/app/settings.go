package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type appPreferences struct {
	Language         string `json:"language,omitempty"`
	RestoreDisabled  bool   `json:"restore_disabled,omitempty"`
	FileView         int    `json:"file_view,omitempty"`
	DiffLayout       int    `json:"diff_layout,omitempty"`
	RefsSeparate     bool   `json:"refs_separate,omitempty"`
	IgnoreWhitespace bool   `json:"ignore_whitespace,omitempty"`
	Wrap             bool   `json:"diff_wrap,omitempty"`
	Connectors       bool   `json:"diff_connectors,omitempty"`
	AutoFetch        string `json:"auto_fetch,omitempty"`
	GitExecutable    string `json:"git_executable,omitempty"`
	ExternalEditor   string `json:"external_editor,omitempty"`
	ExternalTerminal string `json:"external_terminal,omitempty"`
	CLIAgent         string `json:"cli_agent,omitempty"`
	UIFont           string `json:"ui_font,omitempty"`
	MonoFont         string `json:"mono_font,omitempty"`
}

const (
	settingsPageGeneral = iota
	settingsPageDiff
	settingsPageGit
	settingsPageProject
	settingsPageDataAbout
)

// TODO(mygo 1.0): ui.Element is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type settingsState struct {
	open           bool
	confirmClose   bool
	customEditor   bool
	customCLIAgent bool
	page           int
	repo           string
	gen            int
	navHandles     [5]ui.Element
	global, local  gitSettingsScope
}

var autoFetchOptions = []configOption{{"off", "关闭"}, {"2", "每 2 分钟"}, {"5", "每 5 分钟"}, {"10", "每 10 分钟"}, {"15", "每 15 分钟"}}

func (a *app) preferences() appPreferences {
	return appPreferences{RestoreDisabled: a.restoreDisabled, FileView: a.fileView, DiffLayout: a.diffLayout, RefsSeparate: !a.refsInline, IgnoreWhitespace: a.diffIgnoreWhitespace, Wrap: a.diffWrap, Connectors: a.diffConnectors, AutoFetch: a.autoFetch, Language: a.language, GitExecutable: a.gitExecutable, ExternalEditor: a.externalEditor, ExternalTerminal: a.externalTerminal, CLIAgent: a.cliAgent, UIFont: a.uiFont, MonoFont: a.monoFont}
}
func (a *app) autoFetchDelay(path string) time.Duration {
	value := a.autoFetch
	if v := a.repoAutoFetch[path]; v != "" {
		value = v
	}
	if value == "off" {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return autoFetchInterval
	}
	return time.Duration(n) * time.Minute
}
func validAutoFetch(value string) bool {
	if value == "" {
		return true
	}
	return slices.ContainsFunc(autoFetchOptions, func(o configOption) bool { return o.value == value })
}

// autoFetchDetail names the delay in force only when it differs from the choice
// the row already shows, so a matching value is not printed twice.
func autoFetchDetail(chosen string, delay time.Duration) string {
	if delay <= 0 {
		if chosen == "off" {
			return ""
		}
		return "当前生效：关闭"
	}
	minutes := strconv.Itoa(int(delay / time.Minute))
	if minutes == chosen {
		return ""
	}
	return fmt.Sprintf(tr("当前生效：每 %d 分钟"), int(delay/time.Minute))
}

func (a *app) openSettings() {
	a.openSettingsPage(settingsPageGeneral)
}

func (a *app) openSettingsPage(page int) {
	defer a.updateWindowPage()
	if a.settings.open {
		a.settings.page = page
		return
	}
	a.settingsNavFocus = false
	a.settings = settingsState{open: true, page: page, gen: a.settings.gen + 1, customEditor: isCustomEditorValue(a.externalEditor), customCLIAgent: isCustomCLIAgentValue(a.cliAgent)}
	a.gitPathDraft = a.gitExecutable
	if a.settings.customEditor {
		a.editorPathDraft = a.externalEditor
	} else {
		a.editorPathDraft = ""
	}
	if a.settings.customCLIAgent {
		a.cliAgentDraft = a.cliAgent
	} else {
		a.cliAgentDraft = ""
	}
	if t := a.activeTab(); t != nil && !t.unavailable {
		a.settings.repo = t.path
	}
	a.probeInstalledEditors()
	a.probeInstalledTerminalsAndCLIs()
}
func (a *app) settingsScope(local bool) *gitSettingsScope {
	if local {
		return &a.settings.local
	}
	return &a.settings.global
}
func (a *app) settingsGitWriteBlocked() bool {
	if a.write.busy || a.op.busy {
		return true
	}
	for _, t := range a.tabs {
		if t.commitBusy || t.pullBusy {
			return true
		}
	}
	return false
}

// gitSettingsHasEmptyOverride reports a modified key turned on with no value:
// only changed keys block Apply, matching saveGitSettings validation.
func gitSettingsHasEmptyOverride(s *gitSettingsScope) bool {
	for _, f := range s.fields {
		if f.changed() && f.enabled && strings.TrimSpace(f.value) == "" {
			return true
		}
	}
	return false
}

func isWSLRepoPath(path string) bool {
	_, _, ok := parseWSLUNCPath(path)
	return ok
}

func settingsGitRepoDir(repo string, local bool) string {
	// 全局 Git 设置页同时管理本机 Git 可执行文件路径；当前打开容器或 WSL 仓库时，
	// 全局配置必须固定读写本机环境，避免同一页混用主机与容器/WSL 两套配置。
	if !local && (isDockerRepoPath(repo) || isWSLRepoPath(repo)) {
		return ""
	}
	return repo
}

func (a *app) loadSettingsGit(local, save bool) {
	d := a.settingsScope(local)
	if local && isDockerRepoPath(a.settings.repo) {
		d.err = tr("容器仓库暂不支持修改 Git 配置")
		return
	}
	if save && a.settingsGitWriteBlocked() {
		d.err = "请等待当前 Git 操作完成后再应用设置"
		return
	}
	if d.busy {
		return
	}
	if save {
		for _, t := range a.tabs {
			if !local || t.path == a.settings.repo {
				t.stopAutoFetch()
			}
		}
	}
	d.busy, d.err, d.notice = true, "", ""
	gen, repo := a.settings.gen, settingsGitRepoDir(a.settings.repo, local)
	scope := "--global"
	if local {
		scope = "--local"
	}
	fields := slices.Clone(d.fields)
	refreshProject := save && !local && a.settings.local.loaded && !isDockerRepoPath(a.settings.repo) && !isWSLRepoPath(a.settings.repo)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		// 写成功但读回失败时，真正出错的是读取；前缀要跟上失败的那一步。
		writing := save
		var err error
		if writing {
			err = saveGitSettings(ctx, repo, scope, fields)
		}
		var fresh []gitSetting
		if err == nil {
			writing = false
			fresh, err = readGitSettings(ctx, repo, scope)
		}
		var project []gitSetting
		var projectErr error
		if err == nil && refreshProject {
			project, projectErr = readGitSettings(ctx, repo, "--local")
		}
		a.post(func() {
			if a.closed || a.settings.gen != gen {
				return
			}
			target := a.settingsScope(local)
			target.busy = false
			if err != nil {
				if save {
					target.fields = fields
				}
				if writing {
					target.err = tr("保存 Git 配置失败：") + err.Error()
				} else {
					target.err = tr("读取 Git 配置失败：") + err.Error()
				}
				return
			}
			target.fields, target.loaded = fresh, true
			if refreshProject {
				a.settings.local.err = ""
				a.settings.local.notice = ""
				if projectErr != nil {
					a.settings.local.err = "刷新项目配置失败：" + projectErr.Error()
				} else {
					for i, f := range project {
						dst := &a.settings.local.fields[i]
						dst.effective, dst.origin, dst.scope = f.effective, f.origin, f.scope
						dst.inherited, dst.inheritedOrigin, dst.inheritedScope = f.inherited, f.inheritedOrigin, f.inheritedScope
					}
				}
			}
			if save {
				target.notice = "已保存"
				if !a.settingsHasUnsavedEdits() {
					a.settings.confirmClose = false
				}
			}
		})
	}()
}

// Git settings that belong together share a section, so the page reads as a
// few groups instead of one list of keys.
var settingsGitGroups = []struct {
	id, title string
	keys      []string
}{
	{"identity", "提交身份", []string{"user.name", "user.email"}},
	{"pull", "拉取与合并", []string{"pull.rebase", "pull.ff"}},
	{"defaults", "获取与默认值", []string{"fetch.prune", "init.defaultBranch"}},
}

func settingsGitIndex(key string) int {
	return slices.IndexFunc(settingsGitKeys, func(def configDefinition) bool { return def.key == key })
}

func settingsScopeLabel(scope string) string {
	switch scope {
	case "system":
		return tr("系统")
	case "global":
		return tr("全局")
	case "local":
		return tr("项目")
	case "worktree":
		return tr("工作树")
	case "command":
		return tr("命令行")
	}
	return ""
}

func settingsNotice(key, text string, color style.Color) {
	// TODO(mygo 1.0): .Background(color.Alpha(0.1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(color.Alpha(0.35)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key(key).Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(8), style.Align(style.Center), style.Radius(8), style.Background(color.Alpha(0.1)), style.BorderWidth(1), style.BorderColor(color.Alpha(0.35))).Children(func() {
		ui.Text(trMessage(text)).Style(style.FontSize(12), style.TextColor(color))
	})
}

// 设置页内容长短不一，读取 Git 配置时还会只剩一行提示；给对话框一个固定的
// 高度上限（窗口更矮时按窗口来），切页签时就不会先缩短再长回去。
const (
	settingsModalWidth  = 760
	settingsModalHeight = 720
)

func (a *app) gitPathDraftDirty() bool {
	return strings.TrimSpace(a.gitPathDraft) != a.gitExecutable
}

func (a *app) editorPathDraftDirty() bool {
	if !a.settings.customEditor && !isCustomEditorValue(a.externalEditor) {
		return false
	}
	trimmed := strings.TrimSpace(a.editorPathDraft)
	if !isCustomEditorValue(a.externalEditor) {
		return trimmed != ""
	}
	return trimmed != a.externalEditor
}

func (a *app) cliAgentDraftDirty() bool {
	if !a.settings.customCLIAgent && !isCustomCLIAgentValue(a.cliAgent) {
		return false
	}
	trimmed := strings.TrimSpace(a.cliAgentDraft)
	if !isCustomCLIAgentValue(a.cliAgent) {
		return trimmed != ""
	}
	return trimmed != a.cliAgent
}

func (a *app) settingsHasUnsavedEdits() bool {
	return gitSettingsDirty(&a.settings.global) || gitSettingsDirty(&a.settings.local) || a.gitPathDraftDirty() || a.editorPathDraftDirty() || a.cliAgentDraftDirty()
}

func (a *app) settingsSnapshot() settingsView {
	d := &a.settings
	return settingsView{
		open: d.open, confirm: d.confirmClose, editor: d.customEditor, customCLIAgent: d.customCLIAgent, dirty: a.settingsHasUnsavedEdits(),
		globalDirty: gitSettingsDirty(&d.global), localDirty: gitSettingsDirty(&d.local),
		globalEmpty: gitSettingsHasEmptyOverride(&d.global), localEmpty: gitSettingsHasEmptyOverride(&d.local),
		page: d.page, generation: d.gen, editorProbeGen: a.editorProbe.gen, editorDraft: a.editorPathDraft,
		terminalProbeGen: a.terminalProbe.gen, cliAgentProbeGen: a.cliAgentProbe.gen, cliAgentDraft: a.cliAgentDraft,
		prefs: a.preferences(), appearance: a.themeMode,
		lightTheme: a.lightTheme, darkTheme: a.darkTheme,
		global: dialogView{busy: d.global.busy, preparing: !d.global.loaded, count: len(d.global.fields), error: d.global.err, detail: d.global.notice},
		local:  dialogView{busy: d.local.busy, preparing: !d.local.loaded, count: len(d.local.fields), error: d.local.err, detail: d.local.notice},
	}
}

func (a *app) closeSettings(discard bool) {
	d := &a.settings
	if d.global.busy || d.local.busy {
		return
	}
	if a.settingsHasUnsavedEdits() && !discard {
		d.confirmClose = true
	} else {
		if discard {
			a.gitPathDraft = a.gitExecutable
			d.customEditor = isCustomEditorValue(a.externalEditor)
			a.editorPathDraft = ""
			if d.customEditor {
				a.editorPathDraft = a.externalEditor
			}
			d.customCLIAgent = isCustomCLIAgentValue(a.cliAgent)
			a.cliAgentDraft = ""
			if d.customCLIAgent {
				a.cliAgentDraft = a.cliAgent
			}
		}
		d.confirmClose, d.open = false, false
	}
	a.updateWindowPage()
}

func (a *app) settingsModal() {
	d := &a.settings
	if !d.open {
		return
	}
	generalDirty := a.editorPathDraftDirty() || a.cliAgentDraftDirty()
	globalDirty := gitSettingsDirty(&d.global) || a.gitPathDraftDirty()
	localDirty := gitSettingsDirty(&d.local)
	dirty := generalDirty || globalDirty || localDirty
	busy := d.global.busy || d.local.busy
	navItems := []settingsNavItem{
		{page: settingsPageGeneral, key: "settings-nav-general", label: "通用", icon: iconRingSettings, dirty: generalDirty, handle: &d.navHandles[0]},
		{page: settingsPageDiff, key: "settings-nav-diff", label: "差异与视图", icon: iconGitCompare, handle: &d.navHandles[1]},
		{page: settingsPageGit, key: "settings-nav-git", label: "Git", icon: iconGitBranch, dirty: globalDirty, handle: &d.navHandles[2]},
		{page: settingsPageProject, key: "settings-nav-project", label: "当前项目", icon: iconFolderGit, dirty: localDirty, handle: &d.navHandles[3]},
		{page: settingsPageDataAbout, key: "settings-nav-data", label: "数据与关于", icon: iconKanban, handle: &d.navHandles[4]},
	}
	var footer func()
	if dirty || d.page == settingsPageGit || d.page == settingsPageProject {
		footer = func() {
			dirty = a.settingsHasUnsavedEdits()
			ui.Box().Style(style.Grow(1))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if dirty {
				// TODO(mygo 1.0): this handler changes discard, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(tr("放弃修改并关闭")).Key("settings-discard").Disabled(busy).OnClick(func() {
					a.closeSettings(true)
				})
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if d.page == settingsPageGit || d.page == settingsPageProject {
				local := d.page == settingsPageProject
				s := a.settingsScope(local)
				ui.PrimaryButton(tr("应用")).Key("settings-apply").Disabled(busy || a.settingsGitWriteBlocked() || !s.loaded || !gitSettingsDirty(s) || gitSettingsHasEmptyOverride(s)).OnClick(func() {
					a.loadSettingsGit(local, true)
				})
			}
		}
	}
	// TODO(mygo 1.0): settingsDialog no longer takes a context: give the key to the element it makes with .Key
	a.settingsDialog(tr("设置"), settingsModalWidth, settingsModalHeight, busy, &d.page, navItems, func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.confirmClose {
			confirmMsg := "有未应用的 Git 修改。"
			if !globalDirty && !localDirty && generalDirty {
				confirmMsg = "有未应用的设置修改。"
			}
			ui.Column().Key("settings-confirm-wrap").Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(12, 16, 0, 16), style.Gap(8)).Children(func() {
				settingsNotice("settings-confirm-close", confirmMsg, style.Palette.Warning)
				ui.Row().Style(style.Justify(style.End), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): this handler changes d.confirmClose, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					ui.Button(tr("继续编辑")).Key("settings-continue").OnClick(func() {
						d.confirmClose = false
					})
				})
			})
		}
	}, func() {
		switch d.page {
		case settingsPageGeneral:
			a.generalSettings()
		case settingsPageDiff:
			a.diffSettings()
		case settingsPageGit:
			a.gitSettingsPage(false)
		case settingsPageProject:
			a.projectSettings()
		case settingsPageDataAbout:
			a.dataAboutSettings()
		}
	}, footer)
}

func (a *app) generalSettings() {
	appearanceRows := []func(){
		func() {
			a.settingsChoiceRow("settings-language", "界面语言", "", a.language,
				[]configOption{{"", "跟随系统"}, {"zh-Hans", "简体中文"}, {"en", "English"}}, a.setLanguage)
		},
		func() {
			a.settingsSegmentedRow("settings-theme", "外观", a.themeMode,
				[]configOption{{"", "跟随系统"}, {"light", "浅色"}, {"dark", "深色"}},
				a.setThemeMode)
		},
		func() {
			settingsThemeSwatchRow("settings-light-theme", "浅色主题", normalizeLightThemeID(a.lightTheme),
				lightThemePresets,
				a.setLightTheme)
		},
		func() {
			settingsThemeSwatchRow("settings-dark-theme", "深色主题", normalizeDarkThemeID(a.darkTheme),
				darkThemePresets,
				a.setDarkTheme)
		},
	}
	if fontSettingsEnabled() {
		appearanceRows = append(appearanceRows,
			func() {
				settingsFontRow("settings-ui-font", "界面字体", a.uiFont, false, a.setUIFont)
			},
			func() {
				settingsFontRow("settings-mono-font", "等宽字体", a.monoFont, true, a.setMonoFont)
			},
		)
	}
	settingsSection("settings-appearance", "界面", appearanceRows...)
	startupRows := []func(){
		func() {
			restore := !a.restoreDisabled
			settingsSwitchRow("settings-restore", "启动时恢复上次打开的仓库", "", &restore, false, func() {
				a.restoreDisabled = !restore
			})
		},
		func() {
			value := a.autoFetch
			if value == "" {
				value = "2"
			}
			detail := autoFetchDetail(value, a.autoFetchDelay(demoActivePath(a)))
			a.settingsChoiceRow("settings-auto-fetch", "自动获取远程更新", detail, value, autoFetchOptions, func(v string) {
				a.autoFetch = v
				for _, t := range a.tabs {
					t.fetchFailCount = 0
					t.nextAutoFetch = time.Time{}
					if a.autoFetchDelay(t.path) == 0 {
						t.stopAutoFetch()
					}
				}
			})
		},
	}
	startupRows = append(startupRows, a.editorSettingsRows()...)
	settingsSection("settings-startup", "启动与工具", startupRows...)
	terminalRows := append(a.terminalSettingsRows(), a.cliAgentSettingsRows()...)
	settingsSection("settings-terminal", "终端", terminalRows...)
}

func (a *app) diffSettings() {
	settingsSection("settings-view", "默认视图",
		func() {
			value := "0"
			if a.refsInline {
				value = "1"
			}
			settingsPreviewChoiceRow("settings-refs-position", "引用位置", value,
				[]configOption{{"1", "描述行内"}, {"0", "图谱左侧"}},
				drawThumbRefs,
				func(v string) { a.refsInline = v == "1" })
		},
		func() {
			settingsPreviewChoiceRow("settings-diff-layout", "默认差异视图", strconv.Itoa(a.diffLayout),
				[]configOption{{"0", "左右对照"}, {"1", "统一视图"}},
				drawThumbDiffLayout,
				func(v string) { a.diffLayout, _ = strconv.Atoi(v) })
		},
		func() {
			settingsPreviewChoiceRow("settings-file-view", "默认文件视图", strconv.Itoa(a.fileView),
				[]configOption{{"0", "列表"}, {"1", "目录树"}},
				drawThumbFileView,
				func(v string) { a.fileView, _ = strconv.Atoi(v) })
		},
	)
	settingsSection("settings-diff", "差异显示",
		func() {
			settingsSwitchRow("settings-whitespace", "差异默认忽略空白", "", &a.diffIgnoreWhitespace, false, func() {
				if t := a.activeTab(); t != nil && t.fileSel >= 0 && t.fileSel < len(t.compareFiles) {
					a.loadFileDiff(t, t.fileSel)
				}
			})
		},
		func() {
			settingsSwitchRow("settings-diff-wrap", "差异默认折行", "", &a.diffWrap, false, nil)
		},
		func() {
			settingsSwitchRow("settings-diff-connectors", "并排差异显示连接带", "", &a.diffConnectors, false, nil)
		},
	)
}

func (a *app) dataAboutSettings() {
	a.boardSettings()
	a.updateSettings()
	a.aboutSettings()
}

// projectURL 是这个应用自己的仓库，设置页的「关于」分组把它展示出来。
const projectURL = "https://github.com/2fa0/xylring"

// aboutSettings 是设置页的「关于」分组：仓库地址和去点 Star 的入口。版本号上面的
// 「更新」分组已经写过一次，这里不再重复。
func (a *app) aboutSettings() {
	c := ui.Current()
	settingsSection("settings-about", "关于",
		func() {
			settingsRow("settings-about-repo", func() {
				ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(36), style.Height(36), style.Radius(10),
						style.Background(style.Palette.Accent.Alpha(0.11)),
						style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.2)),
						style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
						ui.Icon(iconTreeRings).Style(style.Width(20), style.Height(20), style.TextColor(style.Palette.Accent))
					})
					ui.Column().Style(style.Gap(2), style.MinWidth(0)).Children(func() {
						settingsName("项目主页")
						// 地址本身就是链接，去掉协议头就短到不用悬停也能读全。
						ui.Link(strings.TrimPrefix(projectURL, "https://"), projectURL).Key("settings-about-url").
							Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0))
					})
				})
			}, func() {
				paneIconButton("settings-about-star", "在 GitHub 上点 Star", iconStar).OnClick(func() {
					c.OpenURL(projectURL)
				})
			})
		},
	)
}

func (a *app) boardSettings() {
	info := a.currentBoardStorageInfo()
	displayDir := homePath(info.ActiveDir)
	settingsSection("settings-board", "看板",
		func() {
			settingsRow("settings-board-dir", func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					settingsName("数据目录")
					if info.IsCustom {
						chip("custom", tr("自定义"), chipStyle{Text: style.Palette.Accent, Background: style.Palette.Accent.Alpha(0.12), FontSize: 12})
					}
				})
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if displayDir != "" {
					ui.Text(displayDir).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(info.ActiveDir)
				}
			}, func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Button(tr("打开")).Key("settings-board-open").OnClick(func() {
						a.openBoardFolder()
					})
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if info.IsCustom {
						ui.Button(tr("恢复默认")).Key("settings-board-reset").Disabled(info.FromEnv || a.picking).OnClick(func() {
							a.beginSwitchBoardDir(info.DefaultDir)
						})
					}
					ui.Button(tr("更改…")).Key("settings-board-change").Disabled(info.FromEnv || a.picking).OnClick(func() {
						a.pickBoardStorageDir()
					})
				})
			})
		},
		func() {
			settingsRow("settings-board-backup", func() {
				settingsName("备份与导入")
			}, func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Button(tr("导出…")).Key("settings-board-export").Disabled(a.picking).OnClick(func() {
						a.startBoardExport()
					})
					ui.Button(tr("导入…")).Key("settings-board-import").Disabled(a.picking).OnClick(func() {
						a.startBoardImport()
					})
					ui.Button(tr("恢复…")).Key("settings-board-restore").OnClick(func() {
						a.openBoardBackupsModal()
					})
				})
			})
		},
	)
}

// updateSettings 是设置页的「更新」分组：一个后台检查开关，一行版本与手动检查。
// 版本号只出现一次；有新版本时说能更新到哪一版，否则说上次检查是什么时候。
func (a *app) updateSettings() {
	usable := updatesUsable()
	settingsSection("settings-update", "更新",
		func() {
			auto := automaticUpdates()
			settingsSwitchRow("settings-auto-updates", "自动检查更新", "", &auto, !usable, func() {
				setAutomaticUpdates(auto)
			})
		},
		func() {
			status := currentUpdatesStatus()
			detail := ""
			switch {
			case !updaterReady.Load() || mygo.IsDev():
				detail = "这个构建不能自更新"
			case !usable:
				detail = "当前安装位置不可写，不能自动更新"
			case status.version != "":
				detail = fmt.Sprintf("可更新到 %s", status.version)
			case !status.lastCheck.IsZero():
				detail = fmt.Sprintf("上次检查：%s", status.lastCheck.Local().Format("2006-01-02 15:04"))
			}
			settingsRow("settings-updates", func() {
				ui.Textf(tr("当前版本 %s"), getAppVersion()).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(style.Palette.Text))
				if detail != "" {
					settingsDetail(detail)
				}
			}, func() {
				ui.Button(tr("检查更新")).Key("settings-check-updates").Disabled(!usable).OnClick(func() {
					checkUpdates()
				})
			})
		},
	)
}

// demoActivePath names the repository the preferences page speaks about: the
// open tab, so its own automatic-fetch delay shows here too.
func demoActivePath(a *app) string {
	if t := a.activeTab(); t != nil {
		return t.path
	}
	return ""
}

func (a *app) projectSettings() {
	d := &a.settings
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d.repo == "" {
		ui.Column().Style(style.Width(style.Fill), style.Padding(18), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Text(tr("打开一个仓库后，可以设置项目覆盖。")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center))
		})
		return
	}
	if isDockerRepoPath(d.repo) {
		settingsNotice("docker-project-config", tr("容器仓库暂不支持修改 Git 配置"), style.Palette.TextMuted)
		return
	}

	pal := paletteForTheme(ui.Current().Theme())
	ui.Row().Key("project-path").Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(8), style.Align(style.Center), style.Radius(10), style.Background(pal.cardBg), style.BorderWidth(1), style.BorderColor(style.Palette.
		Border)).Children(func() {
		ui.Icon(iconFolder).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		ui.Text(homePath(d.repo)).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(d.repo)
	})
	settingsSection("project-behavior", "仓库行为",
		func() {
			value := a.repoAutoFetch[d.repo]
			options := append([]configOption{{"", "继承应用默认"}}, autoFetchOptions...)
			detail := autoFetchDetail(value, a.autoFetchDelay(d.repo))
			a.settingsChoiceRow("project-auto-fetch", "自动获取", detail, value, options, func(v string) {
				if a.repoAutoFetch == nil {
					a.repoAutoFetch = make(map[string]string)
				}
				if v == "" {
					delete(a.repoAutoFetch, d.repo)
				} else {
					a.repoAutoFetch[d.repo] = v
				}
				if t := a.tabByPath(d.repo); t != nil {
					t.fetchFailCount = 0
					t.nextAutoFetch = time.Time{}
					if v == "off" {
						t.stopAutoFetch()
					}
				}
			})
		},
		func() {
			dirty := gitSettingsDirty(&d.global) || gitSettingsDirty(&d.local)
			settingsRow("project-ring-row", func() {
				settingsName("年轮记录")
				settingsDetail("提交时检查 AI Agent 与模型的溯源信息")
			}, func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if tab := a.tabByPath(d.repo); tab != nil {
					// TODO(mygo 1.0): this handler changes d.open, tab.ring.open, tab.ring.err, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					ui.Button(tr("管理…")).Key("settings-ring").Disabled(dirty || d.global.busy || d.local.busy).OnClick(func() {
						d.open = false
						tab.ring.open = true
						tab.ring.err = ""
						a.refreshRing(tab)
						a.refreshRingRules(tab)
					})
				}
			})
		},
	)
	a.gitSettingsState(true)
	a.gitSettingsGroups(true)
}

func (a *app) gitSettingsPage(local bool) {
	a.gitSettingsState(local)
	a.gitSettingsGroups(local)
	if !local {
		a.gitBinarySettings()
	}
}

// gitSettingsState shows reading, failure and the last save of one scope.
func (a *app) gitSettingsState(local bool) {
	s := a.settingsScope(local)
	if !s.loaded && !s.busy && s.err == "" {
		a.loadSettingsGit(local, false)
	}
	if s.busy {
		busyRow("settings-git-loading", "正在读取 Git 配置…", "")
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.err != "" {
		settingsNotice("settings-git-error", s.err, style.Palette.Danger)
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			ui.Button(tr("重新读取（放弃本页编辑）")).Key("settings-reload").Disabled(s.busy).OnClick(func() {
				a.loadSettingsGit(local, false)
			})
		})
	}
	if s.notice != "" {
		settingsNotice("settings-git-notice", s.notice, style.Palette.Success)
	}
}

func (a *app) gitSettingsGroups(local bool) {
	s := a.settingsScope(local)
	if !s.loaded {
		return
	}
	for _, group := range settingsGitGroups {
		rows := make([]func(), 0, len(group.keys))
		for _, key := range group.keys {
			if local && key == "init.defaultBranch" {
				continue
			}
			i := settingsGitIndex(key)
			if i < 0 {
				continue
			}
			rows = append(rows, func() { a.gitSettingRow(s, i, local) })
		}
		if len(rows) > 0 {
			settingsSection("git-"+group.id, group.title, rows...)
		}
	}
}

func gitScopePrecedence(scope string) int {
	switch scope {
	case "system":
		return 1
	case "global":
		return 2
	case "local":
		return 3
	case "worktree":
		return 4
	case "command":
		return 5
	}
	return 0
}

func isHigherPrecedenceScope(scope, pageScope string) bool {
	return gitScopePrecedence(scope) > gitScopePrecedence(pageScope)
}

// gitSettingRow is one Git key: choice keys use a menu, text keys use an inline
// text input where an empty value means no override in this scope.
func (a *app) gitSettingRow(s *gitSettingsScope, i int, local bool) {
	def := settingsGitKeys[i]
	if len(def.options) > 0 {
		a.gitChoiceSettingRow(s, i, local)
		return
	}
	f := &s.fields[i]

	pageScope := "global"
	placeholder := tr("未设置")
	clearTip := "清除"
	if local {
		pageScope = "local"
		placeholder = tr("继承全局设置")
		clearTip = "恢复继承"
	}
	overriddenByHigher := isHigherPrecedenceScope(f.scope, pageScope) && f.effective != ""
	previewScope, previewOrigin := "", ""
	if !f.enabled {
		if f.changed() {
			if f.inherited != "" {
				placeholder = f.inherited
				previewScope, previewOrigin = f.inheritedScope, f.inheritedOrigin
			}
		} else if !overriddenByHigher && f.effective != "" {
			placeholder = f.effective
			previewScope, previewOrigin = f.scope, f.origin
		}
	}
	settingsRow("git-"+def.key, func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			settingsName(def.label)
			if f.changed() {
				chip("changed", tr("已修改"), chipStyle{Text: style.Palette.Accent, Background: style.Palette.Accent.Alpha(0.12), FontSize: 12})
			} else if !f.enabled && previewOrigin != "" && previewScope != pageScope {
				if scopeLabel := settingsScopeLabel(previewScope); scopeLabel != "" {
					chip("scope", scopeLabel, chipStyle{Text: style.Palette.TextMuted, Background: style.Palette.Border.Alpha(0.4), FontSize: 12}).Tooltip(previewOrigin)
				}
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if overriddenByHigher {
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if scopeLabel := settingsScopeLabel(f.scope); scopeLabel != "" {
					chip("scope-effective", scopeLabel, chipStyle{Text: style.Palette.TextMuted, Background: style.Palette.Border.Alpha(0.4), FontSize: 12}).Tooltip(f.origin)
				}
				ui.Text(f.effective).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			})
		}
	}, func() {
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep f.value in a *ui.Signal and pass it
		value := ui.NewSignal(f.value)
		input := ui.TextInput(value).
			Placeholder(placeholder).Key("git-" + def.key + "-value").
			Label(tr(def.label)).
			Style(style.Width(settingsInputWidth())).Disabled(s.busy).
			Invalid(f.changed() && f.enabled && strings.TrimSpace(f.value) == "")
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		input.OnChange(func() {
			f.value = value.Peek()
			s.notice = ""
			f.enabled = f.value != ""
		})
		if f.enabled {
			paneIconButton("git-"+def.key+"-clear", clearTip, iconClose).Disabled(s.busy).OnClick(func() {
				s.notice = ""
				f.enabled = false
				f.value = ""
				value.Set("")
			})
		}
	})
}

// gitChoiceSettingRow 是取值固定的 Git 键（拉取方式、快进策略、清理已删除的远程
// 分支）：菜单本身就是控件，选一个值就是在这个范围里覆盖它，选第一项就是不覆盖。
// 这样打开一项只要点一次，也不用把 git 的原始值（true / false / only）摊给用户看。
func (a *app) gitChoiceSettingRow(s *gitSettingsScope, i int, local bool) {
	def, f := settingsGitKeys[i], &s.fields[i]

	pageScope := "global"
	inherit := "未设置"
	if local {
		pageScope = "local"
		inherit = "继承全局设置"
	}
	choices := slices.Clone(def.options)
	if f.enabled && !slices.ContainsFunc(choices, func(o configOption) bool { return o.value == f.value }) {
		choices = append(choices, configOption{f.value, tr("保留当前值：") + f.value})
	}
	choices = append([]configOption{{"", inherit}}, choices...)
	selected := ""
	if f.enabled {
		selected = f.value
	}
	// 区分正在编辑的值与实际生效的值：更高优先级（如 worktree）覆盖时始终显示生效值；
	// 清除当前范围覆盖但尚未保存时，只展示确定的继承值，不把旧覆盖值当成继承值。
	overriddenByHigher := isHigherPrecedenceScope(f.scope, pageScope) && f.effective != ""
	rawPreview, previewScope, previewOrigin := "", "", ""
	if overriddenByHigher {
		rawPreview, previewScope, previewOrigin = f.effective, f.scope, f.origin
	} else if !f.enabled {
		if f.changed() {
			rawPreview, previewScope, previewOrigin = f.inherited, f.inheritedScope, f.inheritedOrigin
		} else {
			rawPreview, previewScope, previewOrigin = f.effective, f.scope, f.origin
		}
	}
	value := ""
	if rawPreview != "" {
		if label, ok := configOptionLabel(def, rawPreview); ok {
			value = tr(label)
		} else {
			value = rawPreview
		}
	}
	settingsRow("git-"+def.key, func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			settingsName(def.label)
			if f.changed() {
				chip("changed", tr("已修改"), chipStyle{Text: style.Palette.Accent, Background: style.Palette.Accent.Alpha(0.12), FontSize: 12})
			}
		})
		if value != "" {
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if previewScope != pageScope {
					if scopeLabel := settingsScopeLabel(previewScope); scopeLabel != "" {
						chip("scope", scopeLabel, chipStyle{Text: style.Palette.TextMuted, Background: style.Palette.Border.Alpha(0.4), FontSize: 12}).Tooltip(previewOrigin)
					}
				}
				ui.Text(value).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			})
		}
	}, func() {
		settingsChoice("git-"+def.key+"-choice", def.label, selected, choices, func(v string) {
			s.notice = ""
			if v == "" {
				f.enabled, f.value = false, ""
				return
			}
			f.enabled, f.value = true, v
		}).Disabled(s.busy)
	})
}

// configOptionLabel 是配置文件里的原始值对应的说明文字，例如 pull.rebase 的 true
// 在界面上是“变基”。值不在候选里时（例如手工写的别名）由调用方照原样显示。
func configOptionLabel(def configDefinition, value string) (string, bool) {
	for _, o := range def.options {
		if o.value == value {
			return o.label, true
		}
	}
	return "", false
}

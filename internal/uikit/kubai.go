package uikit

import (
	"github.com/2fa0/xylring/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/duotone"
	"github.com/kubai087/kubai-icons/packages/mygo/kubai"
	"github.com/kubai087/kubai-icons/packages/mygo/line"
)

// KubaiIcon renders a layered Kubai icon adapted for MyGo v1.
func KubaiIcon(icon *kubai.Icon, opts kubai.Options) ui.Element {
	return icon.View(opts)
}

// KubaiDuotone renders a two-tone solid Kubai icon adapted for MyGo v1.
func KubaiDuotone(icon *duotone.Icon, opts duotone.Options) ui.Element {
	return icon.View(opts)
}

// KubaiLine renders a line-style Kubai icon adapted for MyGo v1.
func KubaiLine(icon *line.Icon, opts line.Options) ui.Element {
	return icon.View(opts)
}

var (
	kubaiLineMap    map[*ui.SVG]*line.Icon
	kubaiLayeredMap map[*ui.SVG]*kubai.Icon
	kubaiDuotoneMap map[*ui.SVG]*duotone.Icon
)

func init() {
	kubaiLineMap = map[*ui.SVG]*line.Icon{
		IconFolder:         line.Folder(),
		IconFolderPlus:     line.FolderPlus(),
		IconHome:           line.Home(),
		IconDownload:       line.Download(),
		IconUpload:         line.Upload(),
		IconArrowDown:      line.ArrowDown(),
		IconScrollTop:      line.ArrowUpToLine(),
		IconChevronDown:    line.ChevronDown(),
		IconChevronUp:      line.ChevronUp(),
		IconGitCompare:     line.GitCompare(),
		IconGitBranch:      line.GitBranch(),
		IconSearch:         line.Search(),
		IconLocate:         line.LocateFixed(),
		IconCopy:           line.Copy(),
		IconClose:          line.X(),
		IconBack:           line.ArrowLeft(),
		IconList:           line.List(),
		IconListTree:       line.ListTree(),
		IconOpenTab:        line.ExternalLink(),
		IconHistory:        line.History(),
		IconPanelLeft:      line.PanelLeftClose(),
		IconPanelBottom:    line.PanelBottom(),
		IconMaximize:       line.Maximize(),
		IconMinimize:       line.Minimize(),
		IconAlertCircle:    line.CircleAlert(),
		IconLock:           line.Lock(),
		IconExpandAll:      line.ChevronsUpDown(),
		IconCollapseAll:    line.ChevronsDownUp(),
		IconPlus:           line.Plus(),
		IconMinus:          line.Minus(),
		IconFileText:       line.FileText(),
		IconTrash2:         line.Trash(),
		IconCheck:          line.Check(),
		IconColumns2:       line.Columns2(),
		IconRows2:          line.Rows(),
		IconImage:          line.Image(),
		IconGitCommit:      line.GitCommit(),
		IconKanban:         line.Kanban(),
		IconMore:           line.MoreHorizontal(),
		IconArchive:        line.Archive(),
		IconLink:           line.Link2(),
		IconMessage:        line.MessageSquareText(),
		IconTag:            line.Tag(),
		IconBot:            line.Bot(),
		IconCircle:         line.Circle(),
		IconCheckCircle2:   line.CircleCheck(),
		IconFolderGit:      line.FolderGit(),
		IconPencil:         line.Pencil(),
		IconGripVertical:   line.GripVertical(),
		IconCalendar:       line.Calendar(),
		IconChevronLeft:    line.ChevronLeft(),
		IconChevronRight:   line.ChevronRight(),
		IconFlag:           line.Flag(),
		IconContainer:      line.Cube(),
		IconStar:           line.Star(),
		IconPin:            line.Pin(),
		IconRotateCcw:      line.RotateCcw(),
		IconArrowUpDown:    line.ArrowUpDown(),
		IconRingSettings:   line.Settings(),
	}

	kubaiLayeredMap = map[*ui.SVG]*kubai.Icon{
		IconFolder:       kubai.Folder(),
		IconFolderPlus:   kubai.FolderPlus(),
		IconHome:         kubai.Home(),
		IconDownload:     kubai.Download(),
		IconSearch:       kubai.Search(),
		IconCopy:         kubai.Copy(),
		IconLock:         kubai.Lock(),
		IconTrash2:       kubai.Trash(),
		IconImage:        kubai.Image(),
		IconArchive:      kubai.Archive(),
		IconLink:         kubai.Link(),
		IconCalendar:     kubai.Calendar(),
		IconFlag:         kubai.Flag(),
		IconContainer:    kubai.Cube(),
		IconStar:         kubai.Star(),
		IconPin:          kubai.Pin(),
		IconHistory:      kubai.History(),
		IconAlertCircle:  kubai.CircleAlert(),
		IconFileText:     kubai.FileText(),
		IconColumns2:     kubai.Columns(),
		IconRows2:        kubai.Rows(),
		IconKanban:       kubai.Kanban(),
		IconRingSettings: kubai.Settings(),
		IconGitBranch:    kubai.GitBranch(),
		IconGitCommit:    kubai.GitCommit(),
		IconGitCompare:   kubai.GitCompare(),
		IconList:         kubai.List(),
		IconBot:          kubai.Bot(),
		IconTag:          kubai.Tag(),
		IconMessage:      kubai.MessageSquare(),
		IconCircle:       kubai.Circle(),
		IconCheckCircle2: kubai.CircleCheck(),
		IconPencil:       kubai.Pencil(),
		IconRotateCcw:    kubai.RotateCcw(),
		IconOpenTab:      kubai.ExternalLink(),
		IconFolderGit:    kubai.FolderOpen(),
	}

	kubaiDuotoneMap = map[*ui.SVG]*duotone.Icon{
		IconFolder:       duotone.Folder(),
		IconFolderPlus:   duotone.FolderPlus(),
		IconHome:         duotone.Home(),
		IconDownload:     duotone.Download(),
		IconUpload:       duotone.Upload(),
		IconSearch:       duotone.Search(),
		IconCopy:         duotone.Copy(),
		IconLock:         duotone.Lock(),
		IconTrash2:       duotone.Trash(),
		IconImage:        duotone.Image(),
		IconArchive:      duotone.Archive(),
		IconLink:         duotone.Link(),
		IconCalendar:     duotone.Calendar(),
		IconFlag:         duotone.Flag(),
		IconContainer:    duotone.Cube(),
		IconStar:         duotone.Star(),
		IconPin:          duotone.Pin(),
		IconHistory:      duotone.History(),
		IconAlertCircle:  duotone.CircleAlert(),
		IconFileText:     duotone.FileText(),
		IconColumns2:     duotone.Columns(),
		IconRows2:        duotone.Rows(),
		IconKanban:       duotone.Kanban(),
		IconRingSettings: duotone.Settings(),
		IconGitBranch:    duotone.GitBranch(),
		IconGitCommit:    duotone.GitCommit(),
		IconGitCompare:   duotone.GitCompare(),
		IconList:         duotone.List(),
		IconMessage:      duotone.MessageSquare(),
		IconPencil:       duotone.Pencil(),
		IconRotateCcw:    duotone.RotateCcw(),
		IconPanelLeft:    duotone.PanelLeftClose(),
		IconPanelBottom:  duotone.PanelBottom(),
		IconMaximize:     duotone.Maximize(),
		IconMinimize:     duotone.Minimize(),
		IconMore:         duotone.MoreHorizontal(),
		IconTag:          duotone.Tag(),
		IconOpenTab:      duotone.ExternalLink(),
		IconFolderGit:    duotone.FolderOpen(),
	}
}

// RenderActionIcon renders a crisp Kubai line icon for toolbar buttons,
// falling back to ui.Icon for app-specific SVGs (e.g. IconTreeRings).
func RenderActionIcon(icon *ui.SVG, size float32, color style.Color, hovered func() bool) ui.Element {
	if li, ok := kubaiLineMap[icon]; ok {
		return li.View(line.Options{
			Size:        size,
			Color:       color,
			StrokeWidth: 1.75,
			Variant:     line.Outline,
			HoveredFn:   hovered,
		})
	}
	return ui.Icon(icon).Style(style.Width(size), style.Height(size), style.TextColor(color))
}

// RenderEmptyIcon renders a soft layered Kubai icon for empty states,
// falling back to ui.Icon when no layered counterpart is mapped.
func RenderEmptyIcon(icon *ui.SVG, size float32) ui.Element {
	if ki, ok := kubaiLayeredMap[icon]; ok {
		return ki.View(kubai.Options{
			Size:    size,
			Color:   style.Palette.Accent,
			Variant: kubai.Soft,
		})
	}
	return ui.Icon(icon).Style(style.Width(size), style.Height(size), style.TextColor(style.Palette.TextMuted.Alpha(0.5)))
}

// RenderDuotoneIcon renders a Kubai duotone icon for sidebar and settings navigation,
// falling back to RenderActionIcon when no duotone counterpart is mapped.
func RenderDuotoneIcon(icon *ui.SVG, size float32, color style.Color, hovered func() bool) ui.Element {
	if di, ok := kubaiDuotoneMap[icon]; ok {
		return di.View(duotone.Options{
			Size:      size,
			Color:     color,
			HoveredFn: hovered,
		})
	}
	return RenderActionIcon(icon, size, color, hovered)
}

// ChromeDuotoneButton builds a top-bar / sidebar primary chrome button using
// a duotone Kubai icon whose hover motion follows the whole button.
func ChromeDuotoneButton(key, name string, icon *ui.SVG, active bool) ui.Element {
	b := ui.ButtonBase().Key(key).Label(i18n.Tr(name)).Tooltip(i18n.Tr(name))
	hovered := ui.NewSignal(false)
	b.OnHover(hovered.Set)
	fg := style.Palette.Text
	if active {
		b.Style(style.Background(style.Palette.Accent.Alpha(0.12)))
		fg = style.Palette.Accent
	}
	styleIconButton(b, 26)
	return b.Children(func() {
		RenderDuotoneIcon(icon, 16, fg, hovered.Peek)
	})
}

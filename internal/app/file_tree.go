package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fileTree struct {
	roots []string
	nodes map[string]fileTreeNode
	kids  map[string][]string
}

type fileTreeNode struct {
	name string
	dir  bool
	file int
	// section 非 sideNone 时这一行是分组标题（已暂存 / 未暂存），不是目录。
	section fileSide
}

type rawFileNode struct {
	key   string
	name  string
	file  int
	kids  []*rawFileNode
	index map[string]int

	section fileSide
}

func slashPath(p string) string {
	return strings.Trim(p, "/")
}

// sectionKey 是分组标题在树里的键。路径里不会有 NUL，所以不会撞上真实文件。
func sectionKey(side fileSide) string {
	return "\x00" + side.key()
}

// treeKey 是文件在树里的键。未提交改动两侧都有改动时按侧分开，同名文件在两组里各是一行；
// 不分组时树里没有分组节点，键就是路径。
func (f fileChange) treeKey(grouped bool) string {
	if f.side == sideNone || !grouped {
		return slashPath(f.path)
	}
	return sectionKey(f.side) + "/" + slashPath(f.path)
}

func (n *rawFileNode) child(key, name string, file int) *rawFileNode {
	k := key
	if file < 0 {
		k += "/"
	}
	if i, ok := n.index[k]; ok {
		return n.kids[i]
	}
	ch := &rawFileNode{key: key, name: name, file: file, index: map[string]int{}}
	n.index[k] = len(n.kids)
	n.kids = append(n.kids, ch)
	return ch
}

func (n *rawFileNode) compact() {
	for _, ch := range n.kids {
		ch.compact()
	}
	// 分组标题不能被压进它下面的目录里。
	if n.file >= 0 || n.section != sideNone {
		return
	}
	for len(n.kids) == 1 && n.kids[0].file < 0 {
		ch := n.kids[0]
		n.key = n.key + "/" + ch.key
		n.name = n.name + "/" + ch.name
		n.kids = ch.kids
		n.index = ch.index
	}
}

func (n *rawFileNode) sort() {
	for _, ch := range n.kids {
		ch.sort()
	}
	if len(n.kids) < 2 || n.kids[0].section != sideNone {
		return
	}
	slices.SortStableFunc(n.kids, func(a, b *rawFileNode) int {
		aDir, bDir := a.file < 0, b.file < 0
		if aDir != bDir {
			if aDir {
				return -1
			}
			return 1
		}
		if c := strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); c != 0 {
			return c
		}
		return strings.Compare(a.name, b.name)
	})
}

func (n *rawFileNode) emit(parentKey string, tree *fileTree) string {
	key := n.key
	if parentKey != "" {
		key = parentKey + "/" + n.key
	}
	// A diff can contain both a deleted file and a new directory at this path.
	k := key
	if n.file < 0 {
		k += "/"
	}
	tree.nodes[k] = fileTreeNode{name: n.name, dir: n.file < 0, file: n.file, section: n.section}
	if n.file >= 0 {
		return k
	}
	kids := make([]string, 0, len(n.kids))
	for _, ch := range n.kids {
		kids = append(kids, ch.emit(key, tree))
	}
	tree.kids[k] = kids
	return k
}

// addFileNode 把一个文件挂到树里。nested 为 true 时按路径拆成目录层，
// 否则整条路径就是一个节点（列表视图的树只有分组标题这一层）。
func addFileNode(root *rawFileNode, files []fileChange, idx int, nested bool) {
	if idx < 0 || idx >= len(files) {
		return
	}
	path := slashPath(files[idx].path)
	if !nested {
		root.child(path, path, idx)
		return
	}
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		return
	}
	n := root
	for _, part := range parts[:len(parts)-1] {
		if part == "" || part == "." {
			continue
		}
		n = n.child(part, part, -1)
	}
	name := parts[len(parts)-1]
	if name == "" || name == "." {
		return
	}
	n.child(name, name, idx)
}

func buildFilteredFileTree(files []fileChange, indices []int, nested bool) fileTree {
	root := &rawFileNode{file: -1, index: map[string]int{}}
	// 只剩一侧时不建分组层，树里的文件直接挂在根上。分组看仓库状态、不看筛选：
	// 否则筛到只剩一侧的文件时，树会马上改结构。
	grouped := groupFileSides(files)
	if !grouped {
		for _, idx := range indices {
			addFileNode(root, files, idx, nested)
		}
	} else {
		for _, side := range []fileSide{sideConflict, sideStaged, sideUnstaged, sideUntracked} {
			var section *rawFileNode
			for _, idx := range indices {
				if idx < 0 || idx >= len(files) || files[idx].side != side {
					continue
				}
				if section == nil {
					section = root.child(sectionKey(side), "", -1)
					section.section = side
				}
				addFileNode(section, files, idx, nested)
			}
		}
	}
	for _, ch := range root.kids {
		ch.compact()
	}
	if nested {
		root.sort()
	}
	tree := fileTree{nodes: map[string]fileTreeNode{}, kids: map[string][]string{}}
	for _, ch := range root.kids {
		tree.roots = append(tree.roots, ch.emit("", &tree))
	}
	return tree
}

func (t fileTree) children(key string) []string {
	return t.kids[key]
}

// TODO(mygo 1.0): ui.Selection is gone: a multiple selection is a *ui.Set[K] (ui.NewSet[K]()) given to the collection's .SelectMany, one row a *ui.Signal[K] given to .Select
func (t fileTree) rowOf(key string, open *ui.Set[string]) int {
	row := 0
	var walk func([]string) int
	walk = func(items []string) int {
		for _, item := range items {
			if item == key {
				return row
			}
			row++
			if kids := t.kids[item]; kids != nil && open.PeekHas(item) {
				if found := walk(kids); found >= 0 {
					return found
				}
			}
		}
		return -1
	}
	return walk(t.roots)
}

// File lists are replaced as a unit; compute their structural key only on replacement.
func fileSetKey(files []fileChange) string {
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f.status)
		b.WriteByte(0)
		b.WriteString(f.path)
		b.WriteByte(0)
		b.WriteString(f.oldPath)
		b.WriteByte(0)
		b.WriteString(f.side.key())
		b.WriteByte(0)
	}
	return b.String()
}

type fileRowsCache struct {
	files      []fileChange
	filter     string
	unreadOnly bool
	reviewRev  uint64
	indices    []int
	rows       []fileListRow
	rowByFile  []int // Row index plus one. Zero means filtered out.
}

// File lists are immutable after installation. The backing slice identifies the version.
func sameFileList(a, b []fileChange) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

func (t *repoTab) filteredFileIndices() []int {
	c := &t.fileRows
	rev := t.reviewRevision()
	if sameFileList(c.files, t.compareFiles) && c.filter == t.fileFilter && c.unreadOnly == t.fileUnreadOnly && (!t.fileUnreadOnly || c.reviewRev == rev) {
		return c.indices
	}
	*c = fileRowsCache{files: t.compareFiles, filter: t.fileFilter, unreadOnly: t.fileUnreadOnly, reviewRev: rev}
	filter := strings.ToLower(strings.TrimSpace(t.fileFilter))
	if filter == "" && !t.fileUnreadOnly {
		c.indices = make([]int, len(t.compareFiles))
		for i := range t.compareFiles {
			c.indices[i] = i
		}
		return c.indices
	}
	for i, f := range t.compareFiles {
		if t.fileUnreadOnly && t.fileViewed(f.rowKey()) {
			continue
		}
		if filter == "" || strings.Contains(strings.ToLower(f.path), filter) || (f.oldPath != "" && strings.Contains(strings.ToLower(f.oldPath), filter)) {
			c.indices = append(c.indices, i)
		}
	}
	return c.indices
}

func (t *repoTab) resetFileTree() {
	// TODO(mygo 1.0): ui.OutlineState is gone: ui.Tree and ui.OutlineTable take the items, a key and their children; what is open is .Expanded(set), a *ui.Set of keys
	t.fileOutline = newFileOutlineState()
	t.fileOutlineSel = -1
	// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
	t.fileTreeScroll = nil
	t.fileTreeKey, t.fileTreeFilter = "", ""
	t.fileTreeUnread, t.fileTreeReviewRev = false, 0
	t.fileTreeInput, t.fileTreeCount = nil, 0
	t.fileTreeData = fileTree{}
}

func (t *repoTab) prepareFileTree() fileTree {
	if t.fileOutline.Open == nil {
		t.fileOutline = newFileOutlineState()
	}
	filter := strings.ToLower(strings.TrimSpace(t.fileFilter))
	rev := t.reviewRevision()
	var input *fileChange
	if len(t.compareFiles) > 0 {
		input = &t.compareFiles[0]
	}
	if t.fileTreeInput != input || t.fileTreeCount != len(t.compareFiles) || t.fileTreeFilter != filter || t.fileTreeUnread != t.fileUnreadOnly || (t.fileUnreadOnly && t.fileTreeReviewRev != rev) {
		key := fileSetKey(t.compareFiles) + "\x00" + filter
		if t.fileUnreadOnly {
			indices := t.filteredFileIndices()
			var b strings.Builder
			b.WriteString(key)
			b.WriteString("\x00unread")
			for _, idx := range indices {
				b.WriteByte('\x00')
				b.WriteString(t.compareFiles[idx].rowKey())
			}
			key = b.String()
		}
		t.fileTreeInput, t.fileTreeCount, t.fileTreeFilter = input, len(t.compareFiles), filter
		t.fileTreeUnread, t.fileTreeReviewRev = t.fileUnreadOnly, rev
		if t.fileTreeKey == key {
			return t.fileTreeData
		}
		t.fileTreeKey = key
		indices := t.filteredFileIndices()
		t.fileTreeData = buildFilteredFileTree(t.compareFiles, indices, true)
		keys := make([]string, 0, len(t.fileTreeData.kids))
		for k, n := range t.fileTreeData.nodes {
			if n.dir {
				keys = append(keys, k)
			}
		}
		t.fileOutline = newFileOutlineState(keys...)
		t.fileOutline.tree = t.fileTreeData
		t.fileOutlineSel = -1
	}
	return t.fileTreeData
}

func (t *repoTab) expandAllTree() {
	tree := t.prepareFileTree()
	for k, n := range tree.nodes {
		if n.dir {
			t.fileOutline.Open.Add(k)
		}
	}
}

func (t *repoTab) collapseAllTree() {
	t.fileOutline.Open.Clear()
}

func (t *repoTab) syncFileOutlineSel(tree fileTree) {
	t.syncFileOutlineSelDeferred(tree, nil)
}

func (t *repoTab) syncFileOutlineSelDeferred(tree fileTree, c *ui.Context) {
	if t.fileSel < 0 || t.fileSel >= len(t.compareFiles) {
		return
	}
	want := t.compareFiles[t.fileSel].treeKey(t.groupedFileSides())
	if t.fileOutlineSel >= 0 && t.fileOutlineSel < t.fileOutline.Rows() {
		cur := t.fileOutline.Item(t.fileOutlineSel)
		if cur == want {
			return
		}
		if n, ok := tree.nodes[cur]; ok && n.dir {
			return
		}
	}
	row := tree.rowOf(want, t.fileOutline.Open)
	if row >= 0 {
		t.fileOutlineSel = row
		if c != nil {
			selection := t.fileOutline.selected
			c.Post(func() {
				if t.closed || selection != t.fileOutline.selected || t.fileOutlineSel != row || t.fileSel < 0 || t.fileSel >= len(t.compareFiles) || t.compareFiles[t.fileSel].treeKey(t.groupedFileSides()) != want {
					return
				}
				selection.Set(want)
				if t.fileOutline.view != nil {
					t.fileOutline.view.ScrollTo(row, style.Alignment(0))
				}
			})
			return
		}
		t.fileOutline.selected.Set(want)
		if t.fileOutline.view != nil {
			t.fileOutline.view.ScrollTo(row, style.Alignment(0))
		}
	}
}

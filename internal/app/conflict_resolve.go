package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

type conflictChoice uint8

const (
	conflictUnresolved conflictChoice = iota
	conflictOurs
	conflictTheirs
	conflictBoth
	conflictBase
	conflictManual
)

type conflictBlock struct {
	Index      int
	MarkerLen  int
	OursLabel  string
	BaseLabel  string
	HasBase    bool
	BaseText   string
	OursText   string
	TheirsText string
	TheirsLbl  string
	Choice     conflictChoice
	ManualText string
}

type conflictDocument struct {
	Prefix     []string
	Blocks     []conflictBlock
	Parts      []string // text segments between conflict blocks (len == len(Blocks)+1)
	LineEnding string   // "\n" or "\r\n"
}

type conflictIndexStage struct {
	Present bool
	Mode    string
	OID     string
}

type conflictPathKind uint8

const (
	conflictPathMissing conflictPathKind = iota
	conflictPathRegular
	conflictPathSymlink
	conflictPathDir
	conflictPathOther
)

type conflictSnapshot struct {
	Repo          string
	RepoKey       string
	Head          [20]byte
	Unborn        bool
	Operation     string
	RelPath       string
	XY            string
	Stage1        conflictIndexStage
	Stage2        conflictIndexStage
	Stage3        conflictIndexStage
	Exists        bool
	Kind          conflictPathKind
	Perm          os.FileMode
	Size          int64
	SHA256        [32]byte
	OverLimit     bool
	SymlinkTarget string
	ParentSymlink bool
	MarkerSize    int
}

type conflictViewMode uint8

const (
	conflictModeResolved conflictViewMode = iota
	conflictModeInline                    // A: complete text conflict markers
	conflictModeDecision                  // B: structural / binary / symlink / submodule / malformed / oversized
	conflictModePending                   // C: edited marker-free regular text awaiting mark resolved
)

type conflictDecisionKind uint8

const (
	conflictDecisionNone conflictDecisionKind = iota
	conflictDecisionDU
	conflictDecisionUD
	conflictDecisionAU
	conflictDecisionUA
	conflictDecisionDD
	conflictDecisionBinary
	conflictDecisionSymlink
	conflictDecisionSubmodule
	conflictDecisionMalformed
	conflictDecisionUnsupported
)

type conflictFileSideChoice uint8

const (
	conflictFileSideOurs conflictFileSideChoice = iota + 1
	conflictFileSideTheirs
	conflictFileSideDelete
)

type conflictInspection struct {
	Snapshot      conflictSnapshot
	Mode          conflictViewMode
	DecisionKind  conflictDecisionKind
	Reason        string
	Doc           conflictDocument
	DiskText      string
	IsImage       bool
	CanKeepOurs   bool
	CanKeepTheirs bool
	CanDelete     bool
	RelatedPaths  []string
}

var (
	errConflictSnapshotStale = errors.New("文件或索引状态已变化，请重新加载后再操作")
	errConflictNestedMarkers = errors.New("检测到嵌套冲突标记，请使用外部合并工具或手动编辑")
	errConflictBrokenMarkers = errors.New("冲突标记不完整，请使用外部合并工具或手动编辑")
	errConflictHasMarkers    = errors.New("文件中仍存在冲突标记，请先处理完毕")
	errConflictNotUnmerged   = errors.New("文件已不再处于冲突状态，未保存")
	errConflictVerifyFailed  = errors.New("暂存结果与预期不一致，请刷新核对工作区与索引")
	errWorktreeHasConflicts  = errors.New("请先解决工作区冲突。")
)

// conflictSideLabels returns human-readable descriptions matching Git's actual
// ours/theirs semantics for merge, rebase, cherry-pick, and revert.
func conflictSideLabels(operation string) (oursLabel, theirsLabel string) {
	switch operation {
	case "rebase":
		// During rebase, Git checks out the target base as "ours" and replays
		// the current branch's commit as "theirs".
		return "目标分支（Rebase 基准）", "待重放提交"
	case "cherry-pick":
		return "当前更改", "拣选提交"
	case "revert":
		return "当前更改", "撤销变更"
	default:
		return "当前更改", "传入更改"
	}
}

func (s conflictSnapshot) hasUnmergedStages() bool {
	return s.Stage1.Present || s.Stage2.Present || s.Stage3.Present
}

func (s conflictSnapshot) isSymlinkStage() bool {
	return s.Stage1.Mode == "120000" || s.Stage2.Mode == "120000" || s.Stage3.Mode == "120000"
}

func (s conflictSnapshot) isSubmoduleStage() bool {
	return s.Stage1.Mode == "160000" || s.Stage2.Mode == "160000" || s.Stage3.Mode == "160000"
}

func isRegularGitMode(mode string) bool {
	return mode == "100644" || mode == "100755"
}

func conflictSnapshotMatches(a, b conflictSnapshot) bool {
	return a.RepoKey == b.RepoKey &&
		a.Head == b.Head &&
		a.Unborn == b.Unborn &&
		a.Operation == b.Operation &&
		a.RelPath == b.RelPath &&
		a.XY == b.XY && a.MarkerSize == b.MarkerSize &&
		a.Stage1 == b.Stage1 &&
		a.Stage2 == b.Stage2 &&
		a.Stage3 == b.Stage3 &&
		a.Exists == b.Exists &&
		a.Kind == b.Kind &&
		a.Perm == b.Perm &&
		a.Size == b.Size &&
		a.SHA256 == b.SHA256 &&
		a.OverLimit == b.OverLimit &&
		a.SymlinkTarget == b.SymlinkTarget &&
		a.ParentSymlink == b.ParentSymlink
}

func conflictIndexStagesEqual(a, b conflictSnapshot) bool {
	return a.RepoKey == b.RepoKey &&
		a.Head == b.Head &&
		a.Unborn == b.Unborn &&
		a.Operation == b.Operation &&
		a.RelPath == b.RelPath &&
		a.XY == b.XY && a.MarkerSize == b.MarkerSize &&
		a.Stage1 == b.Stage1 &&
		a.Stage2 == b.Stage2 &&
		a.Stage3 == b.Stage3
}

// Recognize standard markers and the repository's conflict-marker-size, including short markers.
func matchConflictMarkerLine(trimmed string, size int) (ch byte, length int, label string, ok bool) {
	if len(trimmed) == 0 {
		return 0, 0, "", false
	}
	c := trimmed[0]
	if c != '<' && c != '|' && c != '=' && c != '>' {
		return 0, 0, "", false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 7 && n != size {
		return 0, 0, "", false
	}
	rest := trimmed[n:]
	if c == '=' {
		if rest != "" {
			return 0, 0, "", false
		}
		return c, n, "", true
	}
	if rest != "" && rest[0] != ' ' {
		return 0, 0, "", false
	}
	return c, n, strings.TrimSpace(rest), true
}

func hasConflictMarkers(content string) bool { return hasMarkersOfSize(content, 0) }
func hasMarkersOfSize(content string, size int) bool {
	for _, raw := range strings.Split(content, "\n") {
		trimmed := strings.TrimSuffix(raw, "\r")
		if _, _, _, ok := matchConflictMarkerLine(trimmed, size); ok {
			return true
		}
	}
	return false
}

func detectLineEnding(text string) string {
	crlf := strings.Count(text, "\r\n")
	lf := strings.Count(text, "\n") - crlf
	if crlf > 0 && crlf >= lf {
		return "\r\n"
	}
	return "\n"
}

func normalizeLineEnding(text, eol string) string {
	if eol == "" {
		eol = "\n"
	}
	unified := strings.ReplaceAll(text, "\r\n", "\n")
	if eol == "\r\n" {
		return strings.ReplaceAll(unified, "\n", "\r\n")
	}
	return unified
}

func parseConflictDocument(content []byte) (conflictDocument, error) {
	return parseConflictWithSize(content, 0)
}

func parseConflictWithSize(content []byte, size int) (conflictDocument, error) {
	if bytes.IndexByte(content, 0) >= 0 {
		return conflictDocument{}, errors.New("二进制文件冲突请使用外部合并工具")
	}
	if !utf8.Valid(content) {
		return conflictDocument{}, errors.New("文件编码不是有效 UTF-8，请使用外部合并工具")
	}
	text := string(content)
	doc := conflictDocument{
		LineEnding: detectLineEnding(text),
	}
	lines := strings.SplitAfter(text, "\n")
	var cur strings.Builder
	var block conflictBlock
	state := 0 // 0=normal, 1=ours, 2=base, 3=theirs
	openLen := 0
	var ours, base, theirs strings.Builder
	for _, raw := range lines {
		trimmed := strings.TrimRight(raw, "\r\n")
		ch, mLen, label, isMarker := matchConflictMarkerLine(trimmed, size)
		switch state {
		case 0:
			if isMarker {
				if ch == '<' {
					doc.Parts = append(doc.Parts, cur.String())
					cur.Reset()
					block = conflictBlock{
						Index:     len(doc.Blocks),
						MarkerLen: mLen,
						OursLabel: label,
					}
					openLen = mLen
					ours.Reset()
					base.Reset()
					theirs.Reset()
					state = 1
					continue
				}
				// Stray closing/middle marker outside a conflict block.
				return conflictDocument{}, errConflictBrokenMarkers
			}
			cur.WriteString(raw)
		case 1:
			if isMarker && ch == '<' && mLen >= openLen {
				return conflictDocument{}, errConflictNestedMarkers
			}
			if isMarker && ch == '|' && mLen == openLen {
				block.HasBase = true
				block.BaseLabel = label
				state = 2
			} else if isMarker && ch == '=' && mLen == openLen {
				state = 3
			} else if isMarker && ch == '>' && mLen == openLen {
				return conflictDocument{}, errConflictBrokenMarkers
			} else {
				ours.WriteString(raw)
			}
		case 2:
			if isMarker && ch == '<' && mLen >= openLen {
				return conflictDocument{}, errConflictNestedMarkers
			}
			if isMarker && ch == '=' && mLen == openLen {
				state = 3
			} else if isMarker && (ch == '|' || ch == '>') && mLen == openLen {
				return conflictDocument{}, errConflictBrokenMarkers
			} else {
				base.WriteString(raw)
			}
		case 3:
			if isMarker && ch == '<' && mLen >= openLen {
				return conflictDocument{}, errConflictNestedMarkers
			}
			if isMarker && ch == '>' && mLen == openLen {
				block.OursText = ours.String()
				block.BaseText = base.String()
				block.TheirsText = theirs.String()
				block.TheirsLbl = label
				doc.Blocks = append(doc.Blocks, block)
				state = 0
				openLen = 0
			} else if isMarker && (ch == '|' || ch == '=') && mLen == openLen {
				return conflictDocument{}, errConflictBrokenMarkers
			} else {
				theirs.WriteString(raw)
			}
		}
	}
	if state != 0 {
		return conflictDocument{}, errConflictBrokenMarkers
	}
	doc.Parts = append(doc.Parts, cur.String())
	return doc, nil
}

func joinConflictBoth(ours, theirs, eol string) string {
	if eol == "" {
		eol = "\n"
	}
	if ours == "" {
		return theirs
	}
	if theirs == "" {
		return ours
	}
	if !strings.HasSuffix(ours, "\n") {
		return ours + eol + theirs
	}
	return ours + theirs
}

// renderResolvedConflict renders the document and reports how many blocks remain unresolved.
func renderResolvedConflict(doc conflictDocument) (result string, unresolved int) {
	eol := doc.LineEnding
	if eol == "" {
		eol = "\n"
	}
	var b strings.Builder
	for i, blk := range doc.Blocks {
		if i < len(doc.Parts) {
			b.WriteString(doc.Parts[i])
		}
		switch blk.Choice {
		case conflictOurs:
			b.WriteString(blk.OursText)
		case conflictTheirs:
			b.WriteString(blk.TheirsText)
		case conflictBoth:
			b.WriteString(joinConflictBoth(blk.OursText, blk.TheirsText, eol))
		case conflictBase:
			b.WriteString(blk.BaseText)
		case conflictManual:
			b.WriteString(normalizeLineEnding(blk.ManualText, eol))
		default:
			unresolved++
			mLen := blk.MarkerLen
			if mLen <= 0 {
				mLen = 7
			}
			openMark := strings.Repeat("<", mLen)
			baseMark := strings.Repeat("|", mLen)
			eqMark := strings.Repeat("=", mLen)
			closeMark := strings.Repeat(">", mLen)
			if blk.OursLabel != "" {
				b.WriteString(openMark + " " + blk.OursLabel + eol)
			} else {
				b.WriteString(openMark + eol)
			}
			b.WriteString(blk.OursText)
			if blk.OursText != "" && !strings.HasSuffix(blk.OursText, "\n") {
				b.WriteString(eol)
			}
			if blk.HasBase || blk.BaseText != "" {
				if blk.BaseLabel != "" {
					b.WriteString(baseMark + " " + blk.BaseLabel + eol)
				} else {
					b.WriteString(baseMark + eol)
				}
				b.WriteString(blk.BaseText)
				if blk.BaseText != "" && !strings.HasSuffix(blk.BaseText, "\n") {
					b.WriteString(eol)
				}
			}
			b.WriteString(eqMark + eol)
			b.WriteString(blk.TheirsText)
			if blk.TheirsText != "" && !strings.HasSuffix(blk.TheirsText, "\n") {
				b.WriteString(eol)
			}
			if blk.TheirsLbl != "" {
				b.WriteString(closeMark + " " + blk.TheirsLbl + eol)
			} else {
				b.WriteString(closeMark + eol)
			}
		}
	}
	if len(doc.Parts) > len(doc.Blocks) {
		b.WriteString(doc.Parts[len(doc.Blocks)])
	}
	return b.String(), unresolved
}

func conflictFileTarget(repo, filePath string) (string, error) {
	if strings.ContainsRune(filePath, 0) {
		return "", errors.New("路径超出仓库")
	}
	clean := filepath.Clean(filepath.FromSlash(filePath))
	if clean == "." || clean == "" || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || clean == ".." {
		return "", errors.New("路径超出仓库")
	}
	base, err := filepath.Abs(repo)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(filepath.Join(base, clean))
	if err != nil {
		return "", err
	}
	if !pathWithinBase(base, abs) {
		return "", errors.New("路径超出仓库")
	}
	return abs, nil
}

// hasSymlinkParent reports whether any parent directory component between repo
// and abs (exclusive of repo and abs itself) is a symlink.
func hasSymlinkParent(repo, relPath string) (bool, error) {
	clean := filepath.Clean(filepath.FromSlash(relPath))
	dir := filepath.Dir(clean)
	if dir == "." || dir == "" {
		return false, nil
	}
	parts := strings.Split(dir, string(filepath.Separator))
	cur := repo
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return false, nil
			}
			return false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true, nil
		}
	}
	return false, nil
}

func hasUnmergedEntries(ctx context.Context, dir string) (bool, error) {
	out, err := runGit(ctx, dir, "--no-optional-locks", "ls-files", "-u", "-z")
	if err != nil {
		return false, err
	}
	return len(bytes.TrimSpace(out)) > 0, nil
}

func isFileInConflict(ctx context.Context, repo, filePath string) (bool, error) {
	out, err := runGit(ctx, repo, "--no-optional-locks", "--literal-pathspecs", "ls-files", "-u", "-z", "--", filePath)
	if err != nil {
		return false, err
	}
	return len(bytes.TrimSpace(out)) > 0, nil
}

func parseUnmergedStages(raw []byte, targetPath string) (s1, s2, s3 conflictIndexStage) {
	for _, rec := range bytes.Split(raw, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, p, ok := strings.Cut(string(rec), "\t")
		if !ok || p != targetPath {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 3 {
			continue
		}
		st := conflictIndexStage{Present: true, Mode: fields[0], OID: fields[1]}
		switch fields[2] {
		case "1":
			s1 = st
		case "2":
			s2 = st
		case "3":
			s3 = st
		}
	}
	return s1, s2, s3
}

func readStage0Entry(ctx context.Context, repo, relPath string) (conflictIndexStage, error) {
	raw, err := runGit(ctx, repo, "--no-optional-locks", "--literal-pathspecs", "ls-files", "--stage", "-z", "--", relPath)
	if err != nil {
		return conflictIndexStage{}, err
	}
	for _, rec := range bytes.Split(raw, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, p, ok := strings.Cut(string(rec), "\t")
		if !ok || p != relPath {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 3 {
			continue
		}
		if fields[2] == "0" {
			return conflictIndexStage{Present: true, Mode: fields[0], OID: fields[1]}, nil
		}
	}
	return conflictIndexStage{}, nil
}

func resolveHeadOrUnborn(ctx context.Context, repo string) (head [20]byte, unborn bool, err error) {
	h, err := resolveCommit(ctx, repo, "HEAD")
	if err == nil {
		return h, false, nil
	}
	ref, refErr := runGit(ctx, repo, "symbolic-ref", "-q", "HEAD")
	if refErr != nil {
		return zeroHash, false, err
	}
	refs, refErr := runGit(ctx, repo, "for-each-ref", "--format=%(refname)", strings.TrimSpace(string(ref)))
	if refErr != nil || len(bytes.TrimSpace(refs)) > 0 {
		return zeroHash, false, err
	}
	return zeroHash, true, nil
}

func readPorcelainXY(ctx context.Context, repo, relPath string) (string, error) {
	raw, err := runGit(ctx, repo, "--no-optional-locks", "--literal-pathspecs", "status", "--porcelain=v1", "-z", "--untracked-files=normal", "--", relPath)
	if err != nil {
		return "", err
	}
	for _, f := range parsePorcelainZ(raw) {
		if f.path == relPath {
			return string([]byte{f.indexStatus, f.workStatus}), nil
		}
	}
	return "", nil
}

func captureConflictSnapshot(ctx context.Context, repo, filePath string) (conflictSnapshot, error) {
	return readConflictSnapshot(ctx, repo, filePath, nil)
}

// Optionally keep the bounded text bytes from the same read that produced the digest.
func readConflictSnapshot(ctx context.Context, repo, filePath string, content *[]byte) (conflictSnapshot, error) {
	var abs, relPath string
	var err error
	if isDockerRepoPath(repo) {
		relPath, err = safeRepoRelPath(filePath)
	} else {
		abs, err = conflictFileTarget(repo, filePath)
		relPath = filepath.ToSlash(filepath.Clean(filepath.FromSlash(filePath)))
	}
	if err != nil {
		return conflictSnapshot{}, err
	}
	head, unborn, err := resolveHeadOrUnborn(ctx, repo)
	if err != nil {
		return conflictSnapshot{}, fmt.Errorf("读取 HEAD 失败：%w", err)
	}
	op, err := operationState(ctx, repo)
	if err != nil {
		return conflictSnapshot{}, fmt.Errorf("读取操作状态失败：%w", err)
	}
	unmergedRaw, err := runGit(ctx, repo, "--no-optional-locks", "--literal-pathspecs", "ls-files", "-u", "-z", "--", relPath)
	if err != nil {
		return conflictSnapshot{}, fmt.Errorf("读取索引冲突阶段失败：%w", err)
	}
	s1, s2, s3 := parseUnmergedStages(unmergedRaw, relPath)
	xy, err := readPorcelainXY(ctx, repo, relPath)
	if err != nil {
		return conflictSnapshot{}, fmt.Errorf("读取工作区状态失败：%w", err)
	}
	snap := conflictSnapshot{
		Repo:      repo,
		RepoKey:   canonicalWorktreeKey(repo),
		Head:      head,
		Unborn:    unborn,
		Operation: op,
		RelPath:   relPath,
		XY:        xy,
		Stage1:    s1,
		Stage2:    s2,
		Stage3:    s3,
	}
	if snap.hasUnmergedStages() {
		raw, err := runGit(ctx, repo, "check-attr", "-z", "conflict-marker-size", "--", relPath)
		if err != nil {
			return conflictSnapshot{}, err
		}
		fields := bytes.Split(raw, []byte{0})
		if len(fields) >= 3 {
			snap.MarkerSize, _ = strconv.Atoi(string(fields[2]))
		}
	}
	if isDockerRepoPath(repo) {
		meta, err := dockerStatOne(ctx, repo, relPath)
		if err != nil {
			return conflictSnapshot{}, err
		}
		snap.Exists = meta.present()
		snap.Size = meta.size
		switch meta.kind {
		case 'F':
			snap.Kind = conflictPathRegular
			data, note, err := dockerReadPath(ctx, repo, relPath)
			if err != nil {
				return conflictSnapshot{}, err
			}
			snap.OverLimit = note != ""
			snap.SHA256 = sha256.Sum256(data)
			if content != nil {
				*content = data
			}
		case 'L':
			snap.Kind = conflictPathSymlink
		case 'D':
			snap.Kind = conflictPathDir
		case 'M':
			snap.Kind = conflictPathOther
		}
		return snap, nil
	}
	snap.ParentSymlink, err = hasSymlinkParent(repo, relPath)
	if err != nil {
		return conflictSnapshot{}, err
	}
	if snap.ParentSymlink {
		return snap, nil
	}
	info, err := os.Lstat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			snap.Exists = false
			snap.Kind = conflictPathMissing
			return snap, nil
		}
		return conflictSnapshot{}, err
	}
	snap.Exists = true
	snap.Perm = info.Mode().Perm()
	snap.Size = info.Size()
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		snap.Kind = conflictPathSymlink
		if target, lerr := os.Readlink(abs); lerr == nil {
			snap.SymlinkTarget = target
		}
	case info.IsDir():
		snap.Kind = conflictPathDir
	case info.Mode().IsRegular():
		snap.Kind = conflictPathRegular
		limit := int64(maxDiffBytes)
		if isImageFile(relPath) {
			limit = 32 << 20
		}
		f, err := os.Open(abs)
		if err != nil {
			return conflictSnapshot{}, err
		}
		defer f.Close()
		h := sha256.New()
		var buf bytes.Buffer
		var dst io.Writer = h
		if content != nil && info.Size() <= limit && !isImageFile(relPath) {
			dst = io.MultiWriter(h, &buf)
		}
		n, err := io.Copy(dst, io.LimitReader(f, info.Size()+1))
		if err != nil {
			return conflictSnapshot{}, err
		}
		if n != info.Size() {
			return conflictSnapshot{}, errConflictSnapshotStale
		}
		snap.OverLimit = n > limit
		if content != nil {
			*content = buf.Bytes()
		}
		copy(snap.SHA256[:], h.Sum(nil))
	default:
		snap.Kind = conflictPathOther
	}
	return snap, nil
}

// inspectConflictFile loads a conflicted file's snapshot and classifies it into
// Mode A (inline text), Mode B (decision card / fallback), Mode C (edited pending mark),
// or Resolved.
func inspectConflictFile(ctx context.Context, repo, filePath string) (conflictInspection, error) {
	var content []byte
	snap, err := readConflictSnapshot(ctx, repo, filePath, &content)
	if err != nil {
		return conflictInspection{}, err
	}
	res := conflictInspection{
		Snapshot: snap,
		IsImage:  isImageFile(snap.RelPath),
	}
	if !snap.hasUnmergedStages() {
		res.Mode = conflictModeResolved
		return res, nil
	}
	// Special types take precedence over XY table.
	if snap.ParentSymlink || snap.Kind == conflictPathSymlink || snap.isSymlinkStage() {
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionSymlink
		res.Reason = "路径为符号链接，首版仅支持外部处理"
		return res, nil
	}
	if snap.isSubmoduleStage() || snap.Kind == conflictPathDir {
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionSubmodule
		res.Reason = "子模块或目录冲突，首版仅支持外部处理"
		return res, nil
	}
	if snap.Kind == conflictPathOther {
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionUnsupported
		res.Reason = "路径不是普通文件，请使用外部合并工具处理"
		return res, nil
	}

	// Check related unmerged paths for AU/UA/DD rename ambiguity.
	related := findRelatedUnmergedPaths(ctx, repo, snap)
	res.RelatedPaths = related

	switch snap.XY {
	case "DU":
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionDU
		res.Reason = "当前侧已删除，传入侧修改了此文件"
		res.CanKeepTheirs = snap.Stage3.Present && isRegularGitMode(snap.Stage3.Mode)
		res.CanDelete = true
		return res, nil
	case "UD":
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionUD
		res.Reason = "当前侧修改了此文件，传入侧已删除"
		res.CanKeepOurs = snap.Stage2.Present && isRegularGitMode(snap.Stage2.Mode)
		res.CanDelete = true
		return res, nil
	case "AU":
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionAU
		if len(related) > 0 {
			res.Reason = "仅当前侧新增，且存在关联冲突路径，请使用外部合并工具处理"
		} else {
			res.Reason = "仅当前侧新增了此文件"
			res.CanKeepOurs = snap.Stage2.Present && isRegularGitMode(snap.Stage2.Mode)
		}
		return res, nil
	case "UA":
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionUA
		if len(related) > 0 {
			res.Reason = "仅传入侧新增，且存在关联冲突路径，请使用外部合并工具处理"
		} else {
			res.Reason = "仅传入侧新增了此文件"
			res.CanKeepTheirs = snap.Stage3.Present && isRegularGitMode(snap.Stage3.Mode)
		}
		return res, nil
	case "DD":
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionDD
		if len(related) > 0 {
			res.Reason = "双方均删除，但存在关联冲突路径，请使用外部合并工具处理"
		} else {
			res.Reason = "双方均删除了此文件"
			res.CanDelete = true
		}
		return res, nil
	}

	// UU / AA or remaining regular file conflicts.
	if !snap.Exists || snap.Kind != conflictPathRegular {
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionUnsupported
		res.Reason = "工作区文件缺失或不是普通文件，请重新加载或使用外部合并工具"
		res.CanKeepOurs = snap.Stage2.Present && isRegularGitMode(snap.Stage2.Mode)
		res.CanKeepTheirs = snap.Stage3.Present && isRegularGitMode(snap.Stage3.Mode)
		return res, nil
	}
	if snap.OverLimit {
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionUnsupported
		res.Reason = fmt.Sprintf("文件过大（%d 字节），请使用外部合并工具或在编辑器中打开", snap.Size)
		res.CanKeepOurs = snap.Stage2.Present && isRegularGitMode(snap.Stage2.Mode)
		res.CanKeepTheirs = snap.Stage3.Present && isRegularGitMode(snap.Stage3.Mode)
		return res, nil
	}

	if res.IsImage || bytes.IndexByte(content, 0) >= 0 {
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionBinary
		res.Reason = "无法内联编辑二进制内容"
		res.CanKeepOurs = snap.Stage2.Present && isRegularGitMode(snap.Stage2.Mode)
		res.CanKeepTheirs = snap.Stage3.Present && isRegularGitMode(snap.Stage3.Mode)
		return res, nil
	}
	if !utf8.Valid(content) {
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionUnsupported
		res.Reason = "文件编码不是有效 UTF-8，请使用外部合并工具或在编辑器中打开"
		res.CanKeepOurs = snap.Stage2.Present && isRegularGitMode(snap.Stage2.Mode)
		res.CanKeepTheirs = snap.Stage3.Present && isRegularGitMode(snap.Stage3.Mode)
		return res, nil
	}

	doc, parseErr := parseConflictWithSize(content, snap.MarkerSize)
	if parseErr != nil {
		res.Mode = conflictModeDecision
		res.DecisionKind = conflictDecisionMalformed
		res.Reason = parseErr.Error()
		return res, nil
	}
	if len(doc.Blocks) == 0 {
		// Double-check with hasConflictMarkers to ensure no stray marker slips into C.
		if hasMarkersOfSize(string(content), snap.MarkerSize) {
			res.Mode = conflictModeDecision
			res.DecisionKind = conflictDecisionMalformed
			res.Reason = errConflictBrokenMarkers.Error()
			return res, nil
		}
		res.Mode = conflictModePending
		res.DiskText = string(content)
		res.Doc = doc
		return res, nil
	}
	res.Mode = conflictModeInline
	res.Doc = doc
	return res, nil
}

// findRelatedUnmergedPaths checks whether another unmerged path shares a blob OID
// with snap's stages (typical of rename/delete or rename/add conflicts).
func findRelatedUnmergedPaths(ctx context.Context, repo string, snap conflictSnapshot) []string {
	if snap.XY != "AU" && snap.XY != "UA" && snap.XY != "DD" {
		return nil
	}
	oids := map[string]bool{}
	for _, st := range []conflictIndexStage{snap.Stage1, snap.Stage2, snap.Stage3} {
		if st.Present && st.OID != "" {
			oids[st.OID] = true
		}
	}
	if len(oids) == 0 {
		return nil
	}
	raw, err := runGit(ctx, repo, "--no-optional-locks", "ls-files", "-u", "-z")
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, rec := range bytes.Split(raw, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, p, ok := strings.Cut(string(rec), "\t")
		if !ok || p == "" || p == snap.RelPath || seen[p] {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) >= 2 && oids[fields[1]] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// resolveConflictText writes resolved text atomically after verifying the
// conflict snapshot, preserving file permissions and checking the written digest.
func resolveConflictText(ctx context.Context, snap conflictSnapshot, resolved string) ([32]byte, error) {
	var zero [32]byte
	if isDockerRepoPath(snap.Repo) {
		return zero, errors.New("容器仓库暂不支持这个操作")
	}
	if hasMarkersOfSize(resolved, snap.MarkerSize) {
		return zero, errConflictHasMarkers
	}
	cur, err := captureConflictSnapshot(ctx, snap.Repo, snap.RelPath)
	if err != nil {
		return zero, err
	}
	if !cur.hasUnmergedStages() {
		return zero, errConflictNotUnmerged
	}
	if !conflictSnapshotMatches(snap, cur) {
		return zero, errConflictSnapshotStale
	}
	if cur.ParentSymlink || cur.Kind != conflictPathRegular {
		return zero, errors.New("不是普通文件")
	}
	abs, err := conflictFileTarget(snap.Repo, snap.RelPath)
	if err != nil {
		return zero, err
	}
	perm := cur.Perm
	if perm == 0 {
		perm = 0o644
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(abs), ".xylring-conflict-*.tmp")
	if err != nil {
		return zero, err
	}
	tmpPath := tmpFile.Name()
	cleanup := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}
	if err := tmpFile.Chmod(perm); err != nil {
		cleanup()
		return zero, err
	}
	if _, err := tmpFile.WriteString(resolved); err != nil {
		cleanup()
		return zero, err
	}
	if err := tmpFile.Sync(); err != nil {
		cleanup()
		return zero, err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return zero, err
	}
	// Re-verify snapshot right before atomic rename to minimize external race window.
	reSnap, err := captureConflictSnapshot(ctx, snap.Repo, snap.RelPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return zero, err
	}
	if !reSnap.hasUnmergedStages() {
		_ = os.Remove(tmpPath)
		return zero, errConflictNotUnmerged
	}
	if !conflictSnapshotMatches(snap, reSnap) {
		_ = os.Remove(tmpPath)
		return zero, errConflictSnapshotStale
	}
	if err := os.Rename(tmpPath, abs); err != nil {
		_ = os.Remove(tmpPath)
		return zero, err
	}
	expectedDigest := sha256.Sum256([]byte(resolved))
	written, err := os.ReadFile(abs)
	if err != nil {
		return zero, err
	}
	if sha256.Sum256(written) != expectedDigest {
		return zero, errConflictSnapshotStale
	}
	return expectedDigest, nil
}

// markConflictResolved verifies unmerged stages and expected disk content,
// stages the path with `git --literal-pathspecs add -- <path>`, and verifies
// that unmerged stages are cleared and stage 0 matches the expected Git blob OID.
func markConflictResolved(ctx context.Context, snap conflictSnapshot, expectedDigest [32]byte, checkMarkers bool) error {
	if isDockerRepoPath(snap.Repo) {
		return errors.New("容器仓库暂不支持这个操作")
	}
	cur, err := captureConflictSnapshot(ctx, snap.Repo, snap.RelPath)
	if err != nil {
		return err
	}
	if !cur.hasUnmergedStages() {
		return errConflictNotUnmerged
	}
	if !conflictIndexStagesEqual(snap, cur) {
		return errConflictSnapshotStale
	}
	if cur.ParentSymlink || cur.Kind != conflictPathRegular || cur.isSymlinkStage() || cur.isSubmoduleStage() {
		return errors.New("不是普通文件")
	}
	if cur.Perm != snap.Perm || cur.SHA256 != expectedDigest {
		return errConflictSnapshotStale
	}
	abs, err := conflictFileTarget(snap.Repo, snap.RelPath)
	if err != nil {
		return err
	}
	if checkMarkers {
		if cur.OverLimit {
			return fmt.Errorf("文件过大（%d 字节），请使用外部合并工具或在编辑器中打开", cur.Size)
		}
		raw, rerr := os.ReadFile(abs)
		if rerr != nil {
			return rerr
		}
		if sha256.Sum256(raw) != expectedDigest {
			return errConflictSnapshotStale
		}
		if hasMarkersOfSize(string(raw), cur.MarkerSize) {
			return errConflictHasMarkers
		}
	}
	// Compute expected blob OID honoring Git CRLF / clean filters.
	hashOut, err := runGit(ctx, snap.Repo, "--literal-pathspecs", "hash-object", "--path="+snap.RelPath, "--", abs)
	if err != nil {
		return fmt.Errorf("计算对象摘要失败：%w", err)
	}
	expectedOID := strings.TrimSpace(string(hashOut))
	latest, err := captureConflictSnapshot(ctx, snap.Repo, snap.RelPath)
	if err != nil {
		return err
	}
	if !conflictSnapshotMatches(cur, latest) {
		return errConflictSnapshotStale
	}
	if _, err := runGit(ctx, snap.Repo, "--literal-pathspecs", "add", "--", snap.RelPath); err != nil {
		return err
	}
	inConflict, err := isFileInConflict(ctx, snap.Repo, snap.RelPath)
	if err != nil || inConflict {
		return errConflictVerifyFailed
	}
	stage0, err := readStage0Entry(ctx, snap.Repo, snap.RelPath)
	if err != nil || !stage0.Present || stage0.OID != expectedOID || !isRegularGitMode(stage0.Mode) {
		return errConflictVerifyFailed
	}
	return nil
}

// resolveConflictSide executes a whole-file side selection (ours/theirs) or
// deletion after verifying the snapshot, and verifies the resulting index state.
func resolveConflictSide(ctx context.Context, snap conflictSnapshot, side conflictFileSideChoice) error {
	if isDockerRepoPath(snap.Repo) {
		return errors.New("容器仓库暂不支持这个操作")
	}
	cur, err := captureConflictSnapshot(ctx, snap.Repo, snap.RelPath)
	if err != nil {
		return err
	}
	if !cur.hasUnmergedStages() {
		return errConflictNotUnmerged
	}
	if !conflictSnapshotMatches(snap, cur) {
		return errConflictSnapshotStale
	}
	if cur.ParentSymlink || (cur.Kind != conflictPathRegular && cur.Kind != conflictPathMissing) || cur.isSymlinkStage() || cur.isSubmoduleStage() {
		return errors.New("特殊路径类型不支持应用内写入，请使用外部合并工具")
	}
	switch side {
	case conflictFileSideOurs:
		if !cur.Stage2.Present || !isRegularGitMode(cur.Stage2.Mode) {
			return errors.New("当前侧不存在可保留的普通文件版本")
		}
		if _, err := runGit(ctx, snap.Repo, "--literal-pathspecs", "checkout", "--ours", "--", snap.RelPath); err != nil {
			return err
		}
		if _, err := runGit(ctx, snap.Repo, "--literal-pathspecs", "add", "--", snap.RelPath); err != nil {
			return err
		}
		return verifyStage0Matches(ctx, snap.Repo, snap.RelPath, cur.Stage2)
	case conflictFileSideTheirs:
		if !cur.Stage3.Present || !isRegularGitMode(cur.Stage3.Mode) {
			return errors.New("传入侧不存在可保留的普通文件版本")
		}
		if _, err := runGit(ctx, snap.Repo, "--literal-pathspecs", "checkout", "--theirs", "--", snap.RelPath); err != nil {
			return err
		}
		if _, err := runGit(ctx, snap.Repo, "--literal-pathspecs", "add", "--", snap.RelPath); err != nil {
			return err
		}
		return verifyStage0Matches(ctx, snap.Repo, snap.RelPath, cur.Stage3)
	case conflictFileSideDelete:
		if _, err := runGit(ctx, snap.Repo, "--literal-pathspecs", "rm", "-f", "--", snap.RelPath); err != nil {
			return err
		}
		inConflict, err := isFileInConflict(ctx, snap.Repo, snap.RelPath)
		if err != nil || inConflict {
			return errConflictVerifyFailed
		}
		stage0, err := readStage0Entry(ctx, snap.Repo, snap.RelPath)
		if err != nil || stage0.Present {
			return errConflictVerifyFailed
		}
		return nil
	default:
		return errors.New("未知的冲突解决动作")
	}
}

func verifyStage0Matches(ctx context.Context, repo, relPath string, expected conflictIndexStage) error {
	inConflict, err := isFileInConflict(ctx, repo, relPath)
	if err != nil || inConflict {
		return errConflictVerifyFailed
	}
	stage0, err := readStage0Entry(ctx, repo, relPath)
	if err != nil || !stage0.Present || stage0.OID != expected.OID || stage0.Mode != expected.Mode {
		return errConflictVerifyFailed
	}
	return nil
}

// saveResolvedConflict verifies the file is still in conflict and unmodified
// since it was opened, then atomically replaces it while preserving file permissions.
func saveResolvedConflict(ctx context.Context, repo, filePath string, expectedDigest [32]byte, expectedMode os.FileMode, resolved string) error {
	if hasConflictMarkers(resolved) {
		return errConflictHasMarkers
	}
	snap, err := captureConflictSnapshot(ctx, repo, filePath)
	if err != nil {
		return err
	}
	if !snap.hasUnmergedStages() {
		return errConflictNotUnmerged
	}
	if snap.ParentSymlink || snap.Kind != conflictPathRegular {
		return errors.New("不是普通文件")
	}
	if snap.SHA256 != expectedDigest {
		return errors.New("文件已被外部修改，请关闭后重新读取")
	}
	if snap.Perm == 0 && expectedMode != 0 {
		snap.Perm = expectedMode.Perm()
	}
	_, err = resolveConflictText(ctx, snap, resolved)
	return err
}

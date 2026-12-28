package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type conflictChoice uint8

const (
	conflictUnresolved conflictChoice = iota
	conflictOurs
	conflictTheirs
	conflictBoth
	conflictManual
)

type conflictBlock struct {
	Index      int
	OursLabel  string
	BaseText   string
	OursText   string
	TheirsText string
	TheirsLbl  string
	Choice     conflictChoice
	ManualText string
}

type conflictDocument struct {
	Prefix []string
	Blocks []conflictBlock
	Parts  []string // text segments between conflict blocks (len == len(Blocks)+1)
}

// conflictSideLabels returns human-readable descriptions matching Git's actual
// ours/theirs semantics for merge, rebase, and cherry-pick.
func conflictSideLabels(operation string) (oursLabel, theirsLabel string) {
	switch operation {
	case "rebase":
		// During rebase, Git checks out the target base as "ours" and replays
		// the current branch's commit as "theirs".
		return "目标分支（Rebase 基准）", "待重放提交"
	case "cherry-pick":
		return "当前分支", "拣选提交"
	default:
		return "当前分支", "合入分支"
	}
}

func hasConflictMarkers(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "<<<<<<< ") || strings.HasPrefix(line, "<<<<<<<\r") ||
			line == "<<<<<<<" || line == "=======" || line == "=======\r" ||
			strings.HasPrefix(line, ">>>>>>> ") || strings.HasPrefix(line, ">>>>>>>\r") ||
			line == ">>>>>>>" {
			return true
		}
	}
	return false
}

func parseConflictDocument(content []byte) (conflictDocument, error) {
	if bytes.IndexByte(content, 0) >= 0 {
		return conflictDocument{}, errors.New("二进制文件冲突请使用外部合并工具")
	}
	text := string(content)
	lines := strings.SplitAfter(text, "\n")
	var doc conflictDocument
	var cur strings.Builder
	var block conflictBlock
	state := 0 // 0=normal, 1=ours, 2=base, 3=theirs
	var ours, base, theirs strings.Builder
	for _, raw := range lines {
		trimmed := strings.TrimRight(raw, "\r\n")
		switch state {
		case 0:
			if trimmed == "<<<<<<<" || strings.HasPrefix(trimmed, "<<<<<<< ") {
				doc.Parts = append(doc.Parts, cur.String())
				cur.Reset()
				block = conflictBlock{
					Index:     len(doc.Blocks),
					OursLabel: strings.TrimSpace(strings.TrimPrefix(trimmed, "<<<<<<<")),
				}
				ours.Reset()
				base.Reset()
				theirs.Reset()
				state = 1
			} else {
				cur.WriteString(raw)
			}
		case 1:
			if trimmed == "|||||||" || strings.HasPrefix(trimmed, "||||||| ") {
				state = 2
			} else if trimmed == "=======" {
				state = 3
			} else {
				ours.WriteString(raw)
			}
		case 2:
			if trimmed == "=======" {
				state = 3
			} else {
				base.WriteString(raw)
			}
		case 3:
			if trimmed == ">>>>>>>" || strings.HasPrefix(trimmed, ">>>>>>> ") {
				block.OursText = ours.String()
				block.BaseText = base.String()
				block.TheirsText = theirs.String()
				block.TheirsLbl = strings.TrimSpace(strings.TrimPrefix(trimmed, ">>>>>>>"))
				doc.Blocks = append(doc.Blocks, block)
				state = 0
			} else {
				theirs.WriteString(raw)
			}
		}
	}
	if state != 0 {
		return conflictDocument{}, errors.New("冲突标记不完整，请使用外部合并工具或手动编辑")
	}
	doc.Parts = append(doc.Parts, cur.String())
	return doc, nil
}

// renderResolvedConflict renders the document and reports how many blocks remain unresolved.
func renderResolvedConflict(doc conflictDocument) (result string, unresolved int) {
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
			b.WriteString(blk.OursText)
			b.WriteString(blk.TheirsText)
		case conflictManual:
			b.WriteString(blk.ManualText)
		default:
			unresolved++
			b.WriteString("<<<<<<< " + blk.OursLabel + "\n")
			b.WriteString(blk.OursText)
			b.WriteString("=======\n")
			b.WriteString(blk.TheirsText)
			b.WriteString(">>>>>>> " + blk.TheirsLbl + "\n")
		}
	}
	if len(doc.Parts) > len(doc.Blocks) {
		b.WriteString(doc.Parts[len(doc.Blocks)])
	}
	return b.String(), unresolved
}

func conflictFileTarget(repo, filePath string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(filePath))
	if clean == "." || clean == "" || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || clean == ".." {
		return "", errors.New("路径超出仓库")
	}
	return filepath.Join(repo, clean), nil
}

func isFileInConflict(ctx context.Context, repo, filePath string) (bool, error) {
	out, err := runGit(ctx, repo, "--literal-pathspecs", "ls-files", "-u", "--", filePath)
	if err != nil {
		return false, err
	}
	return len(bytes.TrimSpace(out)) > 0, nil
}

// saveResolvedConflict verifies the file is still in conflict and unmodified
// since it was opened, then atomically replaces it while preserving file permissions.
func saveResolvedConflict(ctx context.Context, repo, filePath string, expectedDigest [32]byte, expectedMode os.FileMode, resolved string) error {
	if hasConflictMarkers(resolved) {
		return errors.New("文件中仍存在冲突标记，请先处理完毕")
	}
	inConflict, err := isFileInConflict(ctx, repo, filePath)
	if err != nil {
		return fmt.Errorf("检查冲突状态失败：%w", err)
	}
	if !inConflict {
		return errors.New("文件已不再处于冲突状态，未保存")
	}
	abs, err := conflictFileTarget(repo, filePath)
	if err != nil {
		return err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("不是普通文件")
	}
	curBytes, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	if sha256.Sum256(curBytes) != expectedDigest {
		return errors.New("文件已被外部修改，请关闭后重新读取")
	}
	perm := info.Mode().Perm()
	if perm == 0 && expectedMode != 0 {
		perm = expectedMode.Perm()
	}
	if perm == 0 {
		perm = 0o644
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(abs), ".xylring-conflict-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}
	if err := tmpFile.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := tmpFile.WriteString(resolved); err != nil {
		cleanup()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	// Re-verify before final atomic rename to minimize external race window.
	reInfo, err := os.Lstat(abs)
	if err != nil || !reInfo.Mode().IsRegular() {
		_ = os.Remove(tmpPath)
		if err != nil {
			return err
		}
		return errors.New("不是普通文件")
	}
	reBytes, err := os.ReadFile(abs)
	if err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if sha256.Sum256(reBytes) != expectedDigest {
		_ = os.Remove(tmpPath)
		return errors.New("文件已被外部修改，请关闭后重新读取")
	}
	if err := os.Rename(tmpPath, abs); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

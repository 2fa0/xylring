package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
)

type patchHunk struct {
	label  string
	header string
	body   string
	patch  string
}

type hunkLine struct {
	index int
	kind  byte   // ' ', '+', '-', '\\'
	raw   string // raw line including trailing '\n' if present
	text  string // display text without prefix or trailing '\n'
}

func (l hunkLine) isChange() bool { return l.kind == '+' || l.kind == '-' }

func (h patchHunk) fullPatch() string {
	if h.patch != "" {
		return h.patch
	}
	return h.header + h.body
}

func splitPatch(patch string) ([]patchHunk, error) {
	var hunks []patchHunk
	headerEnd, start, offset := -1, -1, 0
	for line := range strings.SplitAfterSeq(patch, "\n") {
		if strings.HasPrefix(line, "@@ ") {
			if start >= 0 {
				hunks[len(hunks)-1].body = patch[start:offset]
			} else {
				headerEnd = offset
			}
			start = offset
			header := ""
			if headerEnd >= 0 {
				header = patch[:headerEnd]
			}
			hunks = append(hunks, patchHunk{
				label:  strings.TrimSpace(line),
				header: header,
			})
		} else if start < 0 {
			if strings.HasPrefix(line, "GIT binary patch") || strings.HasPrefix(line, "rename from ") || strings.HasPrefix(line, "new file mode ") || strings.HasPrefix(line, "deleted file mode ") || strings.HasPrefix(line, "old mode ") {
				return nil, errors.New("新增、删除、二进制和模式变更请使用文件级暂存")
			}
		}
		offset += len(line)
	}
	if start >= 0 {
		h := &hunks[len(hunks)-1]
		h.body = patch[start:]
		if len(hunks) == 1 {
			h.patch = patch
		}
	}
	return hunks, nil
}

func parseHunkHeader(line string) (oldStart, oldCount, newStart, newCount int, suffix string, ok bool) {
	trimmed := strings.TrimSuffix(line, "\n")
	if !strings.HasPrefix(trimmed, "@@ -") {
		return 0, 0, 0, 0, "", false
	}
	rest := trimmed[4:]
	end := strings.Index(rest, " @@")
	if end < 0 {
		return 0, 0, 0, 0, "", false
	}
	suffix = rest[end:]
	ranges := rest[:end]
	oldPart, newPart, found := strings.Cut(ranges, " +")
	if !found {
		return 0, 0, 0, 0, "", false
	}
	parseRange := func(s string) (int, int, bool) {
		a, b, hasComma := strings.Cut(s, ",")
		start, err := strconv.Atoi(a)
		if err != nil {
			return 0, 0, false
		}
		if !hasComma {
			return start, 1, true
		}
		count, err := strconv.Atoi(b)
		if err != nil {
			return 0, 0, false
		}
		return start, count, true
	}
	oldStart, oldCount, ok = parseRange(oldPart)
	if !ok {
		return 0, 0, 0, 0, "", false
	}
	newStart, newCount, ok = parseRange(newPart)
	if !ok {
		return 0, 0, 0, 0, "", false
	}
	return oldStart, oldCount, newStart, newCount, suffix, true
}

func formatHunkHeader(oldStart, oldCount, newStart, newCount int, suffix string) string {
	return fmt.Sprintf("@@ -%d,%d +%d,%d%s\n", oldStart, oldCount, newStart, newCount, suffix)
}

func parseHunkLines(h patchHunk) []hunkLine {
	body := h.body
	if body == "" {
		if idx := strings.Index(h.patch, "@@ "); idx >= 0 {
			body = h.patch[idx:]
		}
	}
	if body == "" {
		return nil
	}
	nl := strings.IndexByte(body, '\n')
	if nl < 0 {
		return nil
	}
	rest := body[nl+1:]
	var lines []hunkLine
	idx := 0
	for raw := range strings.SplitAfterSeq(rest, "\n") {
		if raw == "" {
			continue
		}
		kind := raw[0]
		if kind != ' ' && kind != '+' && kind != '-' && kind != '\\' {
			continue
		}
		text := strings.TrimSuffix(raw[1:], "\n")
		lines = append(lines, hunkLine{index: idx, kind: kind, raw: raw, text: text})
		idx++
	}
	return lines
}

func hunkChangedLineIndices(h patchHunk) []int {
	lines := parseHunkLines(h)
	var out []int
	for _, l := range lines {
		if l.isChange() {
			out = append(out, l.index)
		}
	}
	return out
}

// buildLinePatch constructs a valid unified diff patch containing only the
// selected changed lines inside h. When reverse is false (stage: worktree->index),
// unselected '+' lines are omitted and unselected '-' lines become context.
// When reverse is true (unstage: index->HEAD or discard: worktree reverse),
// unselected '+' lines become context and unselected '-' lines are omitted.
func buildLinePatch(h patchHunk, selected map[int]bool, reverse bool) (string, error) {
	if selected == nil {
		return h.fullPatch(), nil
	}
	lines := parseHunkLines(h)
	if len(lines) == 0 {
		return h.fullPatch(), nil
	}
	changedTotal := 0
	selectedTotal := 0
	for _, l := range lines {
		if l.isChange() {
			changedTotal++
			if selected[l.index] {
				selectedTotal++
			}
		}
	}
	if selectedTotal == 0 {
		return "", errors.New("请至少选择一行改动")
	}
	if selectedTotal == changedTotal {
		return h.fullPatch(), nil
	}

	header := h.header
	body := h.body
	if body == "" {
		idx := strings.Index(h.patch, "@@ ")
		if idx < 0 {
			return "", errors.New("改动块格式无效")
		}
		header = h.patch[:idx]
		body = h.patch[idx:]
	}
	nl := strings.IndexByte(body, '\n')
	if nl < 0 {
		return "", errors.New("改动块格式无效")
	}
	oldStart, _, newStart, _, suffix, ok := parseHunkHeader(body[:nl+1])
	if !ok {
		return "", errors.New("改动块格式无效")
	}

	var out strings.Builder
	oldCount, newCount := 0, 0
	prevEmitted := false
	for _, l := range lines {
		switch l.kind {
		case ' ':
			out.WriteString(l.raw)
			oldCount++
			newCount++
			prevEmitted = true
		case '+':
			if selected[l.index] {
				out.WriteString(l.raw)
				newCount++
				prevEmitted = true
			} else if reverse {
				// Keep unselected '+' in place as context so --reverse leaves it alone.
				out.WriteByte(' ')
				out.WriteString(l.raw[1:])
				oldCount++
				newCount++
				prevEmitted = true
			} else {
				prevEmitted = false
			}
		case '-':
			if selected[l.index] {
				out.WriteString(l.raw)
				oldCount++
				prevEmitted = true
			} else if !reverse {
				// Keep unselected '-' as context so staging leaves it in the index.
				out.WriteByte(' ')
				out.WriteString(l.raw[1:])
				oldCount++
				newCount++
				prevEmitted = true
			} else {
				prevEmitted = false
			}
		case '\\':
			if prevEmitted {
				out.WriteString(l.raw)
			}
		}
	}
	return header + formatHunkHeader(oldStart, oldCount, newStart, newCount, suffix) + out.String(), nil
}

func readIndexPatch(ctx context.Context, dir, path string, cached bool) (string, error) {
	args := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", "--binary"}
	if cached {
		args = append(args, "--cached")
	}
	args = append(args, "--", path)
	b, e := runGitLimit(ctx, dir, 4<<20, args...)
	return string(b), e
}

func applyIndexHunk(ctx context.Context, dir, path, original string, cached bool, hunk int) error {
	return applyIndexLines(ctx, dir, path, original, cached, hunk, nil)
}

func applyIndexLines(ctx context.Context, dir, path, original string, cached bool, hunk int, selected map[int]bool) error {
	current, e := readIndexPatch(ctx, dir, path, cached)
	if e != nil {
		return e
	}
	if current != original {
		return errors.New("文件或暂存区已变化，请关闭后重新读取")
	}
	hunks, e := splitPatch(original)
	if e != nil {
		return e
	}
	if hunk < 0 || hunk >= len(hunks) {
		return errors.New("请选择改动块")
	}
	patch, e := buildLinePatch(hunks[hunk], maps.Clone(selected), cached)
	if e != nil {
		return e
	}
	args := []string{"apply", "--cached", "--whitespace=nowarn"}
	if cached {
		args = append(args, "--reverse")
	}
	check := append(append([]string{}, args...), "--check", "-")
	if _, e = runGitExtraInput(ctx, dir, 16<<20, nil, patch, check...); e != nil {
		return fmt.Errorf("改动块不能应用：%w", e)
	}
	_, e = runGitExtraInput(ctx, dir, 16<<20, nil, patch, append(args, "-")...)
	return e
}

// applyWorktreeHunkDiscard reverts a single hunk (or selected lines within it)
// from the worktree only, leaving the index and other hunks untouched.
func applyWorktreeHunkDiscard(ctx context.Context, dir, path, original string, hunk int, selected map[int]bool) error {
	_, err := applyWorktreeHunkDiscardWithPatch(ctx, dir, path, original, hunk, selected)
	return err
}

func applyWorktreeHunkDiscardWithPatch(ctx context.Context, dir, path, original string, hunk int, selected map[int]bool) (string, error) {
	current, e := readIndexPatch(ctx, dir, path, false)
	if e != nil {
		return "", e
	}
	if current != original {
		return "", discardTargetChangedError("文件或暂存区已变化，请关闭后重新读取")
	}
	hunks, e := splitPatch(original)
	if e != nil {
		return "", e
	}
	if hunk < 0 || hunk >= len(hunks) {
		return "", errors.New("请选择改动块")
	}
	patch, e := buildLinePatch(hunks[hunk], maps.Clone(selected), true)
	if e != nil {
		return "", e
	}
	args := []string{"apply", "--reverse", "--whitespace=nowarn"}
	check := append(append([]string{}, args...), "--check", "-")
	if _, e = runGitExtraInput(ctx, dir, 16<<20, nil, patch, check...); e != nil {
		return "", fmt.Errorf("改动块不能丢弃：%w", e)
	}
	if _, e = runGitExtraInput(ctx, dir, 16<<20, nil, patch, append(args, "-")...); e != nil {
		return "", e
	}
	return patch, nil
}

package app

import (
	"fmt"
	"strings"
)

type feedbackStatus string

const (
	feedbackPending  feedbackStatus = "pending"
	feedbackReReview feedbackStatus = "re_review"
	feedbackResolved feedbackStatus = "resolved"
)

type feedbackItem struct {
	ID      string
	Path    string // relative path by default when handing to an Agent
	Line    int
	Commit  string
	Comment string
	Context string // omitted from exported prompt unless explicitly requested
	Status  feedbackStatus
}

// markFeedbackForChangedFiles transitions only pending items whose file was
// touched in a follow-up commit to re_review. Unchanged files stay pending,
// and resolved items are never reopened automatically.
func markFeedbackForChangedFiles(items []feedbackItem, changedPaths []string) []feedbackItem {
	changed := make(map[string]bool, len(changedPaths))
	for _, p := range changedPaths {
		changed[strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")] = true
	}
	out := make([]feedbackItem, len(items))
	copy(out, items)
	for i := range out {
		norm := strings.TrimPrefix(strings.ReplaceAll(out[i].Path, "\\", "/"), "./")
		if out[i].Status == feedbackPending && changed[norm] {
			out[i].Status = feedbackReReview
		}
	}
	return out
}

// confirmFeedbackResolved marks a single item resolved by explicit reviewer action.
func confirmFeedbackResolved(items []feedbackItem, id string) []feedbackItem {
	out := make([]feedbackItem, len(items))
	copy(out, items)
	for i := range out {
		if out[i].ID == id {
			out[i].Status = feedbackResolved
			break
		}
	}
	return out
}

// formatAgentFeedbackMarkdown builds a concise Markdown review checklist for an Agent.
// Relative paths are always used; source context is omitted unless includeContext is true.
func formatAgentFeedbackMarkdown(items []feedbackItem, baseRange string, includeContext bool) string {
	var b strings.Builder
	b.WriteString("# Review Feedback\n")
	if strings.TrimSpace(baseRange) != "" {
		fmt.Fprintf(&b, "\nRange: `%s`\n", strings.TrimSpace(baseRange))
	}
	b.WriteString("\n")
	for _, it := range items {
		if it.Status == feedbackResolved {
			continue
		}
		loc := it.Path
		if it.Line > 0 {
			loc = fmt.Sprintf("%s:%d", loc, it.Line)
		}
		fmt.Fprintf(&b, "- [%s] `%s`", it.Status, loc)
		if it.Commit != "" {
			c := it.Commit
			if len(c) > 8 {
				c = c[:8]
			}
			fmt.Fprintf(&b, " (%s)", c)
		}
		fmt.Fprintf(&b, ": %s\n", strings.TrimSpace(it.Comment))
		if includeContext && strings.TrimSpace(it.Context) != "" {
			b.WriteString("  ```\n")
			for _, line := range strings.Split(strings.TrimRight(it.Context, "\n"), "\n") {
				b.WriteString("  " + line + "\n")
			}
			b.WriteString("  ```\n")
		}
	}
	return b.String()
}

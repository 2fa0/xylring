package app

import (
	"context"
	"path"
	"regexp"
	"strings"
)

var markdownImageLinkRe = regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

// readHistoricalMarkdown reads a Markdown document and any local relative assets
// referenced by it strictly from the specified Git revision, so changes in the
// working tree never contaminate historical previews.
func readHistoricalMarkdown(ctx context.Context, dir, rev, docPath string) (doc string, assets map[string][]byte, err error) {
	cleanDoc := path.Clean(strings.ReplaceAll(docPath, "\\", "/"))
	b, note, err := readBlob(ctx, dir, rev, cleanDoc)
	if err != nil {
		return "", nil, err
	}
	if note != "" {
		return "", nil, nil
	}
	doc = string(b)
	assets = map[string][]byte{}
	baseDir := path.Dir(cleanDoc)
	for _, m := range markdownImageLinkRe.FindAllStringSubmatch(doc, -1) {
		rawRef := strings.TrimSpace(m[1])
		if rawRef == "" || strings.Contains(rawRef, "://") || strings.HasPrefix(rawRef, "data:") || strings.HasPrefix(rawRef, "#") {
			continue
		}
		refNoFrag, _, _ := strings.Cut(rawRef, "#")
		refNoQuery, _, _ := strings.Cut(refNoFrag, "?")
		resolved := path.Clean(path.Join(baseDir, refNoQuery))
		if strings.HasPrefix(resolved, "../") || resolved == ".." || path.IsAbs(resolved) {
			continue
		}
		if _, seen := assets[rawRef]; seen {
			continue
		}
		data, assetNote, assetErr := readBlob(ctx, dir, rev, resolved)
		if assetErr == nil && assetNote == "" {
			assets[rawRef] = data
		}
	}
	return doc, assets, nil
}

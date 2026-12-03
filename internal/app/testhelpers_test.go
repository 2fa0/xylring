package app

import (
	"context"
	"testing"
)

// streamAllCommits 按生产的首屏顺序读一整仓历史：先取分支尖端，再按日期流式读出。
func streamAllCommits(ctx context.Context, dir string, n int, fn func(commit) error) error {
	meta, err := loadMeta(ctx, dir)
	if err != nil {
		return err
	}
	tips, err := queryTips(ctx, dir, meta, historyQuery{})
	if err != nil {
		return err
	}
	return streamHistory(ctx, dir, historyQuery{}, tips, 0, n, fn)
}

// historyTipsForTest 取整仓分支尖端，等同于分页前那一步准备。
func historyTipsForTest(t *testing.T, ctx context.Context, dir string) []string {
	t.Helper()
	meta, err := loadMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	tips, err := queryTips(ctx, dir, meta, historyQuery{})
	if err != nil {
		t.Fatal(err)
	}
	return tips
}

// installHistoryForTest 走生产的准备 + 落库两步，只是同步拿到结果。
func installHistoryForTest(a *app, t *repoTab, meta repoMeta, commits []commit, page int) {
	prepared, _ := prepareHistory(context.Background(), commits, graph{}, nil, t.query.filePath == "", t.query.filtered())
	if page >= 0 {
		t.hasMore = len(commits) == page
	}
	a.installHistory(t, meta, prepared)
}

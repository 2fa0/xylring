package app

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/2fa0/xylring/internal/crashlog"
)

// The crash recorder and rotating writer follow Snapover's implementation.
func initLogging(dataDir string) {
	crashPath, crashErr := crashlog.Install(dataDir)
	slog.SetDefault(newLogger(dataDir))
	if crashErr != nil {
		log.Printf("崩溃日志不可用：%v", crashErr)
	} else {
		log.Printf("崩溃日志：%s", crashPath)
	}
}

func newLogger(dataDir string) *slog.Logger {
	fallback := slog.New(slog.NewTextHandler(os.Stderr, nil))
	dir := filepath.Join(dataDir, "logs")
	path := filepath.Join(dir, "xylring.log")
	fail := func(err error) *slog.Logger {
		crashlog.Record(fmt.Sprintf("普通日志初始化失败 path=%q pid=%d err=%v", path, os.Getpid(), err))
		fallback.Error("普通日志初始化失败", "path", path, "err", err)
		return fallback
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	f, err := crashlog.OpenOrdinary(path)
	if err != nil {
		return fail(err)
	}
	crashlog.PruneInactive(dataDir)
	record := slog.NewRecord(time.Now(), slog.LevelInfo, "普通日志已启用", 0)
	record.Add("path", path, "pid", os.Getpid())
	if err := slog.NewTextHandler(f, nil).Handle(context.Background(), record); err != nil {
		_ = f.Close()
		return fail(err)
	}
	crashlog.Record(fmt.Sprintf("普通日志写入已验证 path=%q pid=%d", path, os.Getpid()))
	// GUI processes may have no usable stderr; persist the file first.
	fileHandler := &dedupeFileHandler{
		next:     slog.NewTextHandler(f, nil),
		interval: mygoLogDedupeInterval,
		maxKeys:  mygoLogMaxKeys,
		state:    &dedupeLogState{},
	}
	stderrHandler := slog.NewTextHandler(os.Stderr, nil)
	return slog.New(&splitLogHandler{file: fileHandler, stderr: stderrHandler})
}

const (
	mygoLogDedupeInterval = 10 * time.Minute
	mygoLogMaxKeys        = 256
)

type dedupeLogState struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func (s *dedupeLogState) allow(key string, interval time.Duration, maxKeys int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.seen == nil {
		s.seen = make(map[string]time.Time)
	}
	if at, ok := s.seen[key]; ok && now.Sub(at) < interval {
		return false
	}
	if len(s.seen) >= maxKeys {
		for k, at := range s.seen {
			if now.Sub(at) >= interval {
				delete(s.seen, k)
			}
		}
		if len(s.seen) >= maxKeys {
			var oldestKey string
			var oldestAt time.Time
			for k, at := range s.seen {
				if oldestKey == "" || at.Before(oldestAt) {
					oldestKey, oldestAt = k, at
				}
			}
			delete(s.seen, oldestKey)
		}
	}
	s.seen[key] = now
	return true
}

type dedupeFileHandler struct {
	next     slog.Handler
	interval time.Duration
	maxKeys  int
	state    *dedupeLogState
}

func (h *dedupeFileHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *dedupeFileHandler) Handle(ctx context.Context, r slog.Record) error {
	if strings.HasPrefix(r.Message, "mygo:") && !h.state.allow(r.Message, h.interval, h.maxKeys) {
		return nil
	}
	return h.next.Handle(ctx, r)
}

func (h *dedupeFileHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &dedupeFileHandler{next: h.next.WithAttrs(attrs), interval: h.interval, maxKeys: h.maxKeys, state: h.state}
}

func (h *dedupeFileHandler) WithGroup(name string) slog.Handler {
	return &dedupeFileHandler{next: h.next.WithGroup(name), interval: h.interval, maxKeys: h.maxKeys, state: h.state}
}

type splitLogHandler struct {
	file   slog.Handler
	stderr slog.Handler
}

func (h *splitLogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.file.Enabled(ctx, level) || h.stderr.Enabled(ctx, level)
}

func (h *splitLogHandler) Handle(ctx context.Context, r slog.Record) error {
	var err error
	if h.file.Enabled(ctx, r.Level) {
		err = h.file.Handle(ctx, r.Clone())
	}
	if h.stderr.Enabled(ctx, r.Level) {
		_ = h.stderr.Handle(ctx, r.Clone())
	}
	return err
}

func (h *splitLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &splitLogHandler{file: h.file.WithAttrs(append([]slog.Attr(nil), attrs...)), stderr: h.stderr.WithAttrs(attrs)}
}

func (h *splitLogHandler) WithGroup(name string) slog.Handler {
	return &splitLogHandler{file: h.file.WithGroup(name), stderr: h.stderr.WithGroup(name)}
}

func startLogging() {
	path, err := configFile("logs")
	if err != nil {
		log.Printf("无法启用本地日志，继续使用 stderr：%v", err)
		return
	}
	initLogging(filepath.Dir(path))
	log.Printf("started version=%s go=%s platform=%s/%s pid=%d", getAppVersion(), runtime.Version(), runtime.GOOS, runtime.GOARCH, os.Getpid())
}

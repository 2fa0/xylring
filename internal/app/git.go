// Package main 的 git 层只调用系统 git。
// 解析走自定义分隔符，避免受用户语言和 core.quotepath 影响。
package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/2fa0/xylring/internal/crashlog"
)

const (
	pageFirst        = 300
	pageMore         = 100
	maxDiffBytes     = 4 << 20
	commitFormat     = "%x1e%H%x1f%P%x1f%an%x1f%at%x1f%s"
	provenanceFormat = "%(trailers:key=AI-Agent,key=AI-Model,key=AI-Attribution,key=Co-authored-by,key=Assisted-by,key=AI-Generated-By,unfold,separator=%x1d)"
)

var zeroHash [20]byte

var (
	gitSlots    = make(chan struct{}, 4)
	remoteSlots = make(chan struct{}, 2)
)

func acquireSlot(ctx context.Context, slots chan struct{}) error {
	select {
	case slots <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-slots
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func acquireGit(ctx context.Context) error {
	return acquireSlot(ctx, gitSlots)
}

func acquireRemoteGit(ctx context.Context) error {
	return acquireSlot(ctx, remoteSlots)
}

// Commands on an opened repository must not fall back to a parent repository.
func repoGitEnv(dir string, extra []string) []string {
	key := canonicalRepoDir(dir)
	if filepath.IsAbs(key) {
		extra = append([]string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(key)}, extra...)
	}
	return mergeGitEnv(extra)
}

func gitArgs(args ...string) []string {
	full := []string{
		"--no-pager",
		"-c", "core.quotepath=false",
		"-c", "log.showSignature=false",
		"-c", "i18n.logOutputEncoding=UTF-8",
		"-c", "core.pager=cat",
		"-c", "core.packedRefsTimeout=5000",
	}
	return append(full, args...)
}

// runGit 在 dir 里执行 git。失败时错误文本是 git 的 stderr。
func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runGitLimit(ctx, dir, 16<<20, args...)
}

type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
	cancel   context.CancelFunc
}

func (b *limitedBuffer) Len() int       { return b.buf.Len() }
func (b *limitedBuffer) Bytes() []byte  { return b.buf.Bytes() }
func (b *limitedBuffer) String() string { return b.buf.String() }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n > b.limit-b.Len() {
		p = p[:b.limit-b.Len()]
		b.overflow = true
	}
	b.buf.Write(p)
	if b.overflow && b.cancel != nil {
		b.cancel()
		return 0, errors.New("Git 输出超过读取上限")
	}
	return n, nil
}

func runGitLimit(ctx context.Context, dir string, limit int, args ...string) ([]byte, error) {
	return runGitExtra(ctx, dir, limit, nil, args...)
}

func prepareGitCommand(ctx context.Context, dir string, extraEnv []string, fullArgs ...string) (*exec.Cmd, string, error) {
	if target, ok := parseDockerRepoKey(dir); ok {
		return dockerGitCommand(ctx, target, extraEnv, fullArgs...)
	}
	if distro, linuxPath, ok := parseWSLUNCPath(dir); ok {
		return wslCommand(ctx, distro, linuxPath, extraEnv, fullArgs...)
	}
	bin, err := gitPath()
	if err != nil {
		return nil, "", err
	}
	cmd := exec.CommandContext(ctx, bin, fullArgs...)
	hideConsoleWindow(cmd)
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = dir
	cmd.Env = gitBinaryEnv(bin, repoGitEnv(dir, extraEnv))
	return cmd, bin, nil
}

func runGitExtra(ctx context.Context, dir string, limit int, extraEnv []string, args ...string) ([]byte, error) {
	return runGitExtraInput(ctx, dir, limit, extraEnv, "", args...)
}

func runGitExtraInput(ctx context.Context, dir string, limit int, extraEnv []string, input string, args ...string) ([]byte, error) {
	// 车道先于全局槽，defer 逆序释放。
	key := canonicalRepoDir(dir)
	releaseLane, err := acquireRepoLanes(ctx, key, gitCommandLane(args))
	if err != nil {
		return nil, err
	}
	defer releaseLane()
	if gitCommandUsesRemoteSlot(args) {
		if err := acquireRemoteGit(ctx); err != nil {
			return nil, err
		}
		defer func() { <-remoteSlots }()
	} else {
		if err := acquireGit(ctx); err != nil {
			return nil, err
		}
		defer func() { <-gitSlots }()
	}
	commandCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd, bin, err := prepareGitCommand(commandCtx, dir, extraEnv, gitArgs(args...)...)
	if err != nil {
		// Git 不可执行时没有命令可记，应用日志里已经有这一条。
		logGitFailure(dir, args, err, nil)
		return nil, err
	}
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	stdout := limitedBuffer{limit: limit, cancel: cancel}
	stderr := limitedBuffer{limit: 64 << 10}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	callID := gitLog.Begin(dir, args)
	started := time.Now()
	status, exit := gitCallFailed, -1
	defer func() {
		gitLog.Finish(callID, status, time.Since(started), exit, stdout.Bytes(), decodeWSLCommandOutput(dir, stderr.Bytes()))
	}()
	err = cmd.Run()
	exit = gitExitCode(err)
	if target, ok := parseDockerRepoKey(dir); ok {
		err = dockerRunError(target, bin, err, stderr.Bytes())
	} else {
		err = gitExecError(bin, err)
	}
	decodedErr := decodeWSLCommandOutput(dir, stderr.Bytes())
	if stdout.overflow {
		log.Printf("git output limit exceeded repo=%q limit=%d", dir, limit)
		err := fmt.Errorf("Git 输出超过 %d 字节，请缩小读取范围", limit)
		if isDockerRepoPath(dir) && gitCommandWrites(args) {
			return nil, wrapGitCallError(callID, &dockerUnknownResultError{err: err})
		}
		return nil, wrapGitCallError(callID, err)
	}
	if ctx.Err() != nil {
		status = gitCallCancelled
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status = gitCallFailed
			logGitFailure(dir, args, ctx.Err(), decodedErr)
		}
		return stdout.Bytes(), wrapGitCallError(callID, fmt.Errorf("git 超时或已取消：%w", ctx.Err()))
	}
	// git diff --no-index returns 1 for a successful comparison with changes.
	if err != nil && len(args) > 1 && args[0] == "diff" && args[1] == "--no-index" {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && gitWarningsOnly(string(decodedErr)) {
			status = gitCallOK
			return stdout.Bytes(), nil
		}
	}
	if err != nil {
		logGitFailure(dir, args, err, decodedErr)
		// Git 缺席或不可执行时保住错误类型：上层据此区分“缺 Git”和“仓库有问题”。
		if isGitUnavailable(err) {
			return nil, wrapGitCallError(callID, err)
		}
		// 容器层失败已经翻译过（缺 Docker、容器停了、路径不存在），
		// 不能再用原始 stderr 覆盖成一句 daemon 内部错误。
		if isDockerUnavailable(err) || dockerTargetMessage(err) {
			return stdout.Bytes(), wrapGitCallError(callID, err)
		}
		msg := strings.TrimSpace(string(decodedErr))
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), wrapGitCallErrorWithExit(callID, exit, errors.New(trimMsg(msg)))
	}
	status = gitCallOK
	return stdout.Bytes(), nil
}

func gitWarningsOnly(stderr string) bool {
	for _, line := range strings.Split(strings.TrimSpace(stderr), "\n") {
		if line != "" && !strings.HasPrefix(line, "warning:") {
			return false
		}
	}
	return true
}

// 仓库定位的两个固定结论。调用方用 errors.Is 判断类型；文案里带上路径，
// 否则用户看到的只是一句不知道说的是哪个仓库的提示。
var (
	errRepoMissing = errors.New("找不到这个仓库")
	errNotGitRepo  = errors.New("不是 Git 仓库")
)

func repoMissingErr(dir string) error {
	return fmt.Errorf("%w：%s", errRepoMissing, repoLocation(dir))
}

func notGitRepoErr(dir string) error {
	return fmt.Errorf("%w：%s", errNotGitRepo, repoLocation(dir))
}

func repoRoot(ctx context.Context, dir string) (string, error) {
	if target, ok := parseDockerRepoKey(dir); ok {
		root, err := dockerRepoRoot(ctx, target)
		if err != nil {
			return "", err
		}
		return dockerRepoKey(root), nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", repoMissingErr(dir)
		}
		return "", err
	}
	if !info.IsDir() {
		return "", notGitRepoErr(dir)
	}
	// Opening a directory deliberately allows discovery of an enclosing repository.
	out, err := runGitExtra(ctx, dir, 16<<20, []string{"GIT_CEILING_DIRECTORIES=" + os.Getenv("GIT_CEILING_DIRECTORIES")}, "rev-parse", "--show-toplevel")
	if err != nil {
		// 只有 Git 明确表示这里不是仓库时才算“不是仓库”；
		// Git 本身缺席或跑不起来必须原样上报，否则用户会被指去修仓库。
		if isGitUnavailable(err) || !notARepository(err) {
			return "", err
		}
		return "", notGitRepoErr(dir)
	}
	rawRoot := strings.TrimSpace(string(out))
	if rawRoot == "" {
		return "", notGitRepoErr(dir)
	}
	if distro, _, ok := parseWSLUNCPath(dir); ok {
		return formatWSLUNCPath(distro, rawRoot), nil
	}
	return filepath.FromSlash(rawRoot), nil
}

// notARepository reports whether Git ran fine and said this directory is not a
// work tree. Everything else is a real failure with its own message.
func notARepository(err error) bool {
	return strings.Contains(err.Error(), "not a git repository")
}

func isGitWorkTree(dir string) bool {
	// 容器仓库没法用本机文件系统判断，交给容器 Git；这里不假称仓库不可用。
	if isDockerRepoPath(dir) {
		return true
	}
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	if err != nil {
		return false
	}
	return info.IsDir() || info.Mode().IsRegular()
}

func streamHistory(ctx context.Context, dir string, query historyQuery, tips []string, skip, n int, fn func(commit) error) error {
	if len(tips) == 0 {
		return nil
	}
	if query.filePath != "" {
		return streamFileHistory(ctx, dir, query, skip, n, fn)
	}
	format, supported := historyCommitFormat(ctx, dir)
	pool := query.provs
	if pool == nil {
		pool = &provenanceTable{}
	}
	filtering := query.term != "" && (query.kind == "Agent" || query.kind == "模型")
	gitSkip, gitN := skip, n
	if filtering {
		gitSkip, gitN = 0, 0
	}
	matched := 0
	args := []string{
		"log", "--date-order", "--no-color",
		"--format=" + format,
		"--skip=" + strconv.Itoa(gitSkip),
	}
	// Partial clones may need to fetch blobs just to calculate a diff. History
	// must remain readable offline; unknown change sizes use the default node.
	if !query.deferStats && canReadHistoryStats(ctx, dir) {
		args = append(args, "--shortstat")
	}
	if gitN > 0 {
		args = append(args, "--max-count="+strconv.Itoa(gitN))
	}
	args = append(args, query.searchArgs()...)
	args = append(args, "--stdin", "--")
	if query.term != "" && query.kind == "文件路径" {
		args = append(args, searchPathspec(query.term))
	}
	return streamLog(ctx, dir, args, strings.Join(tips, "\n")+"\n", splitByte(0x1e), func(sc *bufio.Scanner, slot *gitLease) error {
		for sc.Scan() {
			rec := strings.TrimRight(sc.Text(), "\r\n")
			if rec == "" {
				continue
			}
			rec, lines := splitShortstat(rec)
			var c commit
			var err error
			if supported {
				c, err = parseCommitRecord(rec, pool)
			} else {
				c, err = parseCommitRecord(rec)
			}
			if err != nil {
				return err
			}
			c.lines = lines
			if query.deferStats {
				c.lines = historyStatsPending
			}
			if filtering {
				if !query.matchesProvenance(pool.Get(c.prov)) {
					continue
				}
				matched++
				if matched <= skip || n > 0 && matched > skip+n {
					continue
				}
			}
			if err := slot.yield(ctx, func() error { return fn(c) }); err != nil {
				return err
			}
		}
		return sc.Err()
	})
}

// A paused history reader must not reserve a Git slot while waiting for a page,
// and it must not hold the repository's read lane either: a paused stream is idle,
// and a lane held there would block every write on that repository until the
// reader closed. So the lane is taken and returned with the slot, lane first.
type gitLease struct {
	held   bool
	key    string
	write  bool
	unlane func()
}

func (s *gitLease) acquire(ctx context.Context) error {
	s.unlane = acquireGitLane(ctx, s.key, s.write)
	if err := acquireGit(ctx); err != nil {
		// 逆序还回去：槽没拿到，车道也不留。
		s.unlane()
		s.unlane = nil
		return err
	}
	s.held = true
	return nil
}

func (s *gitLease) release() {
	if s.held {
		<-gitSlots
		s.held = false
	}
	if s.unlane != nil {
		s.unlane()
		s.unlane = nil
	}
}

func (s *gitLease) yield(ctx context.Context, fn func() error) error {
	s.release()
	if err := fn(); err != nil {
		return err
	}
	return s.acquire(ctx)
}

func streamLog(ctx context.Context, dir string, args []string, input string, split bufio.SplitFunc, scan func(*bufio.Scanner, *gitLease) error, extraEnv ...string) error {
	slot := &gitLease{key: canonicalRepoDir(dir), write: gitCommandWrites(args)}
	if err := slot.acquire(ctx); err != nil {
		return err
	}
	defer slot.release()
	cmd, bin, err := prepareGitCommand(ctx, dir, append([]string{"LC_ALL=C"}, extraEnv...), gitArgs(args...)...)
	if err != nil {
		logGitFailure(dir, args, err, nil)
		return err
	}
	cmd.Stdin = strings.NewReader(input)
	stderr := limitedBuffer{limit: 64 << 10}
	cmd.Stderr = &stderr
	// 流式输出可能是几百 MB，只记命令、耗时和退出码。
	callID := gitLog.BeginStream(dir, args)
	started := time.Now()
	status, exit := gitCallFailed, -1
	defer func() {
		gitLog.Finish(callID, status, time.Since(started), exit, nil, decodeWSLCommandOutput(dir, stderr.Bytes()))
	}()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	// A descendant inheriting stdout must not keep the scanner blocked after
	// cancellation, before Wait can apply its pipe-drain deadline.
	stopRead := context.AfterFunc(ctx, func() { _ = stdout.Close() })
	defer stopRead()
	if err := cmd.Start(); err != nil {
		if target, ok := parseDockerRepoKey(dir); ok {
			err = dockerRunError(target, bin, err, nil)
		} else {
			err = gitExecError(bin, err)
		}
		logGitFailure(dir, args, err, nil)
		return err
	}

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 2<<20)
	sc.Split(split)
	parseErr := scan(sc, slot)
	if parseErr == nil {
		parseErr = sc.Err()
	}
	if parseErr != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	exit = gitExitCode(waitErr)
	decodedErr := decodeWSLCommandOutput(dir, stderr.Bytes())
	if parseErr != nil {
		status = gitCallCancelled
		if ctx.Err() == nil {
			status = gitCallFailed
			logGitFailure(dir, args, parseErr, decodedErr)
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status = gitCallFailed
			logGitFailure(dir, args, ctx.Err(), decodedErr)
		}
		return parseErr
	}
	if ctx.Err() != nil {
		status = gitCallCancelled
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status = gitCallFailed
			logGitFailure(dir, args, ctx.Err(), decodedErr)
		}
		return fmt.Errorf("git 超时或已取消：%w", ctx.Err())
	}
	dockerTarget, isDocker := parseDockerRepoKey(dir)
	if isDocker {
		waitErr = dockerRunError(dockerTarget, bin, waitErr, decodedErr)
	} else {
		waitErr = gitExecError(bin, waitErr)
	}
	if waitErr != nil {
		if isDocker && (isDockerUnavailable(waitErr) || dockerTargetMessage(waitErr)) {
			logGitFailure(dir, args, waitErr, decodedErr)
			return waitErr
		}
		if isGitUnavailable(waitErr) {
			logGitFailure(dir, args, waitErr, decodedErr)
			return waitErr
		}
		msg := strings.TrimSpace(string(decodedErr))
		if msg == "" {
			msg = waitErr.Error()
		}
		if strings.Contains(msg, "does not have any commits") {
			status = gitCallOK
			return nil
		}
		logGitFailure(dir, args, waitErr, decodedErr)
		return errors.New(trimMsg(msg))
	}
	status = gitCallOK
	return nil
}

// gitFailureLog keeps one failing Git operation from filling the log: a broken
// or missing Git fails every refresh, and the log must keep the real incident.
var gitFailureLog struct {
	sync.Mutex
	last map[string]time.Time
}

const (
	gitFailureLogInterval = time.Minute
	gitFailureLogMaxKeys  = 256
)

func isExpectedGitProbeFailure(args []string, err error, stderr []byte) bool {
	if len(args) == 0 || isGitUnavailable(err) || isDockerUnavailable(err) {
		return false
	}
	// Strip leading global flags like --no-optional-locks when identifying the subcommand.
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		i++
	}
	if i >= len(args) {
		return false
	}
	op := args[i]
	rest := args[i+1:]
	exit := gitCallExitCode(err)
	errMsg := string(stderr)
	switch op {
	case "config":
		if exit == 1 && strings.TrimSpace(errMsg) == "" {
			for _, a := range rest {
				if a == "--get" || a == "--get-regexp" || a == "--get-all" {
					return true
				}
			}
		}
	case "rev-parse":
		if exit == 128 && strings.Contains(errMsg, "no upstream configured for branch") {
			return true
		}
	case "cat-file":
		if exit == 128 && strings.Contains(errMsg, "exists on disk, but not in the index") {
			return true
		}
	}
	return false
}

func logGitFailure(dir string, args []string, err error, stderr []byte) {
	if isExpectedGitProbeFailure(args, err, stderr) {
		return
	}
	operation := ""
	if len(args) > 0 {
		operation = args[0]
	}
	errText := summarizeLogStderr(stderr)
	var msg string
	if errText != "" {
		msg = fmt.Sprintf("git failed repo=%q operation=%q error=%q stderr=%q", dir, operation, err, errText)
	} else {
		msg = fmt.Sprintf("git failed repo=%q operation=%q error=%q", dir, operation, err)
	}
	if !gitFailureLogAllowed(msg) {
		return
	}
	log.Print(msg)
	crashlog.Breadcrumb(msg)
}

func summarizeLogStderr(raw []byte) string {
	const maxLogStderr = 512
	s := strings.TrimSpace(redactGitText(string(raw)))
	if s == "" {
		return ""
	}
	if len(s) > maxLogStderr {
		s = string(trimUTF8Prefix([]byte(s[:maxLogStderr]))) + "…"
	}
	return s
}

func gitFailureLogAllowed(key string) bool {
	gitFailureLog.Lock()
	defer gitFailureLog.Unlock()
	now := time.Now()
	if gitFailureLog.last == nil {
		gitFailureLog.last = make(map[string]time.Time)
	}
	if at, ok := gitFailureLog.last[key]; ok && now.Sub(at) < gitFailureLogInterval {
		return false
	}
	if len(gitFailureLog.last) >= gitFailureLogMaxKeys {
		for k, at := range gitFailureLog.last {
			if now.Sub(at) >= gitFailureLogInterval {
				delete(gitFailureLog.last, k)
			}
		}
		if len(gitFailureLog.last) >= gitFailureLogMaxKeys {
			var oldestKey string
			var oldestAt time.Time
			for k, at := range gitFailureLog.last {
				if oldestKey == "" || at.Before(oldestAt) {
					oldestKey, oldestAt = k, at
				}
			}
			delete(gitFailureLog.last, oldestKey)
		}
	}
	gitFailureLog.last[key] = now
	return true
}

func splitByte(sep byte) bufio.SplitFunc {
	return func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, sep); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	}
}

var (
	shortstatFiles = regexp.MustCompile(`(\d+) files? changed`)
	shortstatAdds  = regexp.MustCompile(`(\d+) insertions?\(\+\)`)
	shortstatDels  = regexp.MustCompile(`(\d+) deletions?\(-\)`)
)

// splitShortstat 去掉 --shortstat 跟在记录尾部的统计块，返回新增+删除的行数。
// 记录里第一个换行之前才是格式字段，之后是 Git 自己打印的统计行。
// 合并提交默认不产生 diff，因此不会带统计块，此时返回 -1。
func splitShortstat(rec string) (body string, lines int32) {
	i := strings.IndexByte(rec, '\n')
	if i < 0 {
		return rec, -1
	}
	body, block := rec[:i], rec[i+1:]
	if shortstatFiles.FindStringSubmatch(block) == nil {
		return body, -1
	}
	adds, dels := shortstatCount(shortstatAdds, block), shortstatCount(shortstatDels, block)
	total := int64(adds) + int64(dels)
	if total > 1<<31-1 {
		total = 1<<31 - 1
	}
	return body, int32(total)
}

func shortstatCount(re *regexp.Regexp, block string) int32 {
	m := re.FindStringSubmatch(block)
	if m == nil {
		return 0
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 1<<31 - 1
	}
	return int32(min(n, 1<<31-1))
}

func parseCommitRecord(rec string, pools ...*provenanceTable) (commit, error) {
	fields := strings.Split(rec, "\x1f")
	if len(fields) < 5 {
		return commit{}, errors.New("无法解析提交记录")
	}
	hash, err := parseHash(fields[0])
	if err != nil {
		return commit{}, err
	}
	var parents [][20]byte
	if strings.TrimSpace(fields[1]) != "" {
		for _, p := range strings.Fields(fields[1]) {
			h, err := parseHash(p)
			if err != nil {
				return commit{}, err
			}
			parents = append(parents, h)
		}
	}
	when, err := strconv.ParseInt(strings.TrimSpace(fields[3]), 10, 64)
	if err != nil {
		return commit{}, errors.New("无法解析提交时间")
	}
	var prov uint16
	if len(pools) > 0 && len(fields) >= 6 {
		prov = pools[0].Intern(parseProvenance(fields[len(fields)-1]))
		fields = fields[:len(fields)-1]
	}
	subject := strings.Join(fields[4:], "\x1f")
	if len(pools) > 0 {
		subject = strings.Clone(subject)
	}
	return commit{
		prov:    prov,
		hash:    hash,
		parents: parents,
		author:  fields[2],
		when:    when,
		subject: subject,
	}, nil
}

func parseHash(s string) ([20]byte, error) {
	var h [20]byte
	s = strings.TrimSpace(s)
	if len(s) != 40 {
		return h, fmt.Errorf("无法解析哈希 %q", s)
	}
	_, err := hex.Decode(h[:], []byte(s))
	if err != nil {
		return h, fmt.Errorf("无法解析哈希 %q", s)
	}
	return h, nil
}

func hashHex(h [20]byte) string { return hex.EncodeToString(h[:]) }

// hashSet is the render-side form of the sync sides: the row asks whether its
// hash is in the set, never where in a slice it is.
func hashSet(hashes [][20]byte) map[[20]byte]bool {
	if len(hashes) == 0 {
		return nil
	}
	set := make(map[[20]byte]bool, len(hashes))
	for _, h := range hashes {
		set[h] = true
	}
	return set
}

func shortHash(h [20]byte) string { return hashHex(h)[:7] }

type refKind uint8

const (
	refBranch refKind = iota
	refRemote
	refTag
)

type refInfo struct {
	name string
	kind refKind
}

type repoMeta struct {
	ringStatus       string
	stamp            ringStamp
	operation        string
	branch           string
	head             [20]byte
	refs             map[[20]byte][]refInfo
	ahead            int
	behind           int
	incoming         [][20]byte
	outgoing         [][20]byte
	upstream         string
	hasUpstream      bool
	worktrees        []repoWorktree // nil 表示「不知道」，分页重建或查询失败的 meta 用它保留已有列表。
	worktreesChecked time.Time
	worktreeParent   string
	worktreeAdminDir string
	worktreeAdminID  string
}

var errRepoUnavailable = errors.New("仓库不可用：.git 已被删除或无法访问。恢复 .git 或重新初始化后将自动重新加载；git init 不会恢复原提交历史。")

func isRepoUnavailable(err error) bool {
	return err != nil && (errors.Is(err, errRepoUnavailable) ||
		strings.Contains(err.Error(), "not a git repository") ||
		strings.Contains(err.Error(), "gitfile does not point to a valid repository"))
}

func loadMeta(ctx context.Context, dir string) (repoMeta, error) {
	var m repoMeta
	if !isGitWorkTree(dir) {
		return m, errRepoUnavailable
	}
	m.refs = map[[20]byte][]refInfo{}
	if branch, err := runGit(ctx, dir, "symbolic-ref", "-q", "--short", "HEAD"); err == nil {
		m.branch = strings.TrimSpace(string(branch))
	} else if short, serr := runGit(ctx, dir, "rev-parse", "--short", "HEAD"); serr == nil {
		m.branch = "分离头指针 " + strings.TrimSpace(string(short))
	} else {
		m.branch = "尚无提交"
	}
	if head, err := runGit(ctx, dir, "rev-parse", "HEAD"); err == nil {
		if h, herr := parseHash(string(head)); herr == nil {
			m.head = h
		}
	}
	sync, _ := queryTrackingStatus(ctx, dir)
	m.hasUpstream = sync.hasUpstream
	m.upstream = sync.upstream
	m.ahead = sync.ahead
	m.behind = sync.behind
	m.incoming = sync.incoming
	m.outgoing = sync.outgoing
	rawRefs, err := runGit(ctx, dir, "for-each-ref", "--format=%(objectname) %(refname) %(*objectname)")
	if err != nil {
		if isRepoUnavailable(err) {
			return m, errRepoUnavailable
		}
		return m, err
	}
	m.refs = parseRefs(rawRefs)
	// 工作树只是附加信息：读不到时保持 nil，不覆盖既有缓存；非 nil 的空切片表示确实没有。
	if isDockerRepoPath(dir) {
		m.worktrees = []repoWorktree{}
	} else {
		checkedAt := time.Now()
		if linked, mainWt, werr := listWorktreesWithMain(ctx, dir); werr == nil {
			m.worktrees = linked
			m.worktreesChecked = checkedAt
			if mainWt != "" && !sameWorktreePath(mainWt, dir) {
				m.worktreeParent = mainWt
				m.worktreeAdminDir, m.worktreeAdminID = resolveLinkedWorktreeIdentity(dir)
			}
		}
	}
	m.operation, err = operationState(ctx, dir)
	if err != nil {
		return m, err
	}
	return m, nil
}

// listWorktrees 读这个仓库的 linked worktree。主工作树不在结果里：它就是侧栏里
// 的仓库行本身，重复成子行没有意义。
func listWorktrees(ctx context.Context, dir string) ([]repoWorktree, error) {
	linked, _, err := listWorktreesWithMain(ctx, dir)
	return linked, err
}

func listWorktreesWithMain(ctx context.Context, dir string) ([]repoWorktree, string, error) {
	raw, err := runGit(ctx, dir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, "", err
	}
	all := parseWorktreeListForRepo(dir, raw)
	var mainPath string
	if len(all) > 0 {
		mainPath = all[0].path
	}
	self := canonicalRepoDir(dir)
	_, _, isWSLRepo := parseWSLUNCPath(dir)
	isDocker := isDockerRepoPath(dir)
	linked := make([]repoWorktree, 0, len(all))
	for i, wt := range all {
		// git 把主工作树排在第一条；从 linked worktree 里读时它的路径也不等于 dir，
		// 所以位置和路径两条都算数。
		if i == 0 || wt.path == self {
			continue
		}
		if wt.prunable == "" && !isDocker && !isWSLRepo {
			wt.adminDir, wt.adminID = resolveLinkedWorktreeIdentity(wt.path)
		}
		linked = append(linked, wt)
	}
	return linked, mainPath, nil
}

func parseWorktreeListForRepo(repoDir string, raw []byte) []repoWorktree {
	wslDistro, _, isWSLRepo := parseWSLUNCPath(repoDir)
	var out []repoWorktree
	var cur repoWorktree
	started := false
	flush := func() {
		if !started {
			return
		}
		if isWSLRepo && strings.HasPrefix(cur.path, "/") {
			cur.path = formatWSLUNCPath(wslDistro, cur.path)
		}
		cur.path = canonicalRepoDir(cur.path)
		out = append(out, cur)
		cur, started = repoWorktree{}, false
	}
	for _, field := range strings.Split(string(raw), "\x00") {
		if field == "" {
			flush()
			continue
		}
		key, value, _ := strings.Cut(field, " ")
		switch key {
		case "worktree":
			flush()
			cur.path, started = value, true
		case "HEAD":
			if h, err := parseHash(value); err == nil {
				cur.head = h
			}
		case "branch":
			cur.branch = strings.TrimPrefix(value, "refs/heads/")
		case "detached":
			cur.detached = true
		case "locked":
			// 没有 reason 时 porcelain 只有一个 locked 词，这里也留一个非空值，
			// 「locked 非空即锁定」对两种写法都成立。
			cur.locked = value
			if cur.locked == "" {
				cur.locked = worktreeMarkLocked
			}
		case "prunable":
			cur.prunable = value
			if cur.prunable == "" {
				cur.prunable = worktreeMarkPrunable
			}
		case "bare":
			cur.bare = true
		}
	}
	flush()
	return out
}

func parseRefs(raw []byte) map[[20]byte][]refInfo {
	refs := map[[20]byte][]refInfo{}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		name := f[1]
		var kind refKind
		var label string
		switch {
		case strings.HasPrefix(name, "refs/heads/"):
			kind, label = refBranch, name[len("refs/heads/"):]
		case strings.HasPrefix(name, "refs/remotes/"):
			kind, label = refRemote, name[len("refs/remotes/"):]
		case strings.HasPrefix(name, "refs/tags/"):
			kind, label = refTag, name[len("refs/tags/"):]
		default:
			continue
		}
		hashStr := f[0]
		if len(f) >= 3 && len(f[2]) == 40 {
			hashStr = f[2]
		}
		h, err := parseHash(hashStr)
		if err != nil {
			continue
		}
		refs[h] = append(refs[h], refInfo{name: label, kind: kind})
	}
	for h, list := range refs {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].kind != list[j].kind {
				return list[i].kind < list[j].kind
			}
			return list[i].name < list[j].name
		})
		refs[h] = list
	}
	return refs
}

func resolveCommit(ctx context.Context, dir, ref string) ([20]byte, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return zeroHash, errors.New("请输入分支、标签或哈希")
	}
	out, err := runGit(ctx, dir, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		if missingRevision(err) {
			return zeroHash, fmt.Errorf("找不到「%s」这个提交、分支或标签", ref)
		}
		return zeroHash, err
	}
	return parseHash(string(out))
}

func missingRevision(err error) bool {
	s := err.Error()
	return strings.Contains(s, "Needed a single revision") ||
		strings.Contains(s, "unknown revision") ||
		strings.Contains(s, "Not a valid object") ||
		strings.Contains(s, "bad revision") ||
		strings.Contains(s, "ambiguous argument") ||
		strings.Contains(s, "invalid object name")
}

func mergeBase(ctx context.Context, dir string, a, b [20]byte) ([20]byte, error) {
	out, err := runGit(ctx, dir, "merge-base", hashHex(a), hashHex(b))
	if err != nil {
		return zeroHash, err
	}
	return parseHash(string(out))
}

// fileSide 说文件列表里一行属于未提交改动的哪一侧。暂存和未暂存各自成组，
// 同一文件两侧都有改动时会出现两行，各自的 diff 基准不同。
type fileSide uint8

const (
	// sideNone 是不分侧的列表：提交之间的对比，以及没有索引参与的树。
	sideNone fileSide = iota
	sideConflict
	sideStaged
	sideUnstaged
	sideUntracked
)

func (s fileSide) key() string {
	switch s {
	case sideConflict:
		return "conflict"
	case sideStaged:
		return "staged"
	case sideUnstaged:
		return "unstaged"
	case sideUntracked:
		return "untracked"
	}
	return ""
}

// groupFileSides 说这批文件该不该按冲突 / 已暂存 / 未暂存 / 未跟踪分组：存在冲突或至少有两组时，
// 分组带来明确的结构信息；只剩一组时不再加多余标题。
// 只看仓库状态，不看筛选后的可见行：筛选只改变列表显示哪些文件，不应该让分组标题和
// 批量操作在筛选时跳位置。
func groupFileSides(files []fileChange) bool {
	var conflict, staged, unstaged, untracked bool
	for _, f := range files {
		switch f.side {
		case sideConflict:
			conflict = true
		case sideStaged:
			staged = true
		case sideUnstaged:
			unstaged = true
		case sideUntracked:
			untracked = true
		}
	}
	sides := 0
	for _, has := range []bool{staged, unstaged, untracked} {
		if has {
			sides++
		}
	}
	return conflict || sides >= 2
}

// fileSideTitle 是分组标题：布局已经说明分组，标题只说这一组是什么。
func fileSideTitle(s fileSide) string {
	switch s {
	case sideConflict:
		return tr("冲突")
	case sideStaged:
		return tr("已暂存")
	case sideUnstaged:
		return tr("未暂存")
	case sideUntracked:
		return tr("未跟踪")
	}
	return ""
}

// lineStat 是一侧的行数统计。索引侧是 HEAD→index，工作区侧是 index→工作区，
// 两侧分开算，行上的 +N/-N 才对得上点开看到的 diff。
type lineStat struct {
	added, deleted int
	binary         bool
	has            bool
}

type fileChange struct {
	status         string
	path           string
	oldPath        string
	extra          string
	added, deleted int
	binary         bool
	hasStat        bool

	indexStatus, workStatus byte
	worktreeVersion         string
	indexVersion            string

	side fileSide
	// 工作区原始文件带着两侧的统计，拆成两行时各取一侧。
	stagedStat, unstagedStat lineStat
}

// rowKey 是文件列表里一行的身份。未提交改动的两侧同名文件是两行，
// 已读、笔记、文件标签页都按它区分。
func (f fileChange) rowKey() string {
	if f.side == sideNone {
		return f.path
	}
	return f.side.key() + "\x00" + f.path
}

func (f fileChange) label() string {
	name := displayPath(f.path)
	if f.oldPath != "" && f.oldPath != f.path {
		name = displayPath(f.oldPath) + " → " + displayPath(f.path)
	}
	word := f.extra
	if word == "" {
		word = statusLetter(f.status)
		if word == "?" {
			word = ""
		}
	}
	if word == "" {
		return name
	}
	return word + "  " + name
}

// rowLabel 是读屏用的行名。两侧是两条不同的 diff，只在分侧时带头。
func (f fileChange) rowLabel() string {
	if f.side == sideNone {
		return f.label()
	}
	return fileSideTitle(f.side) + " " + f.label()
}

func (f fileChange) fullPath() string {
	if f.oldPath != "" && f.oldPath != f.path {
		return f.oldPath + " → " + f.path
	}
	return f.path
}

func statusWord(st string) string {
	switch statusLetter(st) {
	case "M":
		return "修改"
	case "A":
		return "新增"
	case "D":
		return "删除"
	case "R":
		return "重命名"
	case "C":
		return "复制"
	case "U":
		return "冲突"
	case "T":
		return "类型变更"
	default:
		return statusLetter(st)
	}
}

func compareFiles(ctx context.Context, dir, from, to string) ([]fileChange, error) {
	return loadFileChanges(ctx, dir, "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-M", "-z", from, to, "--")
}

// commitFiles 是一条提交相对第一父提交的文件列表。没有父提交时相对空树。
func commitFiles(ctx context.Context, dir string, hash [20]byte, parents [][20]byte) ([]fileChange, error) {
	if len(parents) == 0 {
		return loadFileChanges(ctx, dir, "diff-tree", "-r", "--root", "--no-commit-id", "--no-ext-diff", "--no-textconv", "--name-status", "-M", "-z", hashHex(hash), "--")
	}
	return compareFiles(ctx, dir, hashHex(parents[0]), hashHex(hash))
}

// Git emits NUL-delimited raw records followed by the numstat records for the same diff.
func loadFileChanges(ctx context.Context, dir string, args ...string) ([]fileChange, error) {
	combined := make([]string, 0, len(args)+1)
	for _, arg := range args {
		if arg == "--name-status" {
			combined = append(combined, "--raw", "--numstat")
		} else {
			combined = append(combined, arg)
		}
	}
	out, err := runGit(ctx, dir, combined...)
	if err == nil {
		return parseRawNumStatZ(out), nil
	}
	if ctx.Err() != nil || isRepoUnavailable(err) || isGitUnavailable(err) {
		return nil, err
	}
	// A partial clone may be able to list paths even when content or stats are unavailable.
	out, fallbackErr := runGit(ctx, dir, args...)
	if fallbackErr != nil {
		return nil, fallbackErr
	}
	return parseNameStatusZ(out), nil
}

func parseRawNumStatZ(b []byte) []fileChange {
	var files []fileChange
	for len(b) > 0 && b[0] == ':' {
		header, rest, ok := bytes.Cut(b, []byte{0})
		if !ok {
			break
		}
		i := bytes.LastIndexByte(header, ' ')
		if i < 0 || i+1 == len(header) {
			break
		}
		path, rest, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			break
		}
		status := string(header[i+1 : i+2])
		file := fileChange{status: status, path: string(path)}
		if status == "R" || status == "C" {
			path, rest, ok = bytes.Cut(rest, []byte{0})
			if !ok {
				break
			}
			file.oldPath, file.path = file.path, string(path)
		}
		files = append(files, file)
		b = rest
	}
	applyNumStat(files, parseNumStatZ(b))
	return files
}

// parseNameStatusZ 解析 git diff --name-status -z。
// 重命名是 R100\0旧路径\0新路径\0。
func parseNameStatusZ(b []byte) []fileChange {
	parts := bytes.Split(b, []byte{0})
	var out []fileChange
	for i := 0; i < len(parts); {
		if len(parts[i]) == 0 {
			i++
			continue
		}
		st := string(parts[i])
		i++
		if i >= len(parts) {
			break
		}
		first := string(parts[i])
		i++
		ch := fileChange{status: statusLetter(st), path: first}
		if st != "" && (st[0] == 'R' || st[0] == 'C') {
			if i < len(parts) {
				ch.oldPath = first
				ch.path = string(parts[i])
				i++
			}
		}
		out = append(out, ch)
	}
	return out
}

type fileStat struct {
	path, oldPath  string
	added, deleted int
	binary         bool
}

// parseNumStatZ 解析 git diff --numstat -z。
// 普通文件是 增 TAB 删 TAB 路径 NUL。
// 重命名是 增 TAB 删 TAB NUL 旧路径 NUL 新路径 NUL。
// 二进制是 - TAB - TAB 路径 NUL。
func parseNumStatZ(b []byte) []fileStat {
	var out []fileStat
	for i := 0; i < len(b); {
		if b[i] == 0 {
			i++
			continue
		}
		n := bytes.IndexByte(b[i:], 0)
		if n < 0 {
			break
		}
		prefix := b[i : i+n]
		i += n + 1
		tab1 := bytes.IndexByte(prefix, '\t')
		if tab1 < 0 {
			continue
		}
		tab2 := bytes.IndexByte(prefix[tab1+1:], '\t')
		if tab2 < 0 {
			continue
		}
		tab2 += tab1 + 1
		addedStr := string(prefix[:tab1])
		deletedStr := string(prefix[tab1+1 : tab2])
		rest := prefix[tab2+1:]
		st := fileStat{}
		switch {
		case addedStr == "-" && deletedStr == "-":
			st.binary = true
		default:
			var err1, err2 error
			st.added, err1 = strconv.Atoi(addedStr)
			st.deleted, err2 = strconv.Atoi(deletedStr)
			if err1 != nil || err2 != nil {
				continue
			}
		}
		if len(rest) == 0 {
			if i >= len(b) {
				break
			}
			n1 := bytes.IndexByte(b[i:], 0)
			if n1 < 0 {
				break
			}
			st.oldPath = string(b[i : i+n1])
			i += n1 + 1
			n2 := bytes.IndexByte(b[i:], 0)
			if n2 < 0 {
				st.path = string(b[i:])
				i = len(b)
			} else {
				st.path = string(b[i : i+n2])
				i += n2 + 1
			}
		} else {
			st.path = string(rest)
		}
		if st.path == "" {
			continue
		}
		out = append(out, st)
	}
	return out
}

func applyNumStat(files []fileChange, stats []fileStat) {
	byPath := make(map[string]int, len(files))
	byRename := make(map[string]int)
	for i, f := range files {
		byPath[f.path] = i
		if f.oldPath != "" {
			byRename[f.oldPath+"\x00"+f.path] = i
		}
	}
	for _, s := range stats {
		i, ok := -1, false
		if s.oldPath != "" {
			i, ok = byRename[s.oldPath+"\x00"+s.path]
		}
		if !ok {
			i, ok = byPath[s.path]
		}
		if !ok {
			continue
		}
		files[i].added = s.added
		files[i].deleted = s.deleted
		files[i].binary = s.binary
		files[i].hasStat = true
	}
}

func statusLetter(st string) string {
	for _, r := range st {
		if r != ' ' && r != '.' {
			return string(r)
		}
	}
	return "?"
}

// readBlob 读取 rev:path。文件不存在时返回空内容。过大或二进制时 note 非空。
func readBlob(ctx context.Context, dir, rev, path string) ([]byte, string, error) {
	if rev == "" || path == "" {
		return nil, "", nil
	}
	return readBlobSpec(ctx, dir, path, rev+":"+path)
}

// readIndexBlob 读取暂存区里的文件内容。暂存侧的 diff 以它为新的那一侧，
// 未暂存侧以它为旧的。
func readIndexBlob(ctx context.Context, dir, path string) ([]byte, string, error) {
	if path == "" {
		return nil, "", nil
	}
	return readBlobSpec(ctx, dir, path, ":"+path)
}

func readBlobSpec(ctx context.Context, dir, path, spec string) ([]byte, string, error) {
	sizeOut, err := runGit(ctx, dir, "cat-file", "-s", spec)
	if err != nil {
		if missingBlob(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	size, _ := strconv.ParseInt(strings.TrimSpace(string(sizeOut)), 10, 64)
	limit := int64(maxDiffBytes)
	if isImageFile(path) {
		limit = 32 << 20
	}
	if size > limit {
		return nil, fmt.Sprintf("文件过大（%d 字节），未载入", size), nil
	}
	data, err := runGitLimit(ctx, dir, int(limit+1), "cat-file", "blob", spec)
	if err != nil {
		if missingBlob(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	if isImageFile(path) {
		return data, "", nil
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Sprintf("二进制文件（%d 字节）", len(data)), nil
	}
	return data, "", nil
}

func missingBlob(err error) bool {
	s := err.Error()
	return strings.Contains(s, "does not exist") ||
		strings.Contains(s, "exists on disk") ||
		strings.Contains(s, "Not a valid object") ||
		strings.Contains(s, "bad file")
}

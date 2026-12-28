package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"
	"time"
)

const repoSearchMaxBytes = 4 << 20

var errSearchOutputLimit = errors.New("search output exceeded limit")

type repoSearchMatch struct {
	Path string
	Line int
	Text string
}

// searchRepoContent runs literal `git grep` against either the working tree
// (rev == "") or a specific revision, skipping binary files. Output is streamed
// and the child process is stopped as soon as limit matches are collected.
func searchRepoContent(ctx context.Context, dir, query, rev string, limit int) ([]repoSearchMatch, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rev = strings.TrimSpace(rev)
	args := []string{"grep", "-n", "-I", "--no-color", "-F", "-z", "-e", q}
	if rev != "" && rev != "worktree" {
		args = append(args, rev)
	}

	key := canonicalRepoDir(dir)
	releaseLane, err := acquireRepoLanes(ctx, key, gitCommandLane(args))
	if err != nil {
		return nil, err
	}
	defer releaseLane()
	if err := acquireGit(ctx); err != nil {
		return nil, err
	}
	defer func() { <-gitSlots }()

	commandCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd, bin, err := prepareGitCommand(commandCtx, dir, nil, gitArgs(args...)...)
	if err != nil {
		logGitFailure(dir, args, err, nil)
		return nil, err
	}
	stderr := limitedBuffer{limit: 64 << 10}
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	callID := gitLog.BeginStream(dir, args)
	started := time.Now()
	status, exit := gitCallFailed, -1
	defer func() {
		gitLog.Finish(callID, status, time.Since(started), exit, nil, decodeWSLCommandOutput(dir, stderr.Bytes()))
	}()

	stopRead := context.AfterFunc(commandCtx, func() { _ = stdout.Close() })
	defer stopRead()
	if err := cmd.Start(); err != nil {
		if target, ok := parseDockerRepoKey(dir); ok {
			err = dockerRunError(target, bin, err, nil)
		} else {
			err = gitExecError(bin, err)
		}
		logGitFailure(dir, args, err, nil)
		return nil, wrapGitCallError(callID, err)
	}

	matches, stopped, overflow, readErr := readSearchStream(stdout, rev, limit, repoSearchMaxBytes)
	if stopped || overflow || readErr != nil || ctx.Err() != nil {
		_ = stdout.Close()
		cancel()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	waitErr := cmd.Wait()
	exit = gitExitCode(waitErr)
	decodedErr := decodeWSLCommandOutput(dir, stderr.Bytes())

	if ctx.Err() != nil {
		status = gitCallCancelled
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status = gitCallFailed
			logGitFailure(dir, args, ctx.Err(), decodedErr)
		}
		return nil, wrapGitCallError(callID, fmt.Errorf("git 超时或已取消：%w", ctx.Err()))
	}
	if stopped {
		status = gitCallOK
		return matches, nil
	}
	if overflow {
		log.Printf("git output limit exceeded repo=%q limit=%d", dir, repoSearchMaxBytes)
		err := fmt.Errorf("Git 输出超过 %d 字节，请缩小读取范围", repoSearchMaxBytes)
		return nil, wrapGitCallError(callID, err)
	}
	if readErr != nil {
		logGitFailure(dir, args, readErr, decodedErr)
		return nil, wrapGitCallError(callID, readErr)
	}
	if target, ok := parseDockerRepoKey(dir); ok {
		waitErr = dockerRunError(target, bin, waitErr, decodedErr)
	} else {
		waitErr = gitExecError(bin, waitErr)
	}
	if waitErr != nil {
		if isGitUnavailable(waitErr) || isDockerUnavailable(waitErr) || dockerTargetMessage(waitErr) {
			logGitFailure(dir, args, waitErr, decodedErr)
			return nil, wrapGitCallError(callID, waitErr)
		}
		// git grep exits 1 when there are zero matches; treat that as empty result.
		if exit == 1 {
			status = gitCallOK
			return nil, nil
		}
		logGitFailure(dir, args, waitErr, decodedErr)
		msg := strings.TrimSpace(string(decodedErr))
		if msg == "" {
			msg = waitErr.Error()
		}
		return nil, wrapGitCallErrorWithExit(callID, exit, errors.New(trimMsg(msg)))
	}
	status = gitCallOK
	return matches, nil
}

// readSearchStream parses `git grep -n -I --no-color -F -z` output record by record:
//
//	modern Git: <path>\x00<line>\x00<text>\n
//	older Git:  <path>\x00<line>:<text>\n
//
// Reading stops immediately once limit matches are collected or maxBytes is exceeded.
func readSearchStream(r io.Reader, rev string, limit, maxBytes int) (matches []repoSearchMatch, stopped, overflow bool, err error) {
	br := bufio.NewReaderSize(r, 16*1024)
	consumed := 0
	revPrefix := ""
	if rev != "" && rev != "worktree" {
		revPrefix = rev + ":"
	}
	readUntil := func(delim byte, keep bool) (string, bool, error) {
		var buf []byte
		for {
			frag, rerr := br.ReadSlice(delim)
			consumed += len(frag)
			if consumed > maxBytes {
				return "", false, errSearchOutputLimit
			}
			if rerr == bufio.ErrBufferFull {
				if keep {
					buf = append(buf, frag...)
				}
				continue
			}
			if rerr != nil {
				if rerr == io.EOF {
					if len(frag) == 0 && len(buf) == 0 {
						return "", true, io.EOF
					}
					if !keep {
						return "", true, nil
					}
					if len(buf) == 0 {
						return string(frag), true, nil
					}
					buf = append(buf, frag...)
					return string(buf), true, nil
				}
				return "", false, rerr
			}
			frag = frag[:len(frag)-1]
			if !keep {
				return "", false, nil
			}
			if len(buf) == 0 {
				return string(frag), false, nil
			}
			buf = append(buf, frag...)
			return string(buf), false, nil
		}
	}
	readLineField := func() (lineStr string, eof bool, ok bool, err error) {
		var buf [32]byte
		n := 0
		for {
			b, rerr := br.ReadByte()
			if rerr != nil {
				if rerr == io.EOF {
					return "", true, false, nil
				}
				return "", false, false, rerr
			}
			consumed++
			if consumed > maxBytes {
				return "", false, false, errSearchOutputLimit
			}
			if b == 0 || b == ':' {
				return string(buf[:n]), false, true, nil
			}
			if b == '\n' {
				return "", false, false, nil
			}
			if n < len(buf) {
				buf[n] = b
				n++
			} else {
				if _, _, skipErr := readUntil('\n', false); skipErr == errSearchOutputLimit {
					return "", false, false, errSearchOutputLimit
				} else if skipErr != nil && skipErr != io.EOF {
					return "", false, false, skipErr
				}
				return "", false, false, nil
			}
		}
	}
	for {
		pathPart, eof, rerr := readUntil(0, true)
		if rerr == errSearchOutputLimit {
			return matches, false, true, nil
		}
		if rerr == io.EOF || eof {
			return matches, false, false, nil
		}
		if rerr != nil {
			return matches, false, false, rerr
		}
		lineStr, lineEOF, ok, rerr := readLineField()
		if rerr == errSearchOutputLimit {
			return matches, false, true, nil
		}
		if rerr != nil {
			return matches, false, false, rerr
		}
		if lineEOF {
			return matches, false, false, nil
		}
		if !ok {
			continue
		}
		lineNum, convErr := strconv.Atoi(lineStr)
		if convErr != nil {
			if _, _, skipErr := readUntil('\n', false); skipErr == errSearchOutputLimit {
				return matches, false, true, nil
			} else if skipErr != nil && skipErr != io.EOF {
				return matches, false, false, skipErr
			}
			continue
		}
		text, _, rerr := readUntil('\n', true)
		if rerr == errSearchOutputLimit {
			return matches, false, true, nil
		}
		if rerr != nil && rerr != io.EOF {
			return matches, false, false, rerr
		}
		if revPrefix != "" {
			pathPart = strings.TrimPrefix(pathPart, revPrefix)
		}
		matches = append(matches, repoSearchMatch{
			Path: pathPart,
			Line: lineNum,
			Text: text,
		})
		if len(matches) >= limit {
			return matches, true, false, nil
		}
	}
}

// Copyright 2026 MiniFactory contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	gitTimeout = 30 * time.Second
	goTimeout  = 2 * time.Minute
	testCap    = 128 << 10
	diffCap    = 6 << 10
)

type capped struct {
	b     bytes.Buffer
	limit int
	more  bool
}

func (b *capped) Write(p []byte) (int, error) {
	n := len(p)
	if left := b.limit - b.b.Len(); len(p) > left {
		b.more = true
		p = p[:left]
	}
	_, _ = b.b.Write(p)
	return n, nil
}

func run(exe, dir string, env []string, timeout time.Duration, limit int, args ...string) ([]byte, bool, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, env, 2*time.Second
	buf := capped{limit: limit}
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	if ctx.Err() != nil {
		return buf.b.Bytes(), buf.more, -1, fmt.Errorf("%s timed out", filepath.Base(exe))
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return buf.b.Bytes(), buf.more, exit.ExitCode(), nil
	}
	if err != nil {
		return buf.b.Bytes(), buf.more, -1, err
	}
	return buf.b.Bytes(), buf.more, 0, nil
}

func (w workshop) env() []string {
	return []string{
		"PATH=" + strings.Join([]string{filepath.Dir(w.gitExe), filepath.Dir(w.goExe), "/usr/bin", "/bin"}, ":"),
		"HOME=" + w.meta("home"), "XDG_CONFIG_HOME=" + w.meta("home"),
		"TMPDIR=" + w.meta("tmp"), "LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0",
		"GIT_ALLOW_PROTOCOL=", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
		"GOENV=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off",
		"GOVCS=*:off", "GOTELEMETRY=off", "CGO_ENABLED=0",
		"GOCACHE=" + w.meta("cache"), "GOPATH=" + w.meta("gopath"),
	}
}

func (w workshop) gitRun(dir string, limit int, args ...string) ([]byte, bool, error) {
	settings := []string{
		"-c", "core.hooksPath=" + w.meta("hooks"), "-c", "core.autocrlf=false",
		"-c", "user.name=MiniFactory Demo", "-c", "user.email=demo@example.invalid",
		"-c", "commit.gpgsign=false",
	}
	out, more, n, err := run(w.gitExe, dir, w.env(), gitTimeout, limit, append(settings, args...)...)
	if err != nil {
		return nil, false, err
	}
	if n != 0 {
		return nil, false, fmt.Errorf("git %s (exit %d): %s", args[0], n, strings.TrimSpace(string(out)))
	}
	return out, more, nil
}

func (w workshop) git(dir string, args ...string) (string, error) {
	out, more, err := w.gitRun(dir, testCap, args...)
	if err == nil && more {
		err = errors.New("git output exceeded its limit")
	}
	return strings.TrimSpace(string(out)), err
}

func (w workshop) cleanHead(dir, branch string) (string, error) {
	top, err := w.git(dir, "rev-parse", "--show-toplevel")
	if err != nil || top != dir {
		return "", fmt.Errorf("expected a Git worktree rooted at %s", dir)
	}
	ref, err := w.git(dir, "symbolic-ref", "--short", "HEAD")
	if err != nil || ref != branch {
		return "", fmt.Errorf("expected branch %s at %s", branch, dir)
	}
	status, err := w.git(dir, "status", "--porcelain=v1", "--untracked-files=all", "--ignored")
	if err != nil {
		return "", err
	}
	if status != "" {
		return "", fmt.Errorf("worktree is not clean: %s", dir)
	}
	return w.git(dir, "rev-parse", "--verify", "HEAD")
}

var goTestArgs = []string{"test", "-json", "-count=1", "-timeout=20s", "./..."}

func (w workshop) runTests(dir string) ([]byte, int, bool, error) {
	out, more, code, err := run(w.goExe, dir, w.env(), goTimeout, testCap, goTestArgs...)
	return out, code, more, err
}

func namedTests(output []byte) (passed int, failed []string) {
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(make([]byte, 4096), testCap)
	for scanner.Scan() {
		var event struct{ Action, Test string }
		if json.Unmarshal(scanner.Bytes(), &event) == nil && event.Test != "" {
			switch event.Action {
			case "pass":
				passed++
			case "fail":
				failed = append(failed, event.Test)
			}
		}
	}
	return passed, failed
}

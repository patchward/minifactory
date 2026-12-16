// Copyright 2026 MiniFactory contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	validID  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
	validSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

type ledger struct {
	Version int              `json:"version"`
	Tasks   map[string]*task `json:"tasks"`
}

type task struct {
	ID         string    `json:"id"`
	Writer     string    `json:"writer"`
	Goal       string    `json:"goal"`
	Base       string    `json:"base"`
	Candidate  string    `json:"candidate,omitempty"`
	Attempt    int       `json:"attempt,omitempty"`
	Check      *check    `json:"check,omitempty"`
	Review     *decision `json:"review,omitempty"`
	Integrated bool      `json:"integrated"`
}

type check struct {
	ExitCode int    `json:"exit_code"`
	Passed   int    `json:"named_tests_passed"`
	Usable   bool   `json:"usable"`
	Log      string `json:"log"`
	SHA256   string `json:"sha256"`
	Problem  string `json:"problem,omitempty"`
}

type decision struct {
	Reviewer string `json:"reviewer"`
	Verdict  string `json:"verdict"`
	SHA      string `json:"sha"`
	LogSHA   string `json:"log_sha256"`
	Note     string `json:"note"`
}

type reviewPacket struct {
	Task      *task    `json:"task"`
	Command   []string `json:"command"`
	Preview   string   `json:"diff_preview"`
	Truncated bool     `json:"diff_truncated"`
}

type workshop struct{ root, gitExe, goExe string }

func workshopAt(dir string) (workshop, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return workshop{}, err
	}
	if actual, walkErr := filepath.EvalSymlinks(root); walkErr == nil {
		root = actual
	} else if parent, parentErr := filepath.EvalSymlinks(filepath.Dir(root)); parentErr == nil {
		root = filepath.Join(parent, filepath.Base(root))
	}
	if len(root) > 1024 || strings.ContainsAny(root, "\r\n") {
		return workshop{}, errors.New("invalid workspace path")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return workshop{}, errors.New("Git is required on PATH")
	}
	goexe, err := exec.LookPath("go")
	if err != nil {
		return workshop{}, errors.New("Go SDK is required on PATH")
	}
	return workshop{root, git, goexe}, nil
}

func (w workshop) main() string            { return filepath.Join(w.root, "repo") }
func (w workshop) meta(name string) string { return filepath.Join(w.root, ".minifactory", name) }
func (w workshop) work(id string) string   { return filepath.Join(w.root, "work", id) }
func branch(id string) string              { return "mf/" + id }

func (w workshop) readLedger() (*ledger, error) {
	raw, err := os.ReadFile(w.meta("ledger.json"))
	if err != nil {
		return nil, fmt.Errorf("open a workspace created by demo: %w", err)
	}
	var l ledger
	if err := json.Unmarshal(raw, &l); err != nil || l.Version != 1 || l.Tasks == nil {
		return nil, errors.New("invalid workshop ledger")
	}
	return &l, nil
}

func (w workshop) save(l *ledger) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(w.meta(""), "ledger-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(raw, '\n'))
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), w.meta("ledger.json"))
}

func (w workshop) locked(fn func(*ledger) error) error {
	lock := w.meta("write.lock")
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("acquire workshop write lock: %w", err)
	}
	defer os.Remove(lock)
	_, err = fmt.Fprintln(f, os.Getpid())
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	l, err := w.readLedger()
	if err != nil {
		return err
	}
	return fn(l)
}

func (l *ledger) get(id string) (*task, error) {
	t := l.Tasks[id]
	if !validID.MatchString(id) || t == nil || t.ID != id || !validSHA.MatchString(t.Base) {
		return nil, fmt.Errorf("unknown or invalid task %q", id)
	}
	return t, nil
}

func shortText(s string, max int) bool {
	return len(s) <= max && strings.TrimSpace(s) != "" && utf8.ValidString(s)
}

func digest(data []byte) string {
	x := sha256.Sum256(data)
	return hex.EncodeToString(x[:])
}

func (w workshop) start(l *ledger, id, writer, goal string) (*task, error) {
	if !validID.MatchString(id) || !validID.MatchString(writer) || !shortText(goal, 512) {
		return nil, errors.New("task and writer need lower-case IDs; goal must be 1–512 UTF-8 bytes")
	}
	if _, exists := l.Tasks[id]; exists {
		return nil, fmt.Errorf("task %q already exists", id)
	}
	base, err := w.cleanHead(w.main(), "main")
	if err != nil {
		return nil, err
	}
	if _, err := w.git(w.main(), "worktree", "add", "-b", branch(id), w.work(id), base); err != nil {
		return nil, err
	}
	t := &task{ID: id, Writer: writer, Goal: goal, Base: base}
	l.Tasks[id] = t
	return t, w.save(l)
}

func (w workshop) submit(l *ledger, t *task) error {
	if t.Integrated {
		return errors.New("task is already integrated")
	}
	dir := w.work(t.ID)
	head, err := w.cleanHead(dir, branch(t.ID))
	if err != nil {
		return err
	}
	if head == t.Base {
		return errors.New("commit the task change before submitting")
	}
	if head == t.Candidate && t.Check != nil && t.Check.Usable {
		return errors.New("this candidate was checked already; submit a new commit to replace it")
	}
	if _, err := w.git(dir, "merge-base", "--is-ancestor", t.Base, head); err != nil {
		return fmt.Errorf("candidate is not descended from its recorded base: %w", err)
	}
	t.Candidate, t.Check, t.Review = head, nil, nil
	t.Attempt++
	if err := w.save(l); err != nil {
		return err
	}
	data, code, truncated, runErr := w.runTests(dir)
	passed, _ := namedTests(data)
	name := fmt.Sprintf("%s-%d.jsonl", t.ID, t.Attempt)
	logPath := w.meta(filepath.Join("logs", name))
	if err := os.WriteFile(logPath, data, 0600); err != nil {
		return err
	}
	after, postErr := w.cleanHead(dir, branch(t.ID))
	ok := runErr == nil && postErr == nil && after == head && code == 0 && !truncated && passed > 0
	t.Check = &check{ExitCode: code, Passed: passed, Usable: ok, Log: name, SHA256: digest(data)}
	switch {
	case runErr != nil:
		t.Check.Problem = runErr.Error()
	case truncated:
		t.Check.Problem = "test output exceeded its limit"
	case postErr != nil || after != head:
		t.Check.Problem = "candidate changed or became dirty during testing"
	case code != 0:
		t.Check.Problem = "test command failed"
	case passed == 0:
		t.Check.Problem = "no named test passed"
	}
	if err := w.save(l); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s; see .minifactory/logs/%s", t.Check.Problem, name)
	}
	return nil
}

func (w workshop) verify(t *task, sha string) error {
	if !validSHA.MatchString(sha) || sha != t.Candidate || t.Check == nil || !t.Check.Usable {
		return errors.New("expected an exact, successfully checked candidate SHA")
	}
	if t.Attempt <= 0 || t.Check.Log != fmt.Sprintf("%s-%d.jsonl", t.ID, t.Attempt) {
		return errors.New("unexpected test log path")
	}
	head, err := w.cleanHead(w.work(t.ID), branch(t.ID))
	if err != nil || head != sha {
		return errors.New("task worktree is dirty, missing, or no longer at the submitted SHA")
	}
	f, err := os.Open(w.meta(filepath.Join("logs", t.Check.Log)))
	if err != nil {
		return err
	}
	defer f.Close()
	data := make([]byte, testCap+1)
	n, readErr := io.ReadFull(f, data)
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
		return readErr
	}
	if n > testCap || digest(data[:n]) != t.Check.SHA256 {
		return errors.New("test log digest mismatch")
	}
	return nil
}

func (w workshop) packet(t *task) (*reviewPacket, error) {
	if err := w.verify(t, t.Candidate); err != nil {
		return nil, err
	}
	out, more, err := w.gitRun(w.work(t.ID), diffCap, "diff", "--no-color", "--no-ext-diff",
		"--no-textconv", "--no-renames", t.Base, t.Candidate, "--")
	if err != nil {
		return nil, err
	}
	return &reviewPacket{t, append([]string{"go"}, goTestArgs...), strings.ToValidUTF8(string(out), "?"), more}, nil
}

func (w workshop) review(l *ledger, t *task, sha, reviewer, verdict, note string) error {
	if t.Integrated || t.Review != nil {
		return errors.New("a verdict was already recorded for this submission")
	}
	if !validID.MatchString(reviewer) || reviewer == t.Writer || (verdict != "approve" && verdict != "changes") || !shortText(note, 512) {
		return errors.New("use a reviewer ID different from the writer, approve or changes, and a short note")
	}
	if err := w.verify(t, sha); err != nil {
		return err
	}
	t.Review = &decision{reviewer, verdict, sha, t.Check.SHA256, note}
	return w.save(l)
}

func (w workshop) integrate(l *ledger, t *task, sha string) error {
	if err := w.verify(t, sha); err != nil {
		return err
	}
	r := t.Review
	if r == nil || r.Verdict != "approve" || r.SHA != sha || r.LogSHA != t.Check.SHA256 || r.Reviewer == t.Writer {
		return errors.New("approval from a distinct reviewer is required for this exact candidate and log")
	}
	main, err := w.cleanHead(w.main(), "main")
	if err != nil {
		return err
	}
	if t.Integrated {
		return nil
	}
	if main != t.Base && main != sha {
		return errors.New("local main moved; start a fresh task from the new base")
	}
	if main != sha {
		if _, err := w.git(w.main(), "merge", "--ff-only", sha); err != nil {
			return err
		}
		if after, err := w.cleanHead(w.main(), "main"); err != nil || after != sha {
			return errors.New("could not verify integrated main")
		}
	}
	t.Integrated = true
	return w.save(l)
}

// Copyright 2026 MiniFactory contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBoundedOutput(t *testing.T) {
	b := capped{limit: 5}
	r := struct{ io.Reader }{strings.NewReader("a bounded preview")}
	n, err := io.Copy(&b, r)
	if err != nil || n != 17 || b.b.String() != "a bou" || !b.more {
		t.Fatalf("copied %d with err=%v; kept %q, more=%v", n, err, b.b.String(), b.more)
	}
}

func TestNamedTests(t *testing.T) {
	input := strings.Join([]string{
		`{"Action":"pass","Package":"example.invalid/demo"}`,
		`{"Action":"skip","Test":"TestSkip"}`,
		`{"Action":"output","Output":"not a separate test result"}`,
	}, "\n")
	if p, f := namedTests([]byte(input)); p != 0 || len(f) != 0 {
		t.Fatalf("package-only pass was counted: %d %v", p, f)
	}
	input += "\n" + `{"Action":"pass","Test":"TestHere"}` + "\n" + `{"Action":"fail","Test":"TestBroken"}`
	if p, f := namedTests([]byte(input)); p != 1 || len(f) != 1 || f[0] != "TestBroken" {
		t.Fatalf("unexpected named results: %d %v", p, f)
	}
}

func TestOfflineLifecycle(t *testing.T) {
	root := filepath.Join(t.TempDir(), "synthetic checkout")
	do := func(command string, args ...string) []byte {
		t.Helper()
		var out bytes.Buffer
		if err := cli(append([]string{command, root}, args...), &out); err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		return out.Bytes()
	}
	refuse := func(reason, command string, args ...string) {
		t.Helper()
		err := cli(append([]string{command, root}, args...), io.Discard)
		if err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("%s: want refusal containing %q, got %v", command, reason, err)
		}
	}
	write := func(path, contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var d demoReceipt
	if err := json.Unmarshal(do("demo"), &d); err != nil {
		t.Fatal(err)
	}
	first := d.Packet.Task
	if d.ControlExit != 1 || d.ControlSHA != digest(read(filepath.Join(root, d.ControlLog))) ||
		first.Check.Passed != 2 || first.Review != nil || first.Integrated || first.Base == first.Candidate {
		t.Fatalf("unexpected handoff: %#v / %#v", d, first)
	}
	w, err := workshopAt(root)
	if err != nil {
		t.Fatal(err)
	}
	g := func(dir string, args ...string) string {
		t.Helper()
		s, err := w.git(dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	integrateFirst := func() []byte { return do("integrate", first.ID, first.Candidate) }

	if head := g(w.main(), "rev-parse", "HEAD"); head != first.Base {
		t.Fatal("demo modified main before review")
	}
	refuse("approval", "integrate", first.ID, first.Candidate)
	refuse("different from the writer", "review", first.ID, first.Candidate, first.Writer, "approve", "Self review")
	refuse("exact", "review", first.ID, first.Base, "demo-reviewer", "approve", "Wrong commit")
	refuse("already exists", "start", first.ID, first.Writer, "Duplicate")
	write(w.meta("write.lock"), "busy")
	refuse("write lock", "integrate", first.ID, first.Candidate)
	if err := os.Remove(w.meta("write.lock")); err != nil {
		t.Fatal(err)
	}

	const second = "docs-note"
	do("start", second, "demo-writer", "Add a synthetic note")
	if !bytes.Contains(read(filepath.Join(w.work(second), "shipping.go")), []byte("subtotal > 5000")) ||
		!bytes.Contains(read(filepath.Join(w.work(first.ID), "shipping.go")), []byte("subtotal >= 5000")) {
		t.Fatal("worktrees leaked changes")
	}
	note := filepath.Join(w.work(second), "note.txt")
	write(note, strings.Repeat("x", 8000)+"\n")
	g(w.work(second), "add", "--", "note.txt")
	g(w.work(second), "commit", "-m", "First test note")
	var p reviewPacket
	if err := json.Unmarshal(do("submit", second), &p); err != nil ||
		!p.Truncated || len(p.Preview) > diffCap || p.Task.Check.Passed != 1 {
		t.Fatalf("unexpected second packet: %#v (%v)", p, err)
	}
	sha := p.Task.Candidate
	do("review", second, sha, "demo-reviewer", "changes", "Shorten the note")
	refuse("approval", "integrate", second, sha)

	write(note, "Free delivery terms are verified by the pricing tests.\n")
	g(w.work(second), "add", "--", "note.txt")
	g(w.work(second), "commit", "-m", "Shorten the note")
	p = reviewPacket{}
	if err := json.Unmarshal(do("submit", second), &p); err != nil {
		t.Fatal(err)
	}
	if p.Task.Review != nil || sha == p.Task.Candidate || p.Task.Attempt != 2 {
		t.Fatalf("resubmission reused a verdict or identity: %#v", p.Task)
	}
	do("review", second, p.Task.Candidate, "demo-reviewer", "approve", "Shortened")
	do("review", first.ID, first.Candidate, "demo-reviewer", "approve", "Matches the boundary cases")

	logPath := w.meta(filepath.Join("logs", first.Check.Log))
	original := read(logPath)
	write(logPath, "not the same log")
	refuse("digest mismatch", "integrate", first.ID, first.Candidate)
	write(logPath, string(original))
	dirty := filepath.Join(w.work(first.ID), "not-reviewed.txt")
	write(dirty, "new work")
	refuse("dirty", "integrate", first.ID, first.Candidate)
	if err := os.Remove(dirty); err != nil {
		t.Fatal(err)
	}
	integrateFirst()
	integrateFirst()
	if head := g(w.main(), "rev-parse", "HEAD"); head != first.Candidate {
		t.Fatalf("integrated %s, expected %s", head, first.Candidate)
	}
	refuse("local main moved", "integrate", second, p.Task.Candidate)
	var l ledger
	if err := json.Unmarshal(do("status"), &l); err != nil || !l.Tasks[first.ID].Integrated || l.Tasks[second].Integrated {
		t.Fatalf("unexpected final registry: %#v (%v)", l, err)
	}
}

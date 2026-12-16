// Copyright 2026 MiniFactory contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const sampleModule = "module example.invalid/shipping\n\ngo 1.22\n"

const sampleSource = `package shipping

// StandardFee returns the shipping fee in integer cents.
func StandardFee(subtotal int) int {
	if subtotal > 5000 {
		return 0
	}
	return 599
}
`

const sampleTests = `package shipping

import "testing"

func TestExistingStandardFeeCases(t *testing.T) {
	for _, tc := range []struct{ subtotal, fee int }{{4999, 599}, {5001, 0}} {
		if got := StandardFee(tc.subtotal); got != tc.fee {
			t.Errorf("subtotal %d: want fee %d, got %d", tc.subtotal, tc.fee, got)
		}
	}
}
`

const acceptanceTest = `
func TestFreeStandardDeliveryBoundary(t *testing.T) {
	if got := StandardFee(5000); got != 0 {
		t.Errorf("subtotal 5000: want fee 0, got %d", got)
	}
}
`

type demoReceipt struct {
	ControlExit int           `json:"control_exit_code"`
	ControlLog  string        `json:"control_log"`
	ControlSHA  string        `json:"control_log_sha256"`
	Packet      *reviewPacket `json:"review_packet"`
}

func demo(dir string) (*demoReceipt, error) {
	w, err := workshopAt(dir)
	if err != nil {
		return nil, err
	}
	if err := os.Mkdir(w.root, 0700); err != nil {
		return nil, fmt.Errorf("demo needs a new directory within an existing parent: %w", err)
	}
	dirs := []string{w.meta("home"), w.meta("cache"), w.meta("tmp"), w.meta("hooks"), w.meta("logs"), w.meta("gopath"), filepath.Dir(w.work("x"))}
	for _, sub := range dirs {
		if err := os.MkdirAll(sub, 0700); err != nil {
			return nil, err
		}
	}
	out, _, code, err := run(w.goExe, w.root, w.env(), gitTimeout, 4096, "version")
	if err != nil || code != 0 || !bytes.HasPrefix(out, []byte("go version go")) {
		return nil, errors.New("go on PATH is not a working Go SDK")
	}
	if _, err := w.git(w.root, "init", "--template=", "--object-format=sha1", "-b", "main", w.main()); err != nil {
		return nil, err
	}
	for name, contents := range map[string]string{
		"go.mod": sampleModule, "shipping.go": sampleSource, "shipping_test.go": sampleTests,
	} {
		if err := os.WriteFile(filepath.Join(w.main(), name), []byte(contents), 0600); err != nil {
			return nil, err
		}
	}
	if _, err := w.git(w.main(), "add", "--", "go.mod", "shipping.go", "shipping_test.go"); err != nil {
		return nil, err
	}
	if _, err := w.git(w.main(), "commit", "-m", "Seed synthetic delivery pricing"); err != nil {
		return nil, err
	}
	if err := w.save(&ledger{Version: 1, Tasks: map[string]*task{}}); err != nil {
		return nil, err
	}

	var receipt demoReceipt
	err = w.locked(func(l *ledger) error {
		t, err := w.start(l, "shipping-boundary", "demo-writer", "Make free standard delivery start at 5000 cents, inclusive.")
		if err != nil {
			return err
		}
		work := w.work(t.ID)
		if err := os.WriteFile(filepath.Join(work, "shipping_test.go"), []byte(sampleTests+acceptanceTest), 0600); err != nil {
			return err
		}
		log, code, truncated, err := w.runTests(work)
		receipt.ControlExit = code
		receipt.ControlLog = ".minifactory/logs/shipping-boundary-control.jsonl"
		receipt.ControlSHA = digest(log)
		if writeErr := os.WriteFile(filepath.Join(w.root, receipt.ControlLog), log, 0600); writeErr != nil {
			return writeErr
		}
		passed, failed := namedTests(log)
		if err != nil || code != 1 || truncated || passed != 1 || len(failed) != 1 || failed[0] != "TestFreeStandardDeliveryBoundary" ||
			!bytes.Contains(log, []byte("subtotal 5000: want fee 0, got 599")) {
			return fmt.Errorf("expected exactly the shipping threshold regression; see %s", receipt.ControlLog)
		}

		fixed := strings.Replace(sampleSource, "subtotal > 5000", "subtotal >= 5000", 1)
		if err := os.WriteFile(filepath.Join(work, "shipping.go"), []byte(fixed), 0600); err != nil {
			return err
		}
		if _, err := w.git(work, "add", "--", "shipping.go", "shipping_test.go"); err != nil {
			return err
		}
		if _, err := w.git(work, "commit", "-m", "Honor the inclusive free-delivery threshold"); err != nil {
			return err
		}
		if err := w.submit(l, t); err != nil {
			return err
		}
		receipt.Packet, err = w.packet(t)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &receipt, nil
}

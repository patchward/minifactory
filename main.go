// Copyright 2026 MiniFactory contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

const usage = `Usage:
  mini-factory demo DIR
  mini-factory status DIR
  mini-factory start DIR TASK WRITER GOAL
  mini-factory submit DIR TASK
  mini-factory packet DIR TASK
  mini-factory review DIR TASK SHA REVIEWER approve|changes NOTE
  mini-factory integrate DIR TASK SHA
`

func main() {
	if err := cli(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func cli(args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "help" || args[0] == "--help") {
		_, err := io.WriteString(out, usage)
		return err
	}
	if len(args) < 2 {
		return errors.New(usage)
	}
	command, dir, params := args[0], args[1], args[2:]
	arity, known := map[string]int{
		"demo": 0, "status": 0, "start": 3, "submit": 1,
		"packet": 1, "review": 5, "integrate": 2,
	}[command]
	if !known || len(params) != arity {
		return errors.New(usage)
	}
	emit := func(x any) error {
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		return e.Encode(x)
	}
	if command == "demo" {
		p, err := demo(dir)
		if err != nil {
			return err
		}
		return emit(p)
	}
	w, err := workshopAt(dir)
	if err != nil {
		return err
	}
	if command == "status" || command == "packet" {
		l, err := w.readLedger()
		if err != nil {
			return err
		}
		if command == "status" {
			return emit(l)
		}
		t, err := l.get(params[0])
		if err != nil {
			return err
		}
		p, err := w.packet(t)
		if err != nil {
			return err
		}
		return emit(p)
	}
	return w.locked(func(l *ledger) error {
		if command == "start" {
			t, err := w.start(l, params[0], params[1], params[2])
			if err != nil {
				return err
			}
			return emit(t)
		}
		t, err := l.get(params[0])
		if err != nil {
			return err
		}
		switch command {
		case "submit":
			if err := w.submit(l, t); err != nil {
				return err
			}
			p, err := w.packet(t)
			if err != nil {
				return err
			}
			return emit(p)
		case "review":
			err = w.review(l, t, params[1], params[2], params[3], params[4])
		case "integrate":
			err = w.integrate(l, t, params[1])
		}
		if err != nil {
			return err
		}
		return emit(t)
	})
}

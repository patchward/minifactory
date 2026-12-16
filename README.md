# MiniFactory

**The tests pass. Should `main` move?**

MiniFactory is a local Go CLI for trying out one rule: a green test run is evidence, not approval. The CLI will only integrate a change after an approval is recorded for the submitted commit and the SHA-256 digest of its test log.

R1 comes with a disposable checkout service. A customer spends exactly 5,000 cents and still pays 599 cents for shipping. The demo adds a regression test, checks that it fails for that reason, then fixes `>` to `>=`. Both tests pass. Local `main` hasn't moved.

## Try it

Use Linux, a POSIX shell, Git and a Go SDK (the module targets Go 1.22). Start in the root of a trusted source checkout. The demo creates its own Git repository under a new temporary directory. It needs no model, API key or dependency downloads.

```sh
set -eu
export GOTOOLCHAIN=local GOENV=off GOTELEMETRY=off GOWORK=off GOPROXY=off GOSUMDB=off CGO_ENABLED=0
tmp="$(mktemp -d)"
bin="$tmp/mini-factory"
demo="$tmp/shipping"
go build -buildvcs=false -o "$bin" .

"$bin" demo "$demo"
base="$(git -C "$demo/repo" rev-parse --verify refs/heads/main)"
sha="$(git -C "$demo/work/shipping-boundary" rev-parse --verify HEAD)"
test "$base" != "$sha"

# First attempt: green tests, no review.
refusal=0
reason="$("$bin" integrate "$demo" shipping-boundary "$sha" 2>&1)" || refusal=$?
test "$refusal" -eq 1
test "$reason" = 'approval from a distinct reviewer is required for this exact candidate and log'
test "$(git -C "$demo/repo" rev-parse --verify refs/heads/main)" = "$base"
printf '%s\n' "$reason" "Local main is still at $base."

# Second attempt: simulate approval of this exact submission.
"$bin" review "$demo" shipping-boundary "$sha" simulated-reviewer approve 'Demo: checked the delivery threshold'
"$bin" integrate "$demo" shipping-boundary "$sha"
test "$(git -C "$demo/repo" rev-parse --verify refs/heads/main)" = "$sha"
printf '%s\n' "Local main is now at the reviewed commit $sha." "Workshop: $demo"
```

Look for this refusal between the JSON receipts:

```text
approval from a distinct reviewer is required for this exact candidate and log
```

The example leaves its temporary directory in place. In the printed workshop, compare `.minifactory/logs/shipping-boundary-control.jsonl` with `.minifactory/logs/shipping-boundary-1.jsonl`. The first records the failing boundary test. The second is the log identified in `.minifactory/ledger.json` alongside the commit and review.

## What gets checked

| Command | What it does in a demo workshop |
| --- | --- |
| `start` | Records the base commit and gives the task a separate Git worktree. |
| `submit` | Runs fixed Go tests. A successful exit without a named passing test is insufficient. A new submission clears the previous verdict. |
| `packet` | Checks the submitted commit and log, then shows a bounded diff preview. Inspect the full diff before a real review. |
| `review` | Records `approve` or `changes` under a reviewer ID different from the writer ID. |
| `integrate` | Rechecks the worktree, log and approval. It fast-forwards local `main` from the recorded base. If a different change has advanced the base, start a fresh task. |
| `status` | Shows the local ledger. |

## Check the CLI itself

Run these commands from the same checkout:

```sh
go test -count=1 ./...
go vet ./...
```

The lifecycle test also covers a changed log, a dirty worktree, a stale base and a resubmitted change.

## Scope and trust

R1 is a standalone implementation of a small engineering workflow using Git worktrees and the Go standard library. The reviewer in the example is simulated. IDs are labels, not authenticated identities. Worktrees separate files, not permissions. Tests execute code, and anyone with write access can change local evidence.

Use trusted code and disposable data only. R1 does not import your project, run autonomous agents, enforce branch protection or push to a remote. See the [security policy](SECURITY.md) for private reporting.

## License

[Apache License 2.0](LICENSE) (`Apache-2.0`). Copyright 2026 MiniFactory contributors.

# MiniFactory security policy

## Trust boundary

MiniFactory R1 is a local demonstration for trusted code on a trusted machine. The CLI runs Git and Go from your PATH and executes tests. Use a disposable workspace with synthetic data. Do not run untrusted submissions or provide credentials, private datasets or production access.

A worktree is not a sandbox. The ledger, test logs and Git refs are local files. A matching digest helps detect a changed log relative to the ledger. It does not authenticate the reviewer or protect against someone who can change both.

## Report privately

Do not post sensitive details in issues, pull requests or discussions. If **Security → Report a vulnerability** is available for this repository, use that private channel. Otherwise, ask a maintainer for a private reporting channel without disclosing the issue. Wait for confirmation before sharing details.

Include the affected commit, your operating system and Git and Go versions, the expected and observed behavior, impact, and the smallest reproduction using invented data. Remove credentials, private paths and identifying details. Do not attach a real workspace or unredacted logs.

Reports should identify the exact revision tested. No response-time or long-term support commitment is implied.

[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue.svg)](LICENSE.md)

<<<<<<< HEAD
# anon-fb-round

Round lifecycle: opens rounds for Evaluators, snapshots the ring from enrolled keys (D12), serves round info and results.

Part of the anonymous feedback system (anon-fb). See the architecture and
crypto protocol spec for the design; decision numbers (D1-D20) refer to it.


## Development

```sh
make hooks      # once per clone: enable the commit-msg hook
make vet test   # vet and run the tests
make lint       # golangci-lint
make fuzz       # run every fuzz target for FUZZTIME (default 30s)
```

For local work across repositories, clone them side by side and use the
`go.work` file in the parent folder.
=======
# repo-template

GitHub template for every anon-fb repository.

## Use

1. On GitHub, mark this repository as a template (Settings > Template repository).
2. Create each anon-fb repository with **Use this template**.
3. Replace this README, then set the module path:
   `go mod init github.com/radix54/<repo>`

## What it gives every repository

| File | Purpose |
| --- | --- |
| `.github/workflows/ci.yml` | Vet, race tests, golangci-lint, govulncheck; WebAssembly build, ShellCheck and Docker build when those files exist |
| `.github/pull_request_template.md` | Crypto review checklist |
| `.github/dependabot.yml` | Weekly updates for Go modules, actions and base images |
| `.golangci.yml` | Linters, gosec included |
| `Makefile` | `test`, `vet`, `lint`, `vuln`, `fuzz`, `tidy` |
| `SECURITY.md` | Private vulnerability reporting |
| `.editorconfig`, `.gitignore` | Shared conventions; secrets and `go.work` are never committed |
| `.githooks/commit-msg` | Checks `<type>: <description>` subjects; POSIX sh, so it runs on Linux, macOS and Git for Windows |
| `.gitattributes` | Keeps LF line endings for hooks and scripts on Windows checkouts |

## Commit messages

Run `make hooks` (or `git config core.hooksPath .githooks`) once after cloning.
Subjects must read `<type>: <description>`, with `<type>` one of feat, fix, docs,
style, refactor, perf, test, chore and a description of at most 50 characters.
Merge, revert, `fixup!`, `squash!` and `amend!` subjects that Git writes are accepted.
On Windows, if the hook loses its executable bit, run
`git update-index --chmod=+x .githooks/commit-msg`.

Private module access: the CI sets `GOPRIVATE=github.com/radix54/*`. If the
library repositories are private, add a token with read access and configure
`git config --global url."https://x-access-token:${TOKEN}@github.com/".insteadOf "https://github.com/"`
before `go` runs.
>>>>>>> template/master

## Authors
### Group: Deep Thought
- 267234 Marco Egidio Pusceddu (@MARCO5P)
- 267646 Lorenzo Radice (@ozneroL541)

## License
Copyright (C) 2026 Marco Egidio Pusceddu, Lorenzo Radice

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for more details.

You should have received a copy of the GNU General Public License along with this program. If not, see http://www.gnu.org/licenses/.

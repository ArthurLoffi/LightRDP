# 0011: Release distribution for Windows and Linux

| Field | Value |
|---|---|
| Status | In review |
| Author | ArthurLoffi |
| Created | 2026-11-29 |
| Pull request | https://github.com/ArthurLoffi/LightRDP/pull/20 |

<!--
Status values:
- Draft: still being written, do not implement.
- Approved: ready to be implemented with /implement.
- In review: implemented, pull request open.
- Done: merged. Move the file to specs/done/.
-->

## Goal
Publish ready-to-run `lightrdp` binaries for Windows and Linux on GitHub Releases with GoReleaser, so users can download one file and run it without installing Go or cloning the project.

## Context
Today every user needs Go 1.26.9 and a copy of the repository, and runs `go run ./cmd/lightrdp ...` (`README.md`, `docs/app/getting_started.md`). For a help desk tool this is the biggest barrier: the person being helped is usually not a developer. Spec 0010 added CI (`.github/workflows/ci.yml`) but left building and publishing release binaries out of scope.

Facts from the current code that shape the design:
- One binary, `cmd/lightrdp`, with the `server`, `host`, `join` and `version` commands (spec 0008).
- The code is pure Go: no cgo, no build tags, no OS-specific files. `pion/webrtc` and `coder/websocket` are pure Go. `signal.NotifyContext(..., os.Interrupt, syscall.SIGTERM)` in `internal/server/listen.go` and `internal/client/run.go` compiles on Windows. Cross-compiling with `CGO_ENABLED=0` from the Linux runner is expected to work.
- The version is a constant, `const Version = "v0.0.1"` in `internal/cli/version_command.go`, printed by `lightrdp version` as `lightrdp v0.0.1` and checked by `TestVersion`. GoReleaser injects the version with `-ldflags -X`, which only works on a package-level `var`, not a `const`.
- `CHANGELOG.md` says `[0.0.1]` has the git tag `v0.0.1`, but `git ls-remote --tags origin` shows no tags on the remote.
- `.gitignore` does not ignore `dist/`, the GoReleaser output folder.

## Scope
### In scope
- A GoReleaser configuration file at the repository root.
- Builds of `cmd/lightrdp` for `linux` and `windows`, with `CGO_ENABLED=0` and `-trimpath`.
- Archives per platform (`.tar.gz` for Linux, `.zip` for Windows) and a SHA-256 checksums file.
- A GitHub Actions release workflow that runs GoReleaser when a `v*` tag is pushed and publishes a GitHub Release.
- The release version injected into `lightrdp version` at build time.
- `dist/` added to `.gitignore`.
- Docs: install from a release in `docs/app/getting_started.md` (download, verify the checksum, run), README quick start, `CHANGELOG.md` entry.
- New tag and new realase (v0.0.1) in github
- CD for the constant correct distribution of the code

### Out of scope
- macOS builds.
- Installers and package managers other than `.deb` and `.rpm` (MSI, winget, Scoop, Homebrew, AUR). winget and Scoop were chosen in Open questions, then deferred to a later spec on 2026-11-29: GoReleaser publishes them by pushing to a Scoop bucket repository and a fork of `microsoft/winget-pkgs`, which needs a personal access token secret, and their manifests point to download URLs that do not work while the release is a draft.
- Windows Authenticode code signing and notarization.
- Docker images.
- Automatic version bumps, changelog generation from commits, release notes beyond the GoReleaser default.
- Auto-update inside the application.
- Changes to the signaling, transport, peer, safety code or chat behavior.

## Requirements
1. Pushing a tag matching `v*` (for example `v0.0.2`) builds and publishes a GitHub Release with the archives and the checksums file. Pushes without a tag and pull requests do not publish anything.
2. The builds cover `linux` and `windows` for the architectures chosen in Open questions, with `CGO_ENABLED=0`, `-trimpath`, and `cmd/lightrdp` as the main package.
3. The binary built by a release prints the release tag in `lightrdp version`, in the existing format `lightrdp vX.Y.Z`.
4. A build without GoReleaser (`go build ./cmd/lightrdp`, `go run ./cmd/lightrdp`) still works and prints a version (default value in Open questions).
5. Each archive holds the binary (`lightrdp` or `lightrdp.exe`), `LICENSE`, `README.md` and `CHANGELOG.md`.
6. The release includes a `checksums.txt` with the SHA-256 of every archive.
7. The release workflow uses Go from `go.mod` (`go-version-file: go.mod`), pins every action to a full commit SHA (as in `ci.yml`), and grants only `contents: write`.
8. The release workflow runs `go test ./...` before publishing, and does not publish if the tests fail.
9. The GoReleaser configuration and the workflow have no comments (`AGENTS.md`).
10. `dist/` is ignored by git.
11. Existing commands, flags, messages and exit codes do not change.

## User experience
Maintainer:
```
git tag v0.0.2
git push origin v0.0.2
```
The `Release` workflow runs and a GitHub Release `v0.0.2` appears with, for example:
```
lightrdp_0.0.2_linux_amd64.tar.gz
lightrdp_0.0.2_windows_amd64.zip
checksums.txt
```

User on Linux:
```
tar -xzf lightrdp_0.0.2_linux_amd64.tar.gz
./lightrdp version
lightrdp v0.0.2
./lightrdp join HOST --server wss://<SERVER_IP>:8080/ws --ca server.crt
```

User on Windows (PowerShell):
```
Expand-Archive lightrdp_0.0.2_windows_amd64.zip
.\lightrdp\lightrdp.exe version
lightrdp v0.0.2
```

Checksum check, documented in `docs/app/getting_started.md`: `sha256sum -c checksums.txt --ignore-missing` on Linux, `Get-FileHash` on Windows. Running from source with `go run` stays documented for developers.

## Technical design
- `.goreleaser.yaml` (GoReleaser v2 format, `version: 2`):
  - `builds`: one build, `main: ./cmd/lightrdp`, `binary: lightrdp`, `env: [CGO_ENABLED=0]`, `flags: [-trimpath]`, `goos: [linux, windows]`, `goarch` per Open questions, `ldflags: -s -w -X LightRDP/internal/cli.Version={{ .Tag }}`.
  - `archives`: `formats: [tar.gz]`, with `format_overrides` `windows` → `zip`; `files: [LICENSE, README.md, CHANGELOG.md]`.
  - `checksum`: `name_template: checksums.txt`, `algorithm: sha256`.
  - `changelog`: per Open questions.
- `internal/cli/version_command.go`: `const Version = "v0.0.1"` becomes `var Version = "<default>"` so `-X` can set it. `TestVersion` keeps checking the default; a new test builds the binary with `-ldflags -X LightRDP/internal/cli.Version=v9.9.9` and checks the output, so the injection path is covered.
- `.github/workflows/release.yml`:
  - `on: push: tags: ['v*']`.
  - `permissions: contents: write`.
  - One job on `ubuntu-latest`: `actions/checkout` with `fetch-depth: 0` and `persist-credentials: false`, `actions/setup-go` with `go-version-file: go.mod`, `go test ./...`, then `goreleaser/goreleaser-action` with `args: release --clean` and `GITHUB_TOKEN` from `secrets.GITHUB_TOKEN`.
- `.github/workflows/ci.yml`: unchanged, unless Open questions add a `goreleaser check` or snapshot build step.
- `.gitignore`: add `dist/`.
- `docs/app/getting_started.md`: new "Install" section (download from Releases, verify checksum, run); `go run` steps kept for running from source.
- `README.md`: quick start uses the downloaded binary; link to the Releases page.
- `CHANGELOG.md`: `Added` entry under `[Unreleased]`.

## Errors
None. The application gets no new error messages. A failed release shows only in the GitHub Actions log, which application users do not see, so nothing is added to `docs/errors/`.

| Message | Cause | Solution |
|---|---|---|
| | | |

## Breaking changes
None for users: commands, flags, messages and exit codes stay the same.

Internal: `cli.Version` changes from `const` to `var`. No other package reads it. The default printed by `go build`/`go run` builds may change, depending on the answer in Open questions; that changes the output of `lightrdp version` for source builds and needs the author's approval.

## Dependencies
- GoReleaser (OSS), run in CI through `goreleaser/goreleaser-action`. Versions of the action and of GoReleaser are an open question; the action is pinned to a commit SHA.
- `actions/checkout` and `actions/setup-go`, already used by `ci.yml`, at the same pinned SHAs.
- Optional, only if chosen in Open questions: GoReleaser installed locally for `goreleaser check` and `goreleaser release --snapshot --clean`. Installing it needs the author's approval (`AGENTS.md`).
- No new Go module dependency. `go.mod` and `go.sum` do not change.

## Security review
Reviewers run by the security review (`.claude/commands/security.md`). Keep only the ones that apply: `network` (WebSocket and TLS, client and server), `concurrency` (race conditions), `errors` (exceptional conditions and error messages), `logic` (connection flow and business logic).

| Field | Value |
|---|---|
| Reviewers | errors |
| Design review | Done (2026-11-29), 0 findings |
| Code review | Passed (2026-11-29), 0 rechecks, 0 findings fixed |

## Acceptance criteria
- [x] `.goreleaser.yaml` builds `cmd/lightrdp` for `linux` and `windows` with `CGO_ENABLED=0` and `-trimpath`, with `.tar.gz` for Linux, `.zip` for Windows and `checksums.txt`.
- [x] `.github/workflows/release.yml` runs only on `v*` tag pushes, has `permissions: contents: write`, pins every action to a commit SHA, runs `go test ./...` before GoReleaser, and has no comments.
- [ ] A pushed tag produces a GitHub Release with every archive and `checksums.txt`, and `sha256sum -c checksums.txt` passes on the downloaded files. Not checked yet: the tag is pushed after merge. Checked locally with `goreleaser release --snapshot --clean` (v2.20.3): `.tar.gz`, `.zip`, `.deb`, `.rpm` and `checksums.txt` built, `sha256sum -c checksums.txt` passes, archives hold the binary, `LICENSE`, `README.md` and `CHANGELOG.md`.
- [ ] The Linux binary from the release runs `lightrdp version` and prints the tag on a Linux machine; the Windows binary does the same on a Windows machine. Not checked yet: needs the release. The local snapshot Linux binary prints `lightrdp v0.0.0` (snapshot tag); the Windows binary was built but not run.
- [ ] A host and a joiner using release binaries (Linux and Windows, one each) connect through a server, show the same safety code and chat. Not checked yet: needs the release and a Windows machine.
- [x] `go build ./cmd/lightrdp` without ldflags still builds and prints the default version.
- [x] A test covers the version injected with `-ldflags -X`.
- [x] `dist/` is in `.gitignore`.
- [x] `docs/app/getting_started.md`, `README.md` and `CHANGELOG.md` are updated.
- [ ] `go vet ./...` and `go test ./...` pass, and `ci.yml` stays green. Locally: `gofmt -l .` empty, `go vet ./...` clean, `go test -race ./...` passes, `goreleaser check` passes. CI not checked yet: needs the pull request.
- [ ] new cd runing in new tag. Not checked yet: runs when `v0.0.1` is pushed after merge.
- [ ] new tag v0.0.1 in github, with the current distribuition of the project. After merge: `git tag v0.0.1 origin/master && git push origin v0.0.1`, then publish the draft release.

## Test plan
- Automated tests: `TestVersion` for the default version; a new test that builds `cmd/lightrdp` with `-ldflags -X LightRDP/internal/cli.Version=<value>` into `t.TempDir()` and checks `lightrdp version` prints `lightrdp <value>`. CI keeps running build, vet and test.
- Manual tests: `goreleaser check` and `goreleaser release --snapshot --clean` locally if the author approves installing GoReleaser; otherwise a test tag on a fork or a pre-release tag (see Open questions). Download the archives, verify `checksums.txt`, run `lightrdp version` and a full host/join session on Linux and on Windows.

## Open questions
- Architectures: `amd64` only, or `amd64` and `arm64` for both Linux and Windows? 32-bit (`386`) Windows? only amd64 and 64bits version
- Default version for builds without GoReleaser: keep `v0.0.1` (and update it by hand each release), use `dev`, or read `runtime/debug.ReadBuildInfo()`? Anything other than the current value changes `lightrdp version` output for source builds. update by hand
- Version format: inject `{{ .Tag }}` (`v0.0.2`, matches today's `lightrdp v0.0.1`) or `{{ .Version }}` (`0.0.2`)? use the tag
- Archive names: GoReleaser default `lightrdp_<version>_<os>_<arch>` or another template? use this template
- Packages beyond archives: any of `.deb`/`.rpm` (nfpm), Scoop, winget, MSI? Each is more config and maintenance. winget, rpm, deb and scoop. On 2026-11-29 the author deferred winget and Scoop to a later spec; this spec ships `.deb` and `.rpm`.
- Signing: sign `checksums.txt` (cosign keyless or GPG) and/or publish an SBOM and GitHub build provenance attestations? Without a signature, the checksum only detects corrupted downloads, not a tampered release. without signature
- Windows code signing: not planned. Unsigned `.exe` files trigger SmartScreen warnings ("Windows protected your PC"). Accept and document it in `docs/app/getting_started.md`, or plan a certificate later? yes, for now is acceptable the windows warnings
- Release notes: GoReleaser changelog from commits, disabled, or the matching section of `CHANGELOG.md` copied by hand? gorealeaser form commits
- Draft or published: publish the GitHub Release directly, or create it as a draft for the author to review first? draft
- Pre-releases: should tags like `v0.1.0-rc.1` be marked as pre-release (`prerelease: auto`)? yes
- CI check: add `goreleaser check` or a snapshot build to `ci.yml` so a broken config is caught on pull requests? This changes the spec 0010 workflow. yes, add this
- GoReleaser version: pin an exact GoReleaser version in the action (`version: "~> v2"` or an exact tag) and which `goreleaser-action` release/SHA? I dont now, do the best and simple way. Chosen at implementation: GoReleaser `v2.20.3` (newest stable), `goreleaser/goreleaser-action` v7.3.0 (`a4f02ab5355a589de60d917a659ce617ed19b3de`).
- Local tooling: approve installing GoReleaser locally for `goreleaser check` and snapshot builds? yes
- Tag `v0.0.1`: it is listed in `CHANGELOG.md` but not on the remote. Push it, leave it, or make `v0.0.2` the first release? push it, dont create the v0.0.2 tag. On 2026-11-29 the author chose to move the `[Unreleased]` entries into `[0.0.1]` with today's date, and to push `v0.0.1` on `master` after the pull request is merged (the tag must point at a commit that has `release.yml`).
- Version for this change: which tag and `CHANGELOG.md` version will carry it? v0.0.1
- Security review coverage: none of the four reviewers covers release and supply-chain integrity (workflow token scope, tag protection, action pinning). Only `errors` is listed. Add a different review for this, or accept it? accept

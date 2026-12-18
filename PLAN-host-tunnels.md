# Plan: host-tunnels

## Goal

Keep named loopback forwards available across login, sleep and network changes
with one independent OpenSSH connection per host alias on macOS and Linux.

## Scope

One Go binary, user-level launchd and systemd services, local and reverse TCP
forwards, versioned releases and self-update. No remote installation, global
SSH config edits, application health checks or automatic remote process cleanup.
Consumer migrations and retiring existing services are separate rollout work.

## Execution rules

- All work happens on the `host-tunnels` branch. One plan, one branch, one commit per phase.
- Prefix every commit message with `host-tunnels: `.
- Implement only the current phase, validate, fix failures and commit.
- Record obstacles and workarounds below. Stop if an assumption fails or the scope changes materially.
- Log existing bugs below. Fix related bugs here, small unrelated bugs on separate
  branches from main after the PR, and leave nuanced ones for discussion.
- After implementation, update docs and commit, then remove this plan in its
  own commit. Request approval before publishing the base, branch and PR.
  Report validation, trial commands, obstacles, bugs and deferred work.

## Validation

Each phase: check `gofmt -l .`, `go vet ./...`, `go test -race ./...`,
`go build ./...` and `git diff --check`. Exercise services with isolated
test aliases and temporary ports, clean up afterwards, and distinguish real
platform tests from simulations or cross-builds.

## User steps

- Phase 3: if the UI cannot be inspected automatically, open System Settings >
  General > Login Items & Extensions on macOS to verify the two test names.
- After review: approve publishing the empty main base and the feature branch
  and opening the public PR. Release tagging is a separate approval after merge.

## Phases

### Phase 1: Named registrations

Build `cmd/tunneld` and a user-owned XDG `forwards.d` registry. Support
`add docs --host lab --local 8080`, an optional different destination
port, `list` and `remove`. Validate names, aliases and ports, bind only
loopback, serialize concurrent edits and use atomic writes. Test repeat
installs, conflicts across hosts, invalid entries and independent removal.

### Phase 2: One supervisor per host

Implement `run HOST` with an isolated private OpenSSH master socket, batch
mode, keepalives and bounded reconnect backoff. Apply changes using OpenSSH
forward/cancel without interrupting unrelated ports; replay after reconnect.
Report connection and per-forward errors separately in `status`. Exercise
live changes, occupied ports, disconnect, recovery and clean child shutdown.

### Phase 3: Login services and diagnostics

Create the host service on first registration and remove it on last removal.
Use distinct `tunneld-HOST` launchd labels and `tunneld@HOST.service` user
units with safe host encoding. Implement host-specific `logs` and `restart`.
Test failed service changes and recovery. Verify two aliases independently,
including actual macOS Settings display names, not just launchctl labels.
Document any OS grouping limitation; do not promise unsupported UI control.

### Phase 4: Reverse forwarding

Add `--reverse PORT` through the same master. Scope listener conflicts to
the remote host, retry stale listeners without killing other processes and
verify direction, isolation and reconnect behavior with controlled endpoints.

### Phase 5: Distribution and updates

Add macOS/Linux CI, tagged GoReleaser archives for amd64 and arm64,
checksums, version metadata, installer, `version`, `update --check`,
`update` and pinned versions. Register a sup tools.d manifest; test check
codes (0 available, 1 current, 2 skipped, other error). Verify checksums
before atomic replacement, restart only active services and surface failures.
Test local snapshot artifacts, bad checksums, upgrades and uninstall without
publishing. Document first use, service ownership and troubleshooting.

## Obstacles

- Launch labels alone are insufficient. Host-specific symlinks gave two
  distinct names in both the background registry and System Settings.
- Snapshot packaging requires the README. Added the first-use guide before
  validating archives rather than waiting for the final documentation pass.

## Found bugs

None yet.

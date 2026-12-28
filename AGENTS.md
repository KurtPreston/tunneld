# Design

Read these conventions before changing code:

- Keep one supervisor and one private OpenSSH master per host alias. A busy
  port must not interrupt other forwards or restart another host.
- Keep host names visible in login items. On macOS, verify the displayed names
  for two hosts in System Settings, not just the launchd labels. The per-host
  executable links let one binary update serve all hosts.
- Support macOS launchd and Linux systemd user sessions. Never require a
  remote daemon or change global SSH configuration.
- Keep release archives, `update --check` exit codes and the [sup manifest](sup.json)
  in sync so automated checks never install anything.
- Keep [CI](.github/workflows/ci.yml) on GitHub-hosted runners. Only reuse
  the latest `ci/macos-arm64` success from KurtPreston or KurtPrestonBot for
  the exact PR head or push SHA. Forks always get a hosted Mac check. Rerun
  all jobs to pick up a status posted after platform selection.

Run `gofmt -l .`, `go vet ./...`, `go test -race ./...` and `go build ./...`.
Use isolated aliases for manual service tests and remove them afterwards.

# tunneld

Keep TCP port and Unix socket forwards running over one SSH connection per host.
Each host starts at login and reconnects independently on macOS and Linux.

## First forward

You'll need OpenSSH with connection sharing, plus launchd on macOS or
a systemd user session on Linux. Install a [release](https://github.com/KurtPreston/tunneld/releases)
for arm64 or amd64, or build from source with Go 1.24 or later:

```sh
mkdir -p ~/.local/bin
go build -o ~/.local/bin/tunneld ./cmd/tunneld
export PATH="$HOME/.local/bin:$PATH"
```

Replace `lab` with an SSH alias. Connect once interactively to verify the
host key, then check that login works without a prompt.

```sh
ssh lab
# After exiting the remote session:
ssh -o BatchMode=yes lab true
tunneld add docs --host lab --local 8080 --remote 8000
tunneld status
```

Open `http://127.0.0.1:8080` to reach a web server on the remote machine's
port 8000. Omit `--remote` for matching ports. Adding another forward for
`lab` uses the same connection without restarting it.

```sh
tunneld add api --host lab --local 9000
tunneld add board --host lab --local 9002 --remote-socket /run/example.sock
tunneld add preview --host lab --reverse 4000 --local 3000
tunneld list
tunneld logs lab
tunneld restart lab
tunneld remove preview
```

Use `--remote-socket` instead of `--remote` to reach a Unix socket without
opening a TCP port on the server. Supply the absolute path on the remote
host. Anyone able to connect to the local port can use the forwarded socket.

`--reverse` requests a listener on the **remote** machine's loopback
interface and sends connections back to your local port. Omit `--local`
for matching ports. Use only with a trusted server: its SSH configuration
must honor loopback binds (`GatewayPorts no` or `clientspecified`).
`GatewayPorts yes` can expose a reverse listener to other machines.

## Forward a private Unix socket

Use a local socket when a remote service relies on filesystem permissions
instead of a TCP port. Create a private directory owned by your user first:

```sh
mkdir -m 700 "$HOME/.app-tunnels"
tunneld add app --host lab --local-socket "$HOME/.app-tunnels/api.sock" --remote-socket /run/app/api.sock
curl --unix-socket "$HOME/.app-tunnels/api.sock" http://localhost/health
```

Use absolute paths on both ends. `--local-socket` cannot be mixed with
port flags. The server must allow stream-local forwarding.
An occupied path is never overwritten. If a forced shutdown leaves a stale
socket, confirm no process owns it before removing it; tunneld retries
automatically.

## Install and update releases

```sh
curl -fsSL https://raw.githubusercontent.com/KurtPreston/tunneld/main/install.sh | sh
tunneld version
tunneld update --check
tunneld update
```

The installer checks the archive against the release's `checksums.txt`,
installs into `~/.local/bin` and registers a [sup](https://github.com/KurtPreston/sup)
manifest. Keep that directory on your PATH. `update` checks the download
before replacing the executable and restarting active host services.
Use `tunneld update --version vX.Y.Z` to select a specific release.
For `update --check`, exit codes are 0 for an available update, 1 for
current, 2 for a development build and 3 for an error.

## Manage a host

The first registration installs `tunneld-lab` in macOS Login Items or
`tunneld@lab.service` under systemd. Removing the last registration for
that host unloads it. macOS may group items differently across versions.
Use a stable binary path, not `go run`: the service needs it at next login.

`add` records the request, not proof of connectivity. Check `status`:

- **Reconnecting:** check `tunneld logs lab` and confirm SSH can authenticate
  without prompting at login. Reconnect delays grow to 30 seconds.
- **Forward failed:** check for another listener. The service retries without
  closing healthy forwards. It never kills the process holding a port.
- **Listening:** SSH accepted the listener. If requests still fail, check the
  service on the destination port.

Names are unique across hosts. Repeating an identical `add` is safe;
remove and re-add to change a mapping. Each application should manage only
its own names. Registrations live under
`${XDG_CONFIG_HOME:-~/.config}/tunneld/forwards.d/`.

If a registration is unreadable or invalid, other forwards keep running.
`list` and `status` show valid entries, report skipped files and exit nonzero.
For conflicts, the first valid file in filename order wins. Fix or move the
reported files out of `forwards.d` before using `add` or `remove`.

To uninstall, use `tunneld list` and `tunneld remove NAME` for each entry
before deleting `~/.local/bin/tunneld` and the `sup/tools.d/tunneld.json`
manifest under your config directory.

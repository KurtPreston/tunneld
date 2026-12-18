# tunneld

Keep multiple TCP port forwards running over one SSH connection per host.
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
tunneld add preview --host lab --reverse 4000 --local 3000
tunneld list
tunneld logs lab
tunneld restart lab
tunneld remove preview
```

`--reverse` requests a listener on the **remote** machine's loopback
interface and sends connections back to your local port. Omit `--local`
for matching ports. Use only with a trusted server: its SSH configuration
must honor loopback binds (`GatewayPorts no` or `clientspecified`).
`GatewayPorts yes` can expose a reverse listener to other machines.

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

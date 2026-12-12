# rdpgo

A terminal app, run from WSL, for opening Remote Desktop sessions to Windows machines, optionally tunneled through SSH jump hosts.

## Requirements

- WSL with mirrored networking. Tunnels run in WSL and `mstsc.exe` connects to them on `127.0.0.1`, so Windows must share WSL's loopback ([ADR 0001](docs/adr/0001-linux-side-tunnel-mstsc-over-loopback.md)). In `%UserProfile%\.wslconfig`:

  ```ini
  [wsl2]
  networkingMode=Mirrored
  ```

  Then run `wsl --shutdown` and reopen WSL.
- OpenSSH in WSL. Jump hosts need key or agent login.

## Install

### Go

Needs Go 1.26+ (older Go downloads the toolchain automatically).

```sh
go install github.com/pjjimiso/rdpgo/cmd/rdpgo@latest
```

### Release binary

Download the `linux_amd64` or `linux_arm64` archive from [Releases](https://github.com/pjjimiso/rdpgo/releases), then:

```sh
tar -xzf rdpgo_*_linux_amd64.tar.gz rdpgo
install -m 755 rdpgo ~/.local/bin/
```

### Nix

```sh
nix run github:pjjimiso/rdpgo
nix profile install github:pjjimiso/rdpgo
```

Or add `github:pjjimiso/rdpgo` as a flake input and use `packages.<system>.rdpgo`.

## Usage

Targets are read from `~/.config/rdpgo/hosts` (ssh-config style).

## Development

```sh
nix develop          # Go + gopls
go vet ./... && go test ./...
nix build            # builds ./result/bin/rdpgo
```

### Updating `vendorHash`

The Nix package pins a hash of the Go module dependencies. After any change to `go.mod`/`go.sum`, `nix build` fails with a hash mismatch. Fix:

1. In `flake.nix`, set `vendorHash = pkgs.lib.fakeHash;`.
2. Run `nix build`; copy the `got: sha256-...` value.
3. Paste it into `vendorHash` and re-run `nix build`.

### Releasing

Push a `v*` tag (e.g. `git tag v0.1.0 && git push origin v0.1.0`). The `release` workflow runs GoReleaser and publishes linux/amd64 and linux/arm64 archives. Test locally with `goreleaser build --snapshot --clean`.

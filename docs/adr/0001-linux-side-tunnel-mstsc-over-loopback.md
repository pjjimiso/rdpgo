# Tunnels run Linux-side; mstsc connects over 127.0.0.1

Tunnels are opened by Linux OpenSSH inside WSL, and the Windows Remote Desktop client (`mstsc.exe`) connects to them on `127.0.0.1:<port>`, which WSL's mirrored networking shares with Windows. This reuses the user's Nix-managed `~/.ssh/config` (jump host wildcards, `ssh -G` resolution, keys) and lets rdpgo own the `ssh` process directly, so its output, exit code and lifetime are easy to control and test. It is also the only tunnel placement that works on plain Linux too.

## Considered Options

- **Tunnel on the Windows side (`ssh.exe`)**: removes the dependency on WSL networking, but needs a second ssh config and keys kept in sync with the corporate dotfiles, and Windows processes can't be cleanly stopped from WSL (`taskkill.exe`, orphaned tunnels).

## Consequences

- Requires `networkingMode=Mirrored` (or `localhostForwarding` in NAT mode). If that changes, every tunneled Connection breaks.
- Only `127.0.0.1` is shared: `127.0.0.2+` is refused from Windows and `*.localhost` doesn't resolve (tested 2026-12-11). So every tunneled Connection shares one Windows saved-credential slot (`TERMSRV/127.0.0.1`) and one remembered-username hint. rdpgo puts the Target's `User` in the `.rdp` file and always prompts for the password; per-Target saved passwords are deferred.
- Tunnels use `ssh -N -o BatchMode=yes -o ExitOnForwardFailure=yes -o LogLevel=ERROR`, so jump hosts need key or agent login, a Tunnel that can't bind its local port fails at once, and login banners are suppressed. Verbose mode swaps `-o LogLevel=ERROR` for `-v`.

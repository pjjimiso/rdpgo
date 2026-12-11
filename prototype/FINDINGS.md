# PROTOTYPE findings: RDP client (FreeRDP vs mstsc)

Throwaway notes from a forked session. Hand these back to the main planning session.

## Verdict

The user chose **mstsc** (the built-in Windows Remote Desktop client). FreeRDP is set aside.

## What was tested

`prototype/rdp-client-feel.sh` (one change since the original version: any arguments after the hostname are passed straight to FreeRDP).

Target: `prodbesconsole.mfg.intel.com`, jump host `rf3_prod_uts`.

### Tunnel
- Key login to `rf3_prod_uts` with `BatchMode=yes`: works, no password prompt.
- The UTS login banner arrives on ssh's error output (stderr) on every connect. rdpgo should filter it or collapse it in the log panel.

### FreeRDP 3.15 (nixpkgs): failed every time
- `wlfreerdp`: deprecated. Fails with `ERRCONNECT_ACTIVATION_TIMEOUT`.
- `xfreerdp` with `/d:AMR /timeout:30000 /network:lan -gfx /auth-pkg-list:!kerberos`: same timeout.
- Login (NLA) passes as `AMR\pjjimiso`, as does licensing. It then stalls in `CONNECTION_STATE_MULTITRANSPORT_BOOTSTRAPPING_REQUEST`, because the server never starts the session (no Demand Active).
- The `expected messageChannelId=1008, got 1003` warning is harmless (FreeRDP source `connection.c:1187`).
- The default activation timeout is `TcpAckTimeout` = 9000 ms (`settings.c:1216`). `/timeout` raises it, but that didn't help.
- Root cause **unresolved**. Possibly the wrong account: the right one is `mfg_pjjimiso`, not `AMR\pjjimiso`. It could also be a FreeRDP bug.

### mstsc: works
- Connects through the same tunnel on the first try.
- mstsc prefilled the **wrong account** (`ad_pjjimiso`). The user changed it to `mfg_pjjimiso` by hand and entered the password, after which login succeeded.
- Still unknown: whether `mstsc.exe` started from WSL stays running until its window closes. Check the `STATE=Exited ... after Ns` line from that run.

## Follow-up checks (main session, 2026-12-11)

- **mstsc stays running until its window closes**: `Connected 09:10:59 → Exited rc=0 after 44s → Idle`, for a window open about 45s.
- **Per-target loopback addresses don't work** under mirrored networking: from Windows, `127.0.0.1` reaches a WSL listener but `127.0.0.2` is refused. `*.localhost` doesn't resolve on Windows.
- **`ssh -o LogLevel=ERROR`** suppresses the UTS banner and the known-hosts warning, and still shows real errors.
- **Wrong prefilled account explained**: mstsc remembers the last username per address, and every tunneled target is `127.0.0.1`. Fix: put `username:s:` in the `.rdp` file.

## Decisions

1. Keep a `Client` interface: mstsc now, FreeRDP deferred (not dropped). See `docs/adr/0002-mstsc-over-freerdp.md`.
2. The FreeRDP failure is recorded as unresolved. Retry with `mfg_pjjimiso` when picking it back up.
3. The Windows account comes from `User` in the hosts file, used verbatim. There's no `ssh -G` fallback. A `Host *` defaults block is allowed but doesn't appear in the list.
4. Saved passwords: v1 always prompts (`prompt for credentials:i:1`, username prefilled). Per-target passwords (`cmdkey` swap or a DPAPI-encrypted `.rdp` password) are a later issue.
5. Logs go to `~/.local/state/rdpgo/` only.
6. Tunnels use `LogLevel=ERROR`. A TUI key reconnects with `-v` for debugging.
7. Tunnel placement is recorded in `docs/adr/0001-linux-side-tunnel-mstsc-over-loopback.md`.
8. Capture `prototype/` on an orphan branch `prototype/rdp-client` after review.

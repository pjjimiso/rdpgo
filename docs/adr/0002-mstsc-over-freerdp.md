# mstsc is the RDP client; FreeRDP is deferred

rdpgo launches the Windows Remote Desktop client (`mstsc.exe`) for Connections, behind a small `Client` interface so a Linux client can be added later. In a prototype (December 2026), mstsc connected through a tunnel on the first try, and `mstsc.exe` started from WSL kept running until its window closed (44s run, 44s measured). That's what lets rdpgo detect the end of a Connection. FreeRDP 3.15 (`xfreerdp`, `wlfreerdp` through WSLg) failed every attempt against the same Target.

## Consequences

- Plain-Linux support waits on a FreeRDP implementation of `Client`.
- The FreeRDP failure is **unresolved**: NLA login and licensing succeed as `AMR\pjjimiso`, then it stalls in `CONNECTION_STATE_MULTITRANSPORT_BOOTSTRAPPING_REQUEST` (no Demand Active) and fails with `ERRCONNECT_ACTIVATION_TIMEOUT`, even with `/timeout:30000`, `-gfx` or `/network:lan`. The suspected cause is the wrong account: mstsc only worked as `mfg_pjjimiso`. Retry with that account first when picking FreeRDP back up.

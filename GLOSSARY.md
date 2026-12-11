# rdpgo

A terminal app, run from WSL, for opening Remote Desktop sessions to Windows machines, optionally tunneled through SSH jump hosts.

## Language

**Target**:
A Windows machine you can open a Remote Desktop session to, defined by one entry in the hosts file.
_Avoid_: Remote host, server, RDP host

**Hosts file**:
The user's list of Targets and their settings, written in ssh-config style.
_Avoid_: Inventory, config

**Jump host**:
An SSH server that RDP traffic is tunneled through to reach a Target that isn't directly reachable. UTS proxies are jump hosts.
_Avoid_: Bastion, UTS proxy (as a concept), proxy

**Tunnel**:
The SSH port forward through a Jump host that carries a Connection's RDP traffic.
_Avoid_: Forward, proxy

**Connection**:
One live Remote Desktop session to a Target, together with its Tunnel if it has one.
_Avoid_: Session (ambiguous with tmux/SSH sessions)

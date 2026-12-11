#!/usr/bin/env bash
# PROTOTYPE - throwaway, not rdpgo code. Delete once the RDP client decision is made.
#
# Question: how does FreeRDP (through WSLg) feel compared to mstsc for daily use?
# Side question: does mstsc.exe launched from WSL block until its window closes?
#
# Opens an SSH tunnel through a jump host, launches the chosen RDP client
# against it, prints state transitions, and tears the tunnel down on exit.
set -euo pipefail

usage() {
    cat >&2 <<EOF
usage: $0 [-c xfreerdp|wlfreerdp|sdl|mstsc] [-J jumphost|none] [-u user] [-p rdp-port] <hostname> [extra FreeRDP args...]

  -c  RDP client (default: xfreerdp)
  -J  jump host ssh alias, or 'none' (default: ProxyJump from 'ssh -G <hostname>')
  -u  Windows user, e.g. 'AMR\\pjjimiso' (FreeRDP only; mstsc prompts itself)
  -p  RDP port on the target (default: 3389)
EOF
    exit 2
}

client=xfreerdp jump="" user="" rport=3389
while getopts c:J:u:p:h opt; do
    case $opt in
        c) client=$OPTARG ;;
        J) jump=$OPTARG ;;
        u) user=$OPTARG ;;
        p) rport=$OPTARG ;;
        *) usage ;;
    esac
done
shift $((OPTIND - 1))
[ $# -ge 1 ] || usage
host=$1
shift
extra=("$@")

state() { printf '\n[%s] STATE=%s %s\n' "$(date +%T)" "$1" "${2:-}"; }

if [ -z "$jump" ]; then
    jump=$(ssh -G "$host" 2>/dev/null | awk '$1 == "proxyjump" { print $2 }')
    jump=${jump:-none}
    echo "jump host from ssh -G: $jump"
fi

pick_port() {
    local p
    for _ in $(seq 50); do
        p=$((RANDOM % 20000 + 40000))
        ss -Hltn "sport = :$p" | grep -q . || { echo "$p"; return; }
    done
    echo "no free local port found" >&2
    exit 1
}

ssh_pid=""
cleanup() {
    if [ -n "$ssh_pid" ]; then
        kill "$ssh_pid" 2>/dev/null || true
        wait "$ssh_pid" 2>/dev/null || true
        state Idle "tunnel closed"
    fi
}
trap cleanup EXIT

if [ "$jump" = none ]; then
    addr=$host port=$rport
    state Connecting "direct to $addr:$port (no tunnel)"
else
    addr=127.0.0.1 port=$(pick_port)
    state Tunneling "$jump -> $host:$rport on $addr:$port"
    ssh -N -o BatchMode=yes -o ExitOnForwardFailure=yes \
        -L "$addr:$port:$host:$rport" "$jump" 2> >(sed 's/^/[ssh] /' >&2) &
    ssh_pid=$!

    ready=""
    for _ in $(seq 150); do
        kill -0 "$ssh_pid" 2>/dev/null || { ssh_pid=""; state Failed "ssh exited before tunnel was ready"; exit 1; }
        if (exec 3<>"/dev/tcp/$addr/$port") 2>/dev/null; then ready=1; break; fi
        sleep 0.1
    done
    [ -n "$ready" ] || { state Failed "tunnel not ready after 15s"; exit 1; }
fi

state Connected "client=$client -> $addr:$port"
start=$(date +%s)
set +e
case $client in
    xfreerdp | wlfreerdp | sdl)
        bin=$client
        [ "$client" = sdl ] && bin=sdl-freerdp
        args=("/v:$addr:$port" /cert:ignore +clipboard +dynamic-resolution /from-stdin /log-level:INFO)
        [ -n "$user" ] && args+=("/u:$user")
        args+=("${extra[@]}")
        nix shell nixpkgs#freerdp -c "$bin" "${args[@]}"
        rc=$?
        ;;
    mstsc)
        mstsc.exe "/v:$addr:$port"
        rc=$?
        ;;
    *) usage ;;
esac
set -e
state Exited "client rc=$rc after $(($(date +%s) - start))s"

if [ -n "$ssh_pid" ] && ! kill -0 "$ssh_pid" 2>/dev/null; then
    ssh_pid=""
    state Failed "tunnel died while client was running"
fi

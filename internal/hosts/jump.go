package hosts

import (
	"bufio"
	"bytes"
	"strings"

	"github.com/pjjimiso/rdpgo/internal/run"
)

// JumpSource says where a Target's Jump host came from.
type JumpSource int

const (
	JumpDirect    JumpSource = iota // no Jump host
	JumpHostsFile                   // ProxyJump in the hosts file
	JumpSSHConfig                   // proxyjump from `ssh -G`
)

func (s JumpSource) String() string {
	switch s {
	case JumpHostsFile:
		return "hosts file"
	case JumpSSHConfig:
		return "ssh config"
	}
	return "direct"
}

// sshJump returns the proxyjump from `ssh -G host` stdout, "" if none.
// Errors mean direct: the lookup is best effort.
func sshJump(host string) string {
	out, err := run.Stdout("ssh", "-G", host)
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.EqualFold(f[0], "proxyjump") {
			if strings.EqualFold(f[1], "none") {
				return ""
			}
			return f[1]
		}
	}
	return ""
}

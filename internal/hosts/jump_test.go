package hosts

import (
	"strings"
	"testing"
)

func TestParseJumpHost(t *testing.T) {
	// Fake prints proxyjump only for `ssh -G web.corp`.
	const sshG = `if [ "$1" = -G ] && [ "$2" = web.corp ]; then
  echo "user someone"; echo "proxyjump uts1"; echo "port 22"
fi`
	tests := []struct {
		name       string
		ssh        string
		input      string
		jump       string
		jumpSource JumpSource
	}{
		{"ssh -G proxyjump used for HostName", sshG, "Host web\n  HostName web.corp\n", "uts1", JumpSSHConfig},
		{"no proxyjump from ssh -G is direct", sshG, "Host db\n  HostName db.corp\n", "", JumpDirect},
		{"ProxyJump none beats ssh -G", sshG, "Host web\n  HostName web.corp\n  ProxyJump none\n", "", JumpDirect},
		{"ProxyJump alias beats ssh -G", sshG, "Host web\n  HostName web.corp\n  proxyjump uts9\n", "uts9", JumpHostsFile},
		{"ProxyJump from wildcard block", sshG, "Host web\n  HostName web.corp\nHost *\n  PROXYJUMP uts2\n", "uts2", JumpHostsFile},
		{"ssh -G stderr ignored", "echo 'Pseudo-terminal will not be allocated' >&2\necho 'proxyjump bogus' >&2\n" + sshG,
			"Host web\n  HostName web.corp\n", "uts1", JumpSSHConfig},
		{"ssh -G failing is direct", "echo 'proxyjump half' >&2; exit 255", "Host web\n", "", JumpDirect},
		{"ssh -G proxyjump none is direct", "echo 'proxyjump none'", "Host web\n", "", JumpDirect},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeSSH(t, tt.ssh)
			got, err := Parse(strings.NewReader(tt.input))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(got) != 1 {
				t.Fatalf("got %d targets, want 1", len(got))
			}
			if got[0].JumpHost != tt.jump || got[0].JumpSource != tt.jumpSource {
				t.Errorf("got jump %q (%v), want %q (%v)", got[0].JumpHost, got[0].JumpSource, tt.jump, tt.jumpSource)
			}
		})
	}
}

func TestJumpSourceString(t *testing.T) {
	for src, want := range map[JumpSource]string{
		JumpDirect: "direct", JumpHostsFile: "hosts file", JumpSSHConfig: "ssh config",
	} {
		if got := src.String(); got != want {
			t.Errorf("%d: got %q, want %q", src, got, want)
		}
	}
}

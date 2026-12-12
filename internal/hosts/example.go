package hosts

import (
	"os"
	"path/filepath"
)

// example is the commented starter hosts file.
const example = `# rdpgo hosts file: one Host block per Target, ssh-config style.
# Keywords (case-insensitive):
#   HostName   address to connect to (default: the alias)
#   Port       RDP port (default 3389)
#   User       Windows user name, used as written (e.g. DOMAIN\user)
#   ProxyJump  ssh alias of a Jump host, or "none" for direct.
#              Unset: rdpgo asks ` + "`ssh -G`" + ` (your ~/.ssh/config).
#
# The first value found for a keyword wins, so put specific Hosts
# first and keep "Host *" defaults last.

Host web
    HostName web.example.com
    Port 3390
    User DOMAIN\me

# Tunneled through the ssh alias "bastion".
Host db
    HostName db.internal.example.com
    ProxyJump bastion

# Always direct, even if ~/.ssh/config sets a ProxyJump.
Host lab
    HostName 10.0.0.5
    ProxyJump none

# Defaults for every Target. Keep last.
Host *
    User me
`

// CreateExample writes the example hosts file at path, creating its
// folders. An existing file gives an error matching fs.ErrExist.
func CreateExample(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(example)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

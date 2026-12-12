package hosts

import (
	"os"
	"path/filepath"
)

// Path returns $XDG_CONFIG_HOME/rdpgo/hosts, default ~/.config/rdpgo/hosts.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "rdpgo", "hosts"), nil
}

// Load parses the hosts file at path.
// A missing file gives an error matching fs.ErrNotExist.
func Load(path string) ([]Target, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

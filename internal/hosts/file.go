package hosts

import (
	"errors"
	"io/fs"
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

// Load parses the hosts file at path. A missing file is not an
// error: it gives no Targets and missing true.
func Load(path string) (targets []Target, missing bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	targets, err = Parse(f)
	return targets, false, err
}

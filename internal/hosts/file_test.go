package hosts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestPath(t *testing.T) {
	t.Run("uses XDG_CONFIG_HOME", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", "/xdg")
		got, err := Path()
		if err != nil {
			t.Fatal(err)
		}
		if want := "/xdg/rdpgo/hosts"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("defaults to ~/.config", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("HOME", "/home/me")
		got, err := Path()
		if err != nil {
			t.Fatal(err)
		}
		if want := "/home/me/.config/rdpgo/hosts"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestLoad(t *testing.T) {
	t.Run("reads targets", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hosts")
		if err := os.WriteFile(path, []byte("Host web\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Alias != "web" {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("missing file reports not exist", func(t *testing.T) {
		_, err := Load(filepath.Join(t.TempDir(), "hosts"))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("got %v, want fs.ErrNotExist", err)
		}
	})
}

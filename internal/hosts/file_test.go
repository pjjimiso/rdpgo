package hosts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCreateExample(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rdpgo", "nested", "hosts")
	if err := CreateExample(path); err != nil {
		t.Fatal(err)
	}
	got, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []Target{
		{Alias: "web", Address: "web.example.com", Port: 3390, User: `DOMAIN\me`},
		{Alias: "db", Address: "db.internal.example.com", Port: 3389, User: "me", JumpHost: "jump", JumpSource: JumpHostsFile},
		{Alias: "lab", Address: "10.0.0.5", Port: 3389, User: "me"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestCreateExampleKeepsExisting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(path, []byte("Host mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CreateExample(path); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("got %v, want fs.ErrExist", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "Host mine\n" {
		t.Errorf("file overwritten: %q", b)
	}
}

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
		got, missing, err := Load(path)
		if err != nil || missing {
			t.Fatal(err, missing)
		}
		if len(got) != 1 || got[0].Alias != "web" {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("missing file is not an error", func(t *testing.T) {
		got, missing, err := Load(filepath.Join(t.TempDir(), "hosts"))
		if err != nil || !missing || got != nil {
			t.Errorf("got %v %v %v, want nil true nil", got, missing, err)
		}
	})
	t.Run("other errors returned", func(t *testing.T) {
		_, missing, err := Load(t.TempDir()) // a directory
		if err == nil || missing {
			t.Errorf("got %v %v, want error, not missing", missing, err)
		}
	})
}

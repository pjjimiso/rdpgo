package hosts

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeSSH puts an `ssh` script with the given body first on PATH.
func fakeSSH(t testing.TB, body string) {
	t.Helper()
	dir := t.TempDir()
	writeSSH(t, dir, body)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func writeSSH(t testing.TB, dir, body string) {
	script := "#!/usr/bin/env bash\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestMain keeps tests off the real ssh: the default fake prints nothing.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "rdpgo-ssh")
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
		panic(err)
	}
	os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

package client

import (
	"errors"
	"strings"
	"testing"
)

func TestMstscUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := Mstsc{}.Available()
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v, want ErrUnavailable", err)
	}
	if want := "mstsc not available; Linux client not yet supported"; err.Error() != want {
		t.Errorf("message %q, want %q", err, want)
	}
	if strings.Contains(ErrUnavailable.Error(), "mstsc") {
		t.Errorf("generic error %q names mstsc", ErrUnavailable)
	}
}

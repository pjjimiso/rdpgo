package tui

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/pjjimiso/rdpgo/internal/client"
	"github.com/pjjimiso/rdpgo/internal/conn"
	"github.com/pjjimiso/rdpgo/internal/hosts"
)

var web = hosts.Target{Alias: "web", Address: "web.example.com", Port: 3389}

// fakeClient fails every Run with err.
type fakeClient struct{ err error }

func (fakeClient) Available() error { return nil }
func (c fakeClient) Run(context.Context, hosts.Target, string, int, io.Writer) error {
	return c.err
}

func TestDetailsShowsPortAndOpenFor(t *testing.T) {
	now := time.Now()
	got := details(web, conn.Info{Port: 40123, Since: now.Add(-90 * time.Second)}, true, now)
	for _, want := range []string{"Local port", "40123", "Open for", "1m30s"} {
		if !strings.Contains(got, want) {
			t.Errorf("details lacks %q:\n%s", want, got)
		}
	}
}

func TestDetailsNotOpen(t *testing.T) {
	got := details(web, conn.Info{}, false, time.Now())
	for _, l := range strings.Split(got, "\n") {
		if strings.Contains(l, "Local port") || strings.Contains(l, "Open for") {
			if !strings.HasSuffix(strings.TrimSpace(l), "-") {
				t.Errorf("line %q: want -", l)
			}
		}
	}
}

func TestReloadKeepsFailedError(t *testing.T) {
	mgr := conn.New(fakeClient{errors.New("boom")})
	defer mgr.CloseAll()
	if err := mgr.Connect(web); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(5 * time.Second)
	for mgr.State("web") != conn.Failed {
		select {
		case <-mgr.Events():
		case <-timeout:
			t.Fatal("never Failed")
		}
	}
	m := New("hosts", []hosts.Target{web}, false, mgr)
	it := m.list.Items()[0].(item)
	if !strings.Contains(it.Description(), "boom") {
		t.Errorf("description %q lacks error", it.Description())
	}
}

func TestConnectErrMsg(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{conn.ErrAlreadyConnected, "web is already connected"},
		{conn.ErrClientOpen, "web: Remote Desktop still open"},
		{client.ErrUnavailable, client.ErrUnavailable.Error()},
	}
	for _, tt := range tests {
		if got := connectErrMsg("web", tt.err); got != tt.want {
			t.Errorf("connectErrMsg(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

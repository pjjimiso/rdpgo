package main

import (
	"context"
	"errors"
	"log"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/pjjimiso/rdpgo/internal/client"
	"github.com/pjjimiso/rdpgo/internal/conn"
	"github.com/pjjimiso/rdpgo/internal/hosts"
	"github.com/pjjimiso/rdpgo/internal/logs"
	"github.com/pjjimiso/rdpgo/internal/tui"
)

func main() {
	path, err := hosts.Path()
	if err != nil {
		log.Fatal(err)
	}
	targets, missing, err := hosts.Load(path)
	if err != nil {
		log.Fatal(err)
	}
	logDir, err := logs.Dir()
	if err != nil {
		log.Fatal(err)
	}
	// SIGHUP (terminal closed) must reach CloseAll too.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP)
	defer stop()
	mgr := conn.New(client.Mstsc{}, conn.WithLogs(logs.New(logDir, logs.DefaultMax)))
	_, err = tea.NewProgram(tui.New(path, targets, missing, mgr), tea.WithContext(ctx)).Run()
	mgr.CloseAll() // incl. Ctrl+C and Connections a reload removed
	if err != nil && !errors.Is(err, tea.ErrInterrupted) && !errors.Is(err, tea.ErrProgramKilled) {
		log.Fatal(err)
	}
}

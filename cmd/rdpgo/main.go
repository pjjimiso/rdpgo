package main

import (
	"errors"
	"io/fs"
	"log"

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
	targets, err := hosts.Load(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		log.Fatal(err)
	}
	logDir, err := logs.Dir()
	if err != nil {
		log.Fatal(err)
	}
	mgr := conn.New(client.Mstsc{}, conn.WithLogs(logs.New(logDir, logs.DefaultMax)))
	_, err = tea.NewProgram(tui.New(path, targets, missing, mgr)).Run()
	mgr.CloseAll() // incl. Connections whose Target a reload removed
	if err != nil {
		log.Fatal(err)
	}
}

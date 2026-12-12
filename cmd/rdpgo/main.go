package main

import (
	"errors"
	"io/fs"
	"log"

	tea "charm.land/bubbletea/v2"

	"github.com/pjjimiso/rdpgo/internal/hosts"
	"github.com/pjjimiso/rdpgo/internal/tui"
)

func main() {
	path, err := hosts.Path()
	if err != nil {
		log.Fatal(err)
	}
	targets, err := hosts.Load(path)
	var missing string
	if errors.Is(err, fs.ErrNotExist) {
		missing = path
	} else if err != nil {
		log.Fatal(err)
	}
	if _, err := tea.NewProgram(tui.New(targets, missing)).Run(); err != nil {
		log.Fatal(err)
	}
}

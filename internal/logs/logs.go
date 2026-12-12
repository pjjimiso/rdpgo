// Package logs keeps each Target's log: a capped in-memory buffer
// for the log pane plus an append-only file.
package logs

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Source says who produced a line.
type Source int

const (
	Rdpgo Source = iota
	SSH
	Client
)

func (s Source) String() string {
	switch s {
	case SSH:
		return "ssh"
	case Client:
		return "client"
	}
	return "rdpgo"
}

// Line is one log line.
type Line struct {
	Time   time.Time
	Source Source
	Text   string
}

// String formats l for the log pane.
func (l Line) String() string {
	return l.Time.Format("15:04:05") + " [" + l.Source.String() + "] " + l.Text
}

// fileLine formats l for the log file.
func (l Line) fileLine() string {
	return l.Time.Format("2006-01-02 15:04:05.000") + " [" + l.Source.String() + "] " + l.Text + "\n"
}

// DefaultMax is the default lines kept per Target.
const DefaultMax = 1000

// Dir returns $XDG_STATE_HOME/rdpgo, default ~/.local/state/rdpgo.
func Dir() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "rdpgo"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "rdpgo"), nil
}

// Store holds every Target's log, keyed by alias.
type Store struct {
	dir string // "" = memory only
	max int

	mu     sync.Mutex
	lines  map[string][]Line
	failed bool // a file write failed; reported once
}

// New returns a Store keeping max lines per Target in memory and
// appending to dir/<alias>.log. dir "" means no files.
func New(dir string, max int) *Store {
	return &Store{dir: dir, max: max, lines: map[string][]Line{}}
}

// Add appends l to alias's log. Oldest lines past max are dropped.
func (s *Store) Add(alias string, l Line) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addMem(alias, l)
	if s.dir == "" {
		return
	}
	if err := s.appendFile(alias, l); err != nil && !s.failed {
		s.failed = true // shown in the pane only, once
		s.addMem(alias, Line{Time: l.Time, Source: Rdpgo, Text: "log file: " + err.Error()})
	}
}

func (s *Store) addMem(alias string, l Line) {
	ls := append(s.lines[alias], l)
	if len(ls) > s.max {
		ls = ls[len(ls)-s.max:] // append reallocs; memory stays bounded
	}
	s.lines[alias] = ls
}

// Lines returns a copy of alias's in-memory log, oldest first.
func (s *Store) Lines(alias string) []Line {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Line(nil), s.lines[alias]...)
}

// Since returns alias's in-memory lines from src at or after t.
func (s *Store) Since(alias string, src Source, t time.Time) []Line {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Line
	for _, l := range s.lines[alias] {
		if l.Source == src && !l.Time.Before(t) {
			out = append(out, l)
		}
	}
	return out
}

// appendFile opens per line: simple, and safe across restarts.
func (s *Store) appendFile(alias string, l Line) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, alias+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(l.fileLine())
	return errors.Join(err, f.Close())
}

// LineWriter splits written bytes into lines and calls emit for
// each, without the trailing \r\n. Close emits any partial line.
type LineWriter struct {
	emit func(string)
	buf  []byte
}

// NewLineWriter returns a LineWriter calling emit per line.
func NewLineWriter(emit func(string)) *LineWriter { return &LineWriter{emit: emit} }

func (w *LineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		w.emit(string(bytes.TrimRight(w.buf[:i], "\r")))
		w.buf = w.buf[i+1:]
	}
}

func (w *LineWriter) Close() error {
	if len(w.buf) > 0 {
		w.emit(string(bytes.TrimRight(w.buf, "\r")))
		w.buf = nil
	}
	return nil
}

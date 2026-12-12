// Package hosts reads the hosts file into Targets.
package hosts

import (
	"bufio"
	"io"
	"strings"
)

// Target is one Host entry in the hosts file.
type Target struct {
	Alias   string
	Address string
}

// Parse reads hosts-file text into Targets, in file order.
func Parse(r io.Reader) ([]Target, error) {
	var targets []Target
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		key, val := strings.ToLower(fields[0]), fields[1]
		if key == "host" {
			targets = append(targets, Target{Alias: val})
			continue
		}
		if len(targets) == 0 {
			continue // keyword before any Host
		}
		cur := &targets[len(targets)-1]
		switch key {
		case "hostname":
			cur.Address = val
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	// HostName defaults to alias.
	for i := range targets {
		if targets[i].Address == "" {
			targets[i].Address = targets[i].Alias
		}
	}
	return targets, nil
}

// Package hosts reads the hosts file into Targets.
package hosts

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

// DefaultPort is the RDP port used when Port is unset.
const DefaultPort = 3389

// JumpSource says where a Target's Jump host decision came from.
type JumpSource int

const (
	JumpDirect    JumpSource = iota // no ProxyJump anywhere
	JumpHostsFile                   // ProxyJump in hosts file (incl. none)
	JumpSSHConfig                   // ssh -G
)

// Target is one Host entry in the hosts file.
type Target struct {
	Alias      string
	Address    string
	Port       int
	User       string // verbatim
	JumpHost   string // "" = direct
	JumpSource JumpSource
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
		case "port":
			if p, err := strconv.Atoi(val); err == nil {
				cur.Port = p
			}
		case "user":
			cur.User = val
		case "proxyjump":
			cur.JumpSource = JumpHostsFile
			cur.JumpHost = val
			if strings.EqualFold(val, "none") {
				cur.JumpHost = ""
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for i := range targets {
		if targets[i].Address == "" {
			targets[i].Address = targets[i].Alias
		}
		if targets[i].Port == 0 {
			targets[i].Port = DefaultPort
		}
	}
	return targets, nil
}

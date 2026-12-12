// Package hosts reads the hosts file into Targets.
package hosts

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

// DefaultPort is the RDP port used when a Target sets no Port.
const DefaultPort = 3389

// Target is one Host entry in the hosts file.
type Target struct {
	Alias   string
	Address string
	Port    int
	User    string // verbatim

	JumpHost   string // "" = direct
	JumpSource JumpSource
}

// Tunneled reports whether t goes through a Jump host.
func (t Target) Tunneled() bool { return t.JumpHost != "" }

// block is one Host section: its patterns and settings in file order.
type block struct {
	patterns []string
	settings [][2]string // lowercased keyword, value
}

// Parse reads hosts-file text into Targets, in file order.
// Follows ssh-config rules: wildcard Host blocks are defaults, not
// Targets, and the first value found for a setting wins.
func Parse(r io.Reader) ([]Target, error) {
	blocks := []block{{patterns: []string{"*"}}} // keywords before any Host apply to all
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		key, args := splitLine(sc.Text())
		if key == "" || strings.HasPrefix(key, "#") || len(args) == 0 {
			continue
		}
		key = strings.ToLower(key)
		if key == "host" {
			blocks = append(blocks, block{patterns: args})
			continue
		}
		cur := &blocks[len(blocks)-1]
		cur.settings = append(cur.settings, [2]string{key, args[0]})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	var targets []Target
	for _, b := range blocks[1:] {
		if isPattern(b.patterns) {
			continue
		}
		for _, alias := range b.patterns {
			targets = append(targets, resolve(alias, blocks))
		}
	}
	return targets, nil
}

// splitLine splits a line into keyword and args. Like ssh, the
// keyword may be followed by "=" ("Key=Value", "Key = Value").
func splitLine(line string) (key string, args []string) {
	line = strings.TrimLeft(line, " \t")
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return line, nil
	}
	key, rest := line[:i], strings.TrimLeft(line[i:], " \t")
	rest = strings.TrimPrefix(rest, "=")
	return key, strings.Fields(rest)
}

// resolve applies every matching block to alias; first value wins.
func resolve(alias string, blocks []block) Target {
	seen := map[string]string{}
	for _, b := range blocks {
		if !matches(alias, b.patterns) {
			continue
		}
		for _, kv := range b.settings {
			if _, ok := seen[kv[0]]; !ok {
				seen[kv[0]] = kv[1]
			}
		}
	}
	t := Target{Alias: alias, Address: alias, Port: DefaultPort, User: seen["user"]}
	if v, ok := seen["hostname"]; ok {
		t.Address = v
	}
	if p, err := strconv.Atoi(seen["port"]); err == nil {
		t.Port = p
	}
	switch pj, ok := seen["proxyjump"]; {
	case ok && strings.EqualFold(pj, "none"):
	case ok:
		t.JumpHost, t.JumpSource = pj, JumpHostsFile
	default:
		if j := sshJump(t.Address); j != "" {
			t.JumpHost, t.JumpSource = j, JumpSSHConfig
		}
	}
	return t
}

// isPattern reports whether a Host line has wildcards or negations.
func isPattern(patterns []string) bool {
	for _, p := range patterns {
		if strings.ContainsAny(p, "*?!") {
			return true
		}
	}
	return false
}

// matches applies ssh Host matching: some pattern matches and no
// negated (!) pattern does. Case-insensitive.
func matches(name string, patterns []string) bool {
	name = strings.ToLower(name)
	ok := false
	for _, p := range patterns {
		p = strings.ToLower(p)
		if neg, found := strings.CutPrefix(p, "!"); found {
			if glob(neg, name) {
				return false
			}
		} else if glob(p, name) {
			ok = true
		}
	}
	return ok
}

// glob matches s against p with ssh wildcards: * any run, ? one char.
func glob(p, s string) bool {
	for len(p) > 0 {
		switch p[0] {
		case '*':
			for i := 0; i <= len(s); i++ {
				if glob(p[1:], s[i:]) {
					return true
				}
			}
			return false
		case '?':
			if len(s) == 0 {
				return false
			}
		default:
			if len(s) == 0 || p[0] != s[0] {
				return false
			}
		}
		p, s = p[1:], s[1:]
	}
	return len(s) == 0
}

package hosts

import (
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []Target
	}{
		{
			name:  "target with HostName",
			input: "Host web\n  HostName web.example.com\n",
			want:  []Target{{Alias: "web", Address: "web.example.com", Port: 3389}},
		},
		{
			name:  "target without HostName uses alias",
			input: "Host db01\n",
			want:  []Target{{Alias: "db01", Address: "db01", Port: 3389}},
		},
		{
			name:  "several targets kept in file order",
			input: "Host zeta\nHost alpha\n  HostName 10.0.0.1\nHost mid\n",
			want: []Target{
				{Alias: "zeta", Address: "zeta", Port: 3389},
				{Alias: "alpha", Address: "10.0.0.1", Port: 3389},
				{Alias: "mid", Address: "mid", Port: 3389},
			},
		},
		{
			name: "blank lines and comments ignored",
			input: "# my targets\n\nHost web\n  # HostName old.example.com\n\n" +
				"  HostName web.example.com\n#Host fake\n",
			want: []Target{{Alias: "web", Address: "web.example.com", Port: 3389}},
		},
		{
			name:  "explicit Port",
			input: "Host web\n  Port 3390\n",
			want:  []Target{{Alias: "web", Address: "web", Port: 3390}},
		},
		{
			name:  "User kept verbatim with backslash",
			input: "Host web\n  User AMR\\pjjimiso\n",
			want:  []Target{{Alias: "web", Address: "web", Port: 3389, User: `AMR\pjjimiso`}},
		},
		{
			name:  "ProxyJump none is direct, from hosts file",
			input: "Host web\n  ProxyJump none\n",
			want:  []Target{{Alias: "web", Address: "web", Port: 3389, JumpSource: JumpHostsFile}},
		},
		{
			name:  "ProxyJump alias",
			input: "Host web\n  ProxyJump uts1\n",
			want: []Target{{Alias: "web", Address: "web", Port: 3389,
				JumpHost: "uts1", JumpSource: JumpHostsFile}},
		},
		{
			name:  "no ProxyJump is direct",
			input: "Host web\n",
			want:  []Target{{Alias: "web", Address: "web", Port: 3389, JumpSource: JumpDirect}},
		},
		{
			name:  "empty input",
			input: "",
			want:  nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tt.input))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

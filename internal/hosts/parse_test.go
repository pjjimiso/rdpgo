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
			name:  "Host * User placed last fills in missing User",
			input: "Host web\n  User me\nHost db\nHost *\n  User fallback\n",
			want: []Target{
				{Alias: "web", Address: "web", Port: 3389, User: "me"},
				{Alias: "db", Address: "db", Port: 3389, User: "fallback"},
			},
		},
		{
			name:  "Host * placed first overrides Target User",
			input: "Host *\n  User first\nHost web\n  User mine\n",
			want:  []Target{{Alias: "web", Address: "web", Port: 3389, User: "first"}},
		},
		{
			name:  "first value wins within a block",
			input: "Host web\n  HostName a\n  HostName b\n",
			want:  []Target{{Alias: "web", Address: "a", Port: 3389}},
		},
		{
			name: "wildcard blocks are not Targets but supply matching values",
			input: "Host *.corp !skip.corp\n  Port 3390\nHost web.corp\nHost skip.corp\n" +
				"Host db?\n  User d\nHost db1\nHost other\n",
			want: []Target{
				{Alias: "web.corp", Address: "web.corp", Port: 3390},
				{Alias: "skip.corp", Address: "skip.corp", Port: 3389},
				{Alias: "db1", Address: "db1", Port: 3389, User: "d"},
				{Alias: "other", Address: "other", Port: 3389},
			},
		},
		{
			name:  "keywords are case-insensitive",
			input: "HOST web\n  hostname web.example.com\n  PORT 3390\n  uSeR AMR\\me\n",
			want:  []Target{{Alias: "web", Address: "web.example.com", Port: 3390, User: `AMR\me`}},
		},
		{
			name:  "keywords before any Host apply to all",
			input: "User global\nHost web\n",
			want:  []Target{{Alias: "web", Address: "web", Port: 3389, User: "global"}},
		},
		{
			name:  "multiple names on one Host line are each a Target",
			input: "Host a b\n  User u\n",
			want: []Target{
				{Alias: "a", Address: "a", Port: 3389, User: "u"},
				{Alias: "b", Address: "b", Port: 3389, User: "u"},
			},
		},
		{
			name:  "Key=Value form",
			input: "Host=web\n  HostName=web.example.com\n  Port=3390\n",
			want:  []Target{{Alias: "web", Address: "web.example.com", Port: 3390}},
		},
		{
			name:  "Key = Value form",
			input: "Host = web\n  HostName = web.example.com\n  User =me\n  Port= 3390\n",
			want:  []Target{{Alias: "web", Address: "web.example.com", Port: 3390, User: "me"}},
		},
		{
			name:  "Host = with several names",
			input: "Host = a b\n",
			want: []Target{
				{Alias: "a", Address: "a", Port: 3389},
				{Alias: "b", Address: "b", Port: 3389},
			},
		},
		{
			name:  "tab-separated Key = Value",
			input: "Host web\n\tHostName\t=\tweb.example.com\n",
			want:  []Target{{Alias: "web", Address: "web.example.com", Port: 3389}},
		},
		{
			name:  "keyword with = but no value ignored",
			input: "Host web\n  HostName =\n",
			want:  []Target{{Alias: "web", Address: "web", Port: 3389}},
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

func TestTunneled(t *testing.T) {
	if (Target{}).Tunneled() {
		t.Error("direct Target is Tunneled")
	}
	if !(Target{JumpHost: "jump"}).Tunneled() {
		t.Error("Target with Jump host not Tunneled")
	}
}

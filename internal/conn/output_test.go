package conn

import (
	"fmt"
	"testing"

	"github.com/pjjimiso/rdpgo/internal/logs"
)

// The output hook #4 wires ssh stderr into. Stands in for a fake
// ssh test until ssh runs here.
func TestOutputTagsLines(t *testing.T) {
	m := New(nil)
	w := m.output("web", logs.SSH)
	fmt.Fprint(w, "channel 0: open failed\r\nlast")
	w.Close()
	got := m.Log("web")
	if len(got) != 2 || got[0].Source != logs.SSH ||
		got[0].Text != "channel 0: open failed" || got[1].Text != "last" {
		t.Fatalf("got %+v, want two ssh lines", got)
	}
	ev, ok := (<-m.Events()).(LogEvent)
	if !ok || ev.Alias != "web" || ev.Line.Source != logs.SSH {
		t.Errorf("event %+v, want web ssh LogEvent", ev)
	}
}

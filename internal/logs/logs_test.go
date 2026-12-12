package logs

import (
	"reflect"
	"testing"
	"time"
)

func TestSince(t *testing.T) {
	s := New("", DefaultMax)
	t0 := time.Now()
	s.Add("a", Line{Time: t0.Add(-time.Second), Source: SSH, Text: "old"})
	s.Add("a", Line{Time: t0, Source: SSH, Text: "at"})
	s.Add("a", Line{Time: t0.Add(time.Second), Source: Rdpgo, Text: "other src"})
	s.Add("a", Line{Time: t0.Add(time.Second), Source: SSH, Text: "new"})
	s.Add("b", Line{Time: t0.Add(time.Second), Source: SSH, Text: "other alias"})
	got := s.Since("a", SSH, t0)
	var texts []string
	for _, l := range got {
		texts = append(texts, l.Text)
	}
	if want := []string{"at", "new"}; !reflect.DeepEqual(texts, want) {
		t.Errorf("got %q, want %q", texts, want)
	}
}

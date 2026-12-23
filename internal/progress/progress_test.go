package progress

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestLineWithTotal(t *testing.T) {
	got := Line("base.txz", 50<<20, 100<<20, 10*time.Second)
	for _, want := range []string{"base.txz", "50.0%", "50.0/100.0 MiB", "5.0 MiB/s", "ETA 10s"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

func TestLineUnknownTotal(t *testing.T) {
	got := Line("x", 2<<20, -1, time.Second)
	if strings.Contains(got, "%") || !strings.Contains(got, "2.0 MiB") {
		t.Fatalf("unexpected line: %q", got)
	}
}

func TestBarFinishesWithNewline(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, "f", 1<<20)
	if _, err := b.Write(make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "100.0%") || !strings.HasSuffix(out, "\n") {
		t.Fatalf("unexpected output: %q", out)
	}
}

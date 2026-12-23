package progress

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const barWidth = 30

func Line(label string, done, total int64, elapsed time.Duration) string {
	mib := func(n int64) float64 { return float64(n) / (1 << 20) }
	speed := 0.0
	if s := elapsed.Seconds(); s > 0 {
		speed = mib(done) / s
	}
	if total <= 0 {
		return fmt.Sprintf("%s  %.1f MiB  %.1f MiB/s", label, mib(done), speed)
	}
	if done > total {
		done = total
	}
	frac := float64(done) / float64(total)
	filled := int(frac * barWidth)
	eta := "--"
	if speed > 0 {
		secs := float64(total-done) / (speed * (1 << 20))
		eta = (time.Duration(secs * float64(time.Second))).Round(time.Second).String()
	}
	return fmt.Sprintf("%s  [%s%s] %5.1f%%  %.1f/%.1f MiB  %.1f MiB/s  ETA %s",
		label, strings.Repeat("#", filled), strings.Repeat("-", barWidth-filled),
		frac*100, mib(done), mib(total), speed, eta)
}

type Bar struct {
	w      io.Writer
	label  string
	total  int64
	done   int64
	start  time.Time
	last   time.Time
}

func New(w io.Writer, label string, total int64) *Bar {
	return &Bar{w: w, label: label, total: total, start: time.Now()}
}

func (b *Bar) Write(p []byte) (int, error) {
	b.done += int64(len(p))
	if time.Since(b.last) >= 100*time.Millisecond {
		b.render()
	}
	return len(p), nil
}

func (b *Bar) render() {
	b.last = time.Now()
	fmt.Fprintf(b.w, "\r%s\033[K", Line(b.label, b.done, b.total, time.Since(b.start)))
}

func (b *Bar) Close() error {
	b.render()
	_, err := fmt.Fprintln(b.w)
	return err
}

type nop struct{}

func (nop) Write(p []byte) (int, error) { return len(p), nil }
func (nop) Close() error                { return nil }

func Nop() io.WriteCloser { return nop{} }

func IsTTY(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

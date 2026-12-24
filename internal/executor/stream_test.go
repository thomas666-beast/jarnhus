package executor

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

type stubRunner struct{ called bool }

func (s *stubRunner) Run(ctx context.Context, op Operation) (Result, error) {
	s.called = true
	return Result{}, nil
}

func TestStreamRunnerStreamsMatchingOps(t *testing.T) {
	next := &stubRunner{}
	var out bytes.Buffer
	r := StreamRunner{Next: next, Out: &out, Prefixes: []string{"pkg-"}}

	res, err := r.Run(context.Background(), Operation{ID: "pkg-install-web", Argv: []string{"sh", "-c", "echo hi; exit 3"}})
	if err != nil || res.ExitCode != 3 || next.called {
		t.Fatalf("res=%+v err=%v next=%v", res, err, next.called)
	}
	if !strings.Contains(out.String(), "hi") || !strings.Contains(res.Stdout, "hi") {
		t.Fatalf("output not streamed and captured: out=%q res=%q", out.String(), res.Stdout)
	}
}

func TestStreamRunnerDelegatesOtherOps(t *testing.T) {
	next := &stubRunner{}
	r := StreamRunner{Next: next, Out: &bytes.Buffer{}, Prefixes: []string{"pkg-"}}
	if _, err := r.Run(context.Background(), Operation{ID: "jail-start-web", Argv: []string{"true"}}); err != nil || !next.called {
		t.Fatalf("expected delegation, err=%v called=%v", err, next.called)
	}
}

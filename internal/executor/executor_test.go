package executor

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestDryRunDoesNotExecute(t *testing.T) {
	fr := &FakeRunner{}
	var out bytes.Buffer
	x := &Executor{Runner: fr, DryRun: true, Out: &out}
	if err := x.Do(context.Background(), Operation{ID: "1", Argv: []string{"zfs", "list"}}); err != nil {
		t.Fatal(err)
	}
	if len(fr.Calls) != 0 {
		t.Fatal("dry-run executed a command")
	}
	if out.String() != "[dry-run] zfs list\n" {
		t.Fatalf("unexpected output: %q", out.String())
	}
}

func TestNonZeroExitReturnsFailedError(t *testing.T) {
	fr := &FakeRunner{Responses: map[string]Result{
		"false": {ExitCode: 1, Stderr: "boom"},
	}}
	x := &Executor{Runner: fr, Out: &bytes.Buffer{}}
	err := x.Do(context.Background(), Operation{ID: "2", Argv: []string{"false"}})
	var fe *FailedError
	if !errors.As(err, &fe) || fe.Result.ExitCode != 1 {
		t.Fatalf("expected FailedError, got %v", err)
	}
}

func TestHashIsDeterministic(t *testing.T) {
	a := Operation{ID: "a", Kind: KindCmdRun, Argv: []string{"echo", "x"}}
	b := Operation{ID: "b", Kind: KindCmdRun, Argv: []string{"echo", "x"}}
	if a.Hash() != b.Hash() {
		t.Fatal("hash should ignore ID")
	}
}

package network

import (
	"context"
	"errors"
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/executor"
)

type fakeRunner map[string]executor.Result

func (f fakeRunner) Run(_ context.Context, op executor.Operation) (executor.Result, error) {
	if r, ok := f[op.Argv[len(op.Argv)-1]]; ok {
		return r, nil
	}
	return executor.Result{ExitCode: 1}, nil
}

func TestCheckIPFW(t *testing.T) {
	var conflict *IPFWConflictError
	if w, err := CheckIPFW(HostProbe{}); w != "" || err != nil {
		t.Fatalf("disabled ipfw should pass, got %q %v", w, err)
	}
	if w, err := CheckIPFW(HostProbe{IPFWEnabled: true, IPFWDefaultAccept: true}); w == "" || err != nil {
		t.Fatalf("default-accept should warn only, got %q %v", w, err)
	}
	if _, err := CheckIPFW(HostProbe{IPFWEnabled: true}); !errors.As(err, &conflict) {
		t.Fatalf("default-deny should fail, got %v", err)
	}
}

func TestPreflight(t *testing.T) {
	run := func(r fakeRunner, needsPF bool) ([]string, error) {
		x := &executor.Executor{Runner: r}
		return Preflight(context.Background(), x, needsPF)
	}
	deny := fakeRunner{
		"net.inet.ip.fw.enable":            {Stdout: "1\n"},
		"net.inet.ip.fw.default_to_accept": {Stdout: "0\n"},
	}
	var conflict *IPFWConflictError
	if _, err := run(deny, true); !errors.As(err, &conflict) {
		t.Fatalf("want conflict, got %v", err)
	}
	if _, err := run(deny, false); err != nil {
		t.Fatalf("plans without pf must skip the check, got %v", err)
	}
	if w, err := run(fakeRunner{}, true); err != nil || len(w) != 0 {
		t.Fatalf("ipfw not loaded must pass, got %v %v", w, err)
	}
}

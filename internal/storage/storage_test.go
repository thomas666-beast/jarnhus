package storage

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/executor"
)

func newMgr(typ Type) (*Manager, *executor.FakeRunner) {
	fr := &executor.FakeRunner{Responses: map[string]executor.Result{}}
	return &Manager{
		Exec: &executor.Executor{Runner: fr, Out: io.Discard},
		Type: typ, Dataset: "zroot/jails", JailsDir: "/usr/local/jails",
	}, fr
}

func argv(fr *executor.FakeRunner, i int) string {
	return strings.Join(fr.Calls[i].Argv, " ")
}

func TestCreateZFS(t *testing.T) {
	m, fr := newMgr(ZFS)
	if err := m.Create(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	want := "zfs create -p -o mountpoint=/usr/local/jails/a zroot/jails/a"
	if got := argv(fr, 0); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCreateDir(t *testing.T) {
	m, fr := newMgr(Dir)
	_ = m.Create(context.Background(), "a")
	if got := argv(fr, 0); got != "mkdir -p /usr/local/jails/a" {
		t.Fatalf("got %q", got)
	}
}

func TestShQuote(t *testing.T) {
	if got := shQuote("it's"); got != `'it'\''s'` {
		t.Fatalf("got %s", got)
	}
}

func TestPopulate(t *testing.T) {
	m, fr := newMgr(ZFS)
	if err := m.Populate(context.Background(), "/var/db/jarnhus/releases/15.1-RELEASE", "a"); err != nil {
		t.Fatal(err)
	}
	c := fr.Calls[0].Argv
	if c[0] != "sh" || c[1] != "-c" ||
		!strings.Contains(c[2], "-C '/var/db/jarnhus/releases/15.1-RELEASE' -cf -") ||
		!strings.Contains(c[2], "-C '/usr/local/jails/a' -xpf -") {
		t.Fatalf("unexpected script: %v", c)
	}
}

func TestSnapshotRequiresZFS(t *testing.T) {
	m, _ := newMgr(Dir)
	if err := m.Snapshot(context.Background(), "a", "t"); !errors.Is(err, ErrNoSnapshots) {
		t.Fatalf("got %v", err)
	}
	m, fr := newMgr(ZFS)
	_ = m.Snapshot(context.Background(), "a", "pre-deploy")
	if got := argv(fr, 0); got != "zfs snapshot zroot/jails/a@pre-deploy" {
		t.Fatalf("got %q", got)
	}
}

func TestDestroyDirClearsFlagsFirst(t *testing.T) {
	m, fr := newMgr(Dir)
	_ = m.Destroy(context.Background(), "a")
	if argv(fr, 0) != "chflags -R noschg /usr/local/jails/a" || argv(fr, 1) != "rm -rf /usr/local/jails/a" {
		t.Fatalf("unexpected calls: %v", fr.Calls)
	}
}

func TestDetect(t *testing.T) {
	m, fr := newMgr(Dir)
	if m.Detect(context.Background()) != ZFS {
		t.Fatal("expected ZFS when zpool succeeds")
	}
	fr.Responses["zpool list -H -o name zroot"] = executor.Result{ExitCode: 1}
	if m.Detect(context.Background()) != Dir {
		t.Fatal("expected fallback to dir when pool is missing")
	}
}

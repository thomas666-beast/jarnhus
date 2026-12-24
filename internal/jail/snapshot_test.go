package jail

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/state"
	"github.com/thomas666-beast/jarnhus/internal/storage"
)

type snapRunner struct {
	calls [][]string
	fn    func(argv []string) executor.Result
}

func (r *snapRunner) Run(_ context.Context, op executor.Operation) (executor.Result, error) {
	r.calls = append(r.calls, op.Argv)
	if r.fn != nil {
		return r.fn(op.Argv), nil
	}
	return executor.Result{}, nil
}

func snapTestManager(t *testing.T, r *snapRunner, j *state.Jail) *Manager {
	t.Helper()
	st := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err := st.Update(func(s *state.State) error {
		s.Jails[j.Name] = j
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return &Manager{Exec: &executor.Executor{Runner: r, Out: io.Discard}, State: st, Out: io.Discard}
}

func zfsJail() *state.Jail {
	return &state.Jail{Name: "web", Storage: string(storage.ZFS), Dataset: "zroot/jails/web"}
}

func TestSnapshotName(t *testing.T) {
	now = func() time.Time { return time.Date(2026, 12, 24, 12, 30, 0, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
	r := &snapRunner{}
	m := snapTestManager(t, r, zfsJail())
	snap, err := m.Snapshot(context.Background(), "web", "pre-up")
	if err != nil || snap != "pre-up-20261224T123000Z" {
		t.Fatalf("got %q %v", snap, err)
	}
	want := []string{"zfs", "snapshot", "zroot/jails/web@pre-up-20261224T123000Z"}
	if len(r.calls) != 1 || !reflect.DeepEqual(r.calls[0], want) {
		t.Fatalf("got %v", r.calls)
	}
	if _, err := m.Snapshot(context.Background(), "web", "bad label"); err == nil {
		t.Fatal("invalid label must be rejected")
	}
}

func TestSnapshotNeedsZFS(t *testing.T) {
	m := snapTestManager(t, &snapRunner{}, &state.Jail{Name: "web", Storage: "dir"})
	if _, err := m.Snapshot(context.Background(), "web", "x"); !errors.Is(err, ErrNoSnapshots) {
		t.Fatalf("want ErrNoSnapshots, got %v", err)
	}
}

const listOut = "zroot/jails/web@a\t1000\nzroot/jails/web@b\t2000\nzroot/jails/web@c\t3000\nzroot/jails/web/child@x\t4000\n"

func listRunner(running bool) *snapRunner {
	return &snapRunner{fn: func(argv []string) executor.Result {
		switch argv[0] {
		case "zfs":
			if argv[1] == "list" {
				return executor.Result{Stdout: listOut}
			}
		case "jls":
			if running {
				return executor.Result{Stdout: "1\n"}
			}
			return executor.Result{ExitCode: 1}
		}
		return executor.Result{}
	}}
}

func TestSnapshotsListsOnlyOwn(t *testing.T) {
	m := snapTestManager(t, listRunner(false), zfsJail())
	s, err := m.Snapshots(context.Background(), "web")
	if err != nil || len(s) != 3 || s[0].Name != "a" || s[2].Name != "c" {
		t.Fatalf("got %+v %v", s, err)
	}
}

func TestRollback(t *testing.T) {
	r := listRunner(false)
	m := snapTestManager(t, r, zfsJail())
	var got []string
	err := m.Rollback(context.Background(), "web", "a", func(newer []string) bool { got = newer; return true })
	if err != nil || strings.Join(got, ",") != "b,c" {
		t.Fatalf("newer snapshots = %v, err %v", got, err)
	}
	last := r.calls[len(r.calls)-1]
	if !reflect.DeepEqual(last, []string{"zfs", "rollback", "-r", "zroot/jails/web@a"}) {
		t.Fatalf("got %v", last)
	}
}

func TestRollbackGuards(t *testing.T) {
	ctx := context.Background()
	yes := func([]string) bool { return true }
	if err := snapTestManager(t, listRunner(true), zfsJail()).Rollback(ctx, "web", "a", yes); err == nil ||
		!strings.Contains(err.Error(), "stop it first") {
		t.Fatalf("running jail must be refused, got %v", err)
	}
	if err := snapTestManager(t, listRunner(false), zfsJail()).Rollback(ctx, "web", "nope", yes); err == nil {
		t.Fatal("unknown snapshot must be refused")
	}
	r := listRunner(false)
	m := snapTestManager(t, r, zfsJail())
	if err := m.Rollback(ctx, "web", "a", func([]string) bool { return false }); !errors.Is(err, ErrAborted) {
		t.Fatalf("declined confirmation must abort, got %v", err)
	}
	for _, c := range r.calls {
		if len(c) > 1 && c[1] == "rollback" {
			t.Fatal("rollback must not run after declining")
		}
	}
}

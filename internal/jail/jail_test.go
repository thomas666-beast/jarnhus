package jail

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/release"
	"github.com/thomas666-beast/jarnhus/internal/state"
	"github.com/thomas666-beast/jarnhus/internal/storage"
)

func newTestManager(t *testing.T) (*Manager, *executor.FakeRunner) {
	t.Helper()
	fr := &executor.FakeRunner{Responses: map[string]executor.Result{}}
	ex := &executor.Executor{Runner: fr, Out: io.Discard}
	root := t.TempDir()
	rel := &release.Manager{Root: filepath.Join(root, "releases"), Exec: ex}
	if err := os.MkdirAll(rel.Root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rel.Root, "15.1-RELEASE.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Manager{
		Exec:     ex,
		Storage:  &storage.Manager{Exec: ex, Dataset: "zroot/jails", JailsDir: "/usr/local/jails"},
		Releases: rel,
		State:    state.Open(filepath.Join(root, "state.json")),
		ConfDir:  filepath.Join(root, "jail.conf.d"),
		Out:      io.Discard,
	}, fr
}

func called(fr *executor.FakeRunner, prefix string) bool {
	for _, c := range fr.Calls {
		if strings.HasPrefix(strings.Join(c.Argv, " "), prefix) {
			return true
		}
	}
	return false
}

func notRunning(fr *executor.FakeRunner, name string) {
	fr.Responses["jls -j "+name+" jid"] = executor.Result{ExitCode: 1}
}

func TestCreateSequence(t *testing.T) {
	m, fr := newTestManager(t)
	if err := m.Create(context.Background(), "a", "15.1-RELEASE"); err != nil {
		t.Fatal(err)
	}
	want := "zfs create -p -o mountpoint=/usr/local/jails/a zroot/jails/a"
	if got := strings.Join(fr.Calls[1].Argv, " "); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if fr.Calls[2].Argv[0] != "sh" {
		t.Fatalf("expected populate step, got %v", fr.Calls[2].Argv)
	}
	if _, err := os.Stat(filepath.Join(m.ConfDir, "a.conf")); err != nil {
		t.Fatal("conf not written")
	}
	j, err := m.Get("a")
	if err != nil || j.Release != "15.1-RELEASE" || j.Storage != "zfs" {
		t.Fatalf("bad state: %+v %v", j, err)
	}
}

func TestCreateDryRunWritesNothing(t *testing.T) {
	m, fr := newTestManager(t)
	m.Exec.DryRun = true
	if err := m.Create(context.Background(), "a", "15.1-RELEASE"); err != nil {
		t.Fatal(err)
	}
	if len(fr.Calls) != 1 {
		t.Fatalf("only the read-only detect should run, got %d calls", len(fr.Calls))
	}
	if _, err := os.Stat(m.ConfDir); !os.IsNotExist(err) {
		t.Fatal("conf dir created in dry-run")
	}
	if _, err := m.Get("a"); err == nil {
		t.Fatal("state written in dry-run")
	}
}

func TestCreateRejectsUncachedAndDuplicate(t *testing.T) {
	m, _ := newTestManager(t)
	err := m.Create(context.Background(), "a", "14.5-RELEASE")
	if err == nil || !strings.Contains(err.Error(), "release fetch") {
		t.Fatalf("expected hint to fetch, got %v", err)
	}
	if err := m.Create(context.Background(), "a", "15.1-RELEASE"); err != nil {
		t.Fatal(err)
	}
	if err := m.Create(context.Background(), "a", "15.1-RELEASE"); err == nil {
		t.Fatal("duplicate create should fail")
	}
}

func TestStartAlreadyRunning(t *testing.T) {
	m, fr := newTestManager(t)
	_ = m.Create(context.Background(), "a", "15.1-RELEASE")
	fr.Calls = nil
	if err := m.Start(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if called(fr, "service") {
		t.Fatal("start should not call service for a running jail")
	}
}

func TestStopWhenNotRunning(t *testing.T) {
	m, fr := newTestManager(t)
	_ = m.Create(context.Background(), "a", "15.1-RELEASE")
	notRunning(fr, "a")
	fr.Calls = nil
	if err := m.Stop(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if called(fr, "service") {
		t.Fatal("stop should not call service for a stopped jail")
	}
}

func TestDestroy(t *testing.T) {
	m, fr := newTestManager(t)
	_ = m.Create(context.Background(), "a", "15.1-RELEASE")
	notRunning(fr, "a")
	if err := m.Destroy(context.Background(), "a", func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if !called(fr, "zfs destroy -r zroot/jails/a") {
		t.Fatal("dataset not destroyed")
	}
	if _, err := os.Stat(filepath.Join(m.ConfDir, "a.conf")); !os.IsNotExist(err) {
		t.Fatal("conf not removed")
	}
	if _, err := m.Get("a"); err == nil {
		t.Fatal("state entry not removed")
	}
}

func TestDestroyAborted(t *testing.T) {
	m, fr := newTestManager(t)
	_ = m.Create(context.Background(), "a", "15.1-RELEASE")
	fr.Calls = nil
	err := m.Destroy(context.Background(), "a", func() bool { return false })
	if !errors.Is(err, ErrAborted) || len(fr.Calls) != 0 {
		t.Fatalf("abort must not touch anything: %v %d", err, len(fr.Calls))
	}
	if _, err := m.Get("a"); err != nil {
		t.Fatal("jail removed despite abort")
	}
}

func TestJexecArgv(t *testing.T) {
	m, fr := newTestManager(t)
	_ = m.Create(context.Background(), "a", "15.1-RELEASE")
	argv, err := m.JexecArgv(context.Background(), "a", []string{"uname", "-a"})
	if err != nil || strings.Join(argv, " ") != "jexec a uname -a" {
		t.Fatalf("got %v %v", argv, err)
	}
	notRunning(fr, "a")
	if _, err := m.JexecArgv(context.Background(), "a", []string{"ls"}); err == nil {
		t.Fatal("expected error for stopped jail")
	}
}

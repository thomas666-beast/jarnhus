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
	"github.com/thomas666-beast/jarnhus/internal/network"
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
		PFDir:    filepath.Join(root, "pf"),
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
	if err := m.Create(context.Background(), "a", "15.1-RELEASE", nil); err != nil {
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
	if err := m.Create(context.Background(), "a", "15.1-RELEASE", nil); err != nil {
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
	err := m.Create(context.Background(), "a", "14.5-RELEASE", nil)
	if err == nil || !strings.Contains(err.Error(), "release fetch") {
		t.Fatalf("expected hint to fetch, got %v", err)
	}
	if err := m.Create(context.Background(), "a", "15.1-RELEASE", nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Create(context.Background(), "a", "15.1-RELEASE", nil); err == nil {
		t.Fatal("duplicate create should fail")
	}
}

func TestStartAlreadyRunning(t *testing.T) {
	m, fr := newTestManager(t)
	_ = m.Create(context.Background(), "a", "15.1-RELEASE", nil)
	fr.Calls = nil
	if err := m.Start(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if called(fr, "jail -f") {
		t.Fatal("start should not call jail for a running jail")
	}
}

func TestStopWhenNotRunning(t *testing.T) {
	m, fr := newTestManager(t)
	_ = m.Create(context.Background(), "a", "15.1-RELEASE", nil)
	notRunning(fr, "a")
	fr.Calls = nil
	if err := m.Stop(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if called(fr, "jail -f") {
		t.Fatal("stop should not call jail for a stopped jail")
	}
}

func TestDestroy(t *testing.T) {
	m, fr := newTestManager(t)
	_ = m.Create(context.Background(), "a", "15.1-RELEASE", nil)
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
	_ = m.Create(context.Background(), "a", "15.1-RELEASE", nil)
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
	_ = m.Create(context.Background(), "a", "15.1-RELEASE", nil)
	argv, err := m.JexecArgv(context.Background(), "a", []string{"uname", "-a"})
	if err != nil || strings.Join(argv, " ") != "jexec a uname -a" {
		t.Fatalf("got %v %v", argv, err)
	}
	notRunning(fr, "a")
	if _, err := m.JexecArgv(context.Background(), "a", []string{"ls"}); err == nil {
		t.Fatal("expected error for stopped jail")
	}
}

func TestCreateSharedWithLoopback(t *testing.T) {
	m, fr := newTestManager(t)
	ctx := context.Background()
	cfg := &network.Config{Mode: network.Shared, Interface: "em0", IP: "10.0.0.10/24", LoopbackFirst: true}
	if err := m.Create(ctx, "a", "15.1-RELEASE", cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(m.ConfDir, "a.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `ip4.addr = "lo1|127.0.1.1/32", "em0|10.0.0.10/24";`) {
		t.Fatalf("unexpected conf:\n%s", data)
	}
	if !called(fr, "sysrc cloned_interfaces+=lo1") {
		t.Fatal("loopback was not persisted")
	}
	j, _ := m.Get("a")
	if j.Network.IP != "10.0.0.10/24" || j.Network.Loopback != "127.0.1.1" {
		t.Fatalf("bad state: %+v", j.Network)
	}

	dup := &network.Config{Mode: network.Shared, Interface: "em0", IP: "10.0.0.10/24"}
	if err := m.Create(ctx, "b", "15.1-RELEASE", dup); err == nil {
		t.Fatal("duplicate IP must be rejected")
	}
	if _, err := m.Get("b"); err == nil {
		t.Fatal("rejected jail must not be recorded")
	}

	next := &network.Config{Mode: network.Shared, Interface: "em0", IP: "10.0.0.11/24", LoopbackFirst: true}
	if err := m.Create(ctx, "c", "15.1-RELEASE", next); err != nil {
		t.Fatal(err)
	}
	if j, _ := m.Get("c"); j.Network.Loopback != "127.0.1.2" {
		t.Fatalf("expected next loopback, got %s", j.Network.Loopback)
	}
}

func TestCreateVnetNATPortsAndDestroy(t *testing.T) {
	m, fr := newTestManager(t)
	ctx := context.Background()
	cfg := &network.Config{
		Mode: network.Vnet, Bridge: "bridge0", Interface: "em0",
		IP: "10.10.0.10/24", Gateway: "10.10.0.1", NAT: true,
		Ports: []network.Port{{Host: 8000, Jail: 8000}},
	}
	if err := m.Create(ctx, "a", "15.1-RELEASE", cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(m.ConfDir, "a.conf"))
	if err != nil {
		t.Fatal(err)
	}
	pf := filepath.Join(m.PFDir, "a.conf")
	for _, want := range []string{
		"\tvnet;\n", `vnet.interface = "epair100b";`,
		`exec.poststart = "/sbin/pfctl -a jarnhus/a -f ` + pf + `";`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("conf missing %q:\n%s", want, data)
		}
	}
	rules, err := os.ReadFile(pf)
	if err != nil || !strings.Contains(string(rules), "rdr pass on em0") {
		t.Fatalf("pf rules not written: %v", err)
	}
	if !called(fr, "sysrc cloned_interfaces+=bridge0") {
		t.Fatal("bridge not persisted")
	}
	j, _ := m.Get("a")
	if j.Network.Epair != "epair100" || len(j.Network.Ports) != 1 {
		t.Fatalf("bad state: %+v", j.Network)
	}

	clash := &network.Config{
		Mode: network.Vnet, Bridge: "bridge0", Interface: "em0", IP: "10.10.0.11/24",
		Gateway: "10.10.0.1", NAT: true, Ports: []network.Port{{Host: 8000, Jail: 80}},
	}
	if err := m.Create(ctx, "b", "15.1-RELEASE", clash); err == nil || !strings.Contains(err.Error(), "8000") {
		t.Fatalf("port clash must be rejected, got %v", err)
	}
	if _, err := m.Get("b"); err == nil {
		t.Fatal("rejected jail must not be recorded")
	}
	clash.Ports = []network.Port{{Host: 8001, Jail: 80}}
	if err := m.Create(ctx, "b", "15.1-RELEASE", clash); err != nil {
		t.Fatal(err)
	}
	if j, _ := m.Get("b"); j.Network.Epair != "epair101" {
		t.Fatalf("expected next epair, got %s", j.Network.Epair)
	}

	notRunning(fr, "a")
	if err := m.Destroy(ctx, "a", func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if !called(fr, "rm -f "+pf) || !called(fr, "sh -c /sbin/pfctl -a jarnhus/a -F all") {
		t.Fatal("pf anchor and rules file not cleaned up on destroy")
	}
}

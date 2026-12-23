package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/executor"
)

func newServer(t *testing.T, body, sum string) *httptest.Server {
	mux := http.NewServeMux()
	p := "/releases/amd64/15.1-RELEASE/"
	mux.HandleFunc(p+"MANIFEST", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "base.txz %s 1 base \"Base\" on\n", sum)
	})
	mux.HandleFunc(p+"base.txz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, body)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func newManager(t *testing.T, url string) (*Manager, *executor.FakeRunner) {
	fr := &executor.FakeRunner{}
	return &Manager{
		Root: t.TempDir(), BaseURL: url, Arch: "amd64", HTTP: http.DefaultClient,
		Exec: &executor.Executor{Runner: fr},
	}, fr
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func TestParseManifest(t *testing.T) {
	in := "kernel.txz aaa 1 kernel \"K\" on\nbase.txz bbb 2 base \"B\" on\n"
	got, err := ParseManifest(strings.NewReader(in), "base.txz")
	if err != nil || got != "bbb" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := ParseManifest(strings.NewReader(in), "missing.txz"); err == nil {
		t.Fatal("expected error")
	}
}

func TestValidVersion(t *testing.T) {
	for _, v := range []string{"15.1-RELEASE", "14.5-RELEASE", "15.2-RC1"} {
		if !ValidVersion(v) {
			t.Errorf("%s should be valid", v)
		}
	}
	for _, v := range []string{"", "../etc", "15.1", "15.1-RELEASE/x"} {
		if ValidVersion(v) {
			t.Errorf("%q should be invalid", v)
		}
	}
}

func TestFetchSuccess(t *testing.T) {
	s := newServer(t, "payload", sum("payload"))
	m, fr := newManager(t, s.URL)
	if err := m.Fetch(context.Background(), "15.1-RELEASE"); err != nil {
		t.Fatal(err)
	}
	if len(fr.Calls) != 1 || fr.Calls[0].Argv[0] != "tar" {
		t.Fatalf("expected one tar call, got %+v", fr.Calls)
	}
	if !m.Cached("15.1-RELEASE") {
		t.Fatal("release not cached")
	}
	if err := m.Fetch(context.Background(), "15.1-RELEASE"); err != nil || len(fr.Calls) != 1 {
		t.Fatal("second fetch should be a no-op")
	}
}

func TestFetchChecksumMismatch(t *testing.T) {
	s := newServer(t, "payload", sum("different"))
	m, fr := newManager(t, s.URL)
	if err := m.Fetch(context.Background(), "15.1-RELEASE"); err == nil {
		t.Fatal("expected checksum error")
	}
	if len(fr.Calls) != 0 || m.Cached("15.1-RELEASE") {
		t.Fatal("must not extract or cache on mismatch")
	}
}

func TestPruneKeepsInUse(t *testing.T) {
	s := newServer(t, "payload", sum("payload"))
	m, _ := newManager(t, s.URL)
	if err := m.Fetch(context.Background(), "15.1-RELEASE"); err != nil {
		t.Fatal(err)
	}
	removed, err := m.Prune(map[string]bool{"15.1-RELEASE": true}, func(Info) bool { return true })
	if err != nil || len(removed) != 0 {
		t.Fatalf("in-use release removed: %v %v", removed, err)
	}
	removed, _ = m.Prune(nil, func(Info) bool { return true })
	if len(removed) != 1 || m.Cached("15.1-RELEASE") {
		t.Fatal("unused release not pruned")
	}
}

package state

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func newStore(t *testing.T) (*Store, string) {
	p := filepath.Join(t.TempDir(), "state.json")
	return Open(p), p
}

func TestRoundTrip(t *testing.T) {
	s, _ := newStore(t)
	err := s.Update(func(st *State) error {
		st.Jails["a"] = &Jail{
			Name: "a", Release: "15.0-RELEASE", Created: time.Now().UTC(),
			AppliedSteps: map[string]string{"step1": "abc"},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.View(func(st *State) error {
		j := st.Jails["a"]
		if j == nil || j.AppliedSteps["step1"] != "abc" {
			t.Fatalf("lost data: %+v", j)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestErrorInCallbackDoesNotSave(t *testing.T) {
	s, p := newStore(t)
	_ = s.Update(func(st *State) error {
		st.Jails["x"] = &Jail{Name: "x"}
		return os.ErrInvalid
	})
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("state file written despite callback error")
	}
}

func TestRejectsNewerSchema(t *testing.T) {
	s, p := newStore(t)
	if err := os.WriteFile(p, []byte(`{"schema_version":999,"jails":{}}`), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := s.View(func(*State) error { return nil }); err == nil {
		t.Fatal("expected schema version error")
	}
}

func TestConcurrentUpdatesAreSerialized(t *testing.T) {
	s, _ := newStore(t)
	const n = 20
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := string(rune('a' + i))
			if err := s.Update(func(st *State) error {
				st.Jails[name] = &Jail{Name: name}
				return nil
			}); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	_ = s.View(func(st *State) error {
		if len(st.Jails) != n {
			t.Fatalf("lost updates: got %d jails, want %d", len(st.Jails), n)
		}
		return nil
	})
}

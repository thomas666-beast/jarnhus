package jail

import (
	"os"
	"strings"
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/jailconf"
)

func TestSetParams(t *testing.T) {
	dir := t.TempDir()
	path, err := jailconf.Write(dir, jailconf.Spec{Name: "db", Path: "/jails/db"})
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{ConfDir: dir, Exec: &executor.Executor{}}
	lines := []string{`allow.sysvipc = "1";`}
	if ok, err := m.ParamsCurrent("db", lines); err != nil || ok {
		t.Fatalf("params must be missing at first: %v %v", ok, err)
	}
	for i := 0; i < 2; i++ {
		if err := m.SetParams("db", lines); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	if strings.Count(text, lines[0]) != 1 || !strings.HasSuffix(text, "}\n") {
		t.Fatalf("unexpected jail.conf:\n%s", text)
	}
	if ok, err := m.ParamsCurrent("db", lines); err != nil || !ok {
		t.Fatalf("params must be present: %v %v", ok, err)
	}
}

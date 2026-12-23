package jailconf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderDefaults(t *testing.T) {
	out, err := Render(Spec{Name: "web", Path: "/usr/local/jails/web"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"web {", `path = "/usr/local/jails/web";`, "persist;", "mount.devfs;",
		"ip4 = disable;", `exec.stop = "/bin/sh /etc/rc.shutdown jail";`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestRenderNetReplacesDefault(t *testing.T) {
	out, err := Render(Spec{Name: "web", Path: "/j/web",
		Net: []string{"vnet", `vnet.interface = "epair0b"`}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "ip4 = disable") || !strings.Contains(out, "\tvnet;\n") {
		t.Fatalf("unexpected config:\n%s", out)
	}
}

func TestRenderRejectsBadInput(t *testing.T) {
	for _, n := range []string{"", "Web", "a.b", "../x", "1abc"} {
		if _, err := Render(Spec{Name: n, Path: "/j/x"}); err == nil {
			t.Errorf("name %q should be rejected", n)
		}
	}
	for _, p := range []string{"rel/path", `/j/"x`, "/j/x;y"} {
		if _, err := Render(Spec{Name: "ok", Path: p}); err == nil {
			t.Errorf("path %q should be rejected", p)
		}
	}
}

func TestWriteAndRemove(t *testing.T) {
	dir := t.TempDir()
	p, err := Write(dir, Spec{Name: "web", Path: "/j/web"})
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(dir, "web.conf") {
		t.Fatalf("unexpected path %s", p)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	if err := Remove(dir, "web"); err != nil {
		t.Fatal(err)
	}
	if err := Remove(dir, "web"); err != nil {
		t.Fatal("removing a missing conf should not fail")
	}
}

func TestRenderHooks(t *testing.T) {
	out, err := Render(Spec{
		Name: "web", Path: "/j/web",
		Net:      []string{"vnet"},
		PreStart: []string{"a", "b"},
		Start:    []string{"x"},
		PostStop: []string{"z"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"exec.prestart = \"a\";\n\texec.prestart += \"b\";",
		"exec.start = \"x\";\n\texec.start += \"/bin/sh /etc/rc\";",
		"exec.poststop = \"z\";",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if _, err := Render(Spec{Name: "web", Path: "/j/web", PreStart: []string{"echo $x"}}); err == nil {
		t.Fatal("$ must be rejected (jail.conf would expand it)")
	}
}

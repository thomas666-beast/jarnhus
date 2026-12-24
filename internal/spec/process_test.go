package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRCScript(t *testing.T) {
	p := Process{
		Name: "my-app", Workdir: "/opt/app",
		Command: []string{"/opt/app/venv/bin/python", "/opt/app/server.py"},
		Env:     map[string]string{"B": "2", "A": "it's"},
	}
	s := p.RCScript()
	for _, want := range []string{
		`rcvar="my_app_enable"`,
		`: ${my_app_enable:="NO"}`,
		`cd '/opt/app' || return 1`,
		`command_args="-f -r -P ${pidfile} -o ${logfile} -- /usr/bin/env 'A=it'\''s' 'B=2' '/opt/app/venv/bin/python' '/opt/app/server.py'"`,
		`run_rc_command "$1"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("script is missing %q:\n%s", want, s)
		}
	}
}

func TestProcessInSpec(t *testing.T) {
	f, err := Parse(strings.NewReader(doc(`  app:
    release: 15.1-RELEASE
    files:
      - { src: ./app, dest: /opt/app, notify: myapp }
    process:
      name: myapp
      command: ["/opt/app/venv/bin/python", "/opt/app/server.py"]
`)))
	if err != nil {
		t.Fatal(err)
	}
	j := f.Jails["app"]
	if got := j.AllServices(); len(got) != 1 || got[0] != "myapp" {
		t.Fatalf("services: %v", got)
	}
	files := j.AllFiles()
	if len(files) != 2 || files[1].Dest != "/usr/local/etc/rc.d/myapp" || files[1].Content == "" || files[1].Notify != "myapp" {
		t.Fatalf("files: %+v", files)
	}
}

func TestProcessRejectsBadInput(t *testing.T) {
	bad := map[string]string{
		"relative command": "process:\n      name: x\n      command: [python]",
		"unsafe argument":  "process:\n      name: x\n      command: [/bin/x, '$HOME']",
		"bad notify":       "files:\n      - {src: a, dest: /a, notify: nope}",
		"generated file":   "files:\n      - {src: a, dest: /usr/local/etc/rc.d/x}\n    process:\n      name: x\n      command: [/bin/x]",
	}
	for name, body := range bad {
		d := doc("  app:\n    release: 15.1-RELEASE\n    " + body + "\n")
		if _, err := Parse(strings.NewReader(d)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestExpandDirs(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "__pycache__"), 0o755)
	os.WriteFile(filepath.Join(dir, "x.py"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "run.sh"), []byte("x"), 0o755)
	os.WriteFile(filepath.Join(dir, "__pycache__", "z.pyc"), []byte("x"), 0o644)
	f := &File{Version: 1, Jails: map[string]Jail{"app": {Files: []Copy{{Src: dir, Dest: "/opt/app", Notify: "myapp"}}}}}
	if err := f.ExpandDirs(); err != nil {
		t.Fatal(err)
	}
	got := f.Jails["app"].Files
	if len(got) != 2 || got[0].Dest != "/opt/app/run.sh" || got[0].Mode != "0755" ||
		got[1].Dest != "/opt/app/x.py" || got[1].Mode != "0644" || got[1].Notify != "myapp" {
		t.Fatalf("got %+v", got)
	}
}

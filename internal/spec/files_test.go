package spec

import (
	"strings"
	"testing"
)

const filesSpec = `version: 1
jails:
  web:
    release: 15.1-RELEASE
    files:
      - src: ./scripts/hello.sh
        dest: /root/hello.sh
        mode: "0755"
    run:
      - name: hello
        command: ["/root/hello.sh"]
`

func TestParseFilesAndRun(t *testing.T) {
	f, err := Parse(strings.NewReader(filesSpec))
	if err != nil {
		t.Fatal(err)
	}
	j := f.Jails["web"]
	if len(j.Files) != 1 || len(j.Run) != 1 || !j.Run[0].Once() {
		t.Fatalf("got %+v", j)
	}
	if m, err := j.Files[0].FileMode(); err != nil || m != 0o755 {
		t.Fatalf("mode %v %v", m, err)
	}
	f.ResolveSources("/srv/app")
	if got := f.Jails["web"].Files[0].Src; got != "/srv/app/scripts/hello.sh" {
		t.Fatalf("src = %q", got)
	}
}

func TestParseRejectsBadFilesAndRun(t *testing.T) {
	bad := map[string]string{
		"relative dest": "files:\n      - {src: a, dest: root/a}",
		"dotdot dest":   "files:\n      - {src: a, dest: /root/../etc/a}",
		"bad mode":      "files:\n      - {src: a, dest: /root/a, mode: \"9\"}",
		"no src":        "files:\n      - {dest: /root/a}",
		"duplicate":     "files:\n      - {src: a, dest: /root/a}\n      - {src: b, dest: /root/a}",
		"empty command": "run:\n      - {name: x, command: []}",
		"bad when":      "run:\n      - {name: x, command: [ls], when: never}",
	}
	for name, body := range bad {
		doc := "version: 1\njails:\n  web:\n    release: 15.1-RELEASE\n    " + body + "\n"
		if _, err := Parse(strings.NewReader(doc)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestStepHashChangesWithCommand(t *testing.T) {
	a := Step{Name: "x", Command: []string{"a", "b"}}
	b := Step{Name: "x", Command: []string{"a", "c"}}
	if a.Hash() == b.Hash() || a.Key() != "run:x" {
		t.Fatal("hash or key wrong")
	}
}

package spec

import (
	"strings"
	"testing"
)

func TestParams(t *testing.T) {
	f, err := Parse(strings.NewReader(doc("  db:\n    release: 15.1-RELEASE\n    params:\n      allow.sysvipc: 1\n      children.max: 0\n")))
	if err != nil {
		t.Fatal(err)
	}
	got := f.Jails["db"].ParamLines()
	if len(got) != 2 || got[0] != `allow.sysvipc = "1";` || got[1] != `children.max = "0";` {
		t.Fatalf("got %v", got)
	}
}

func TestParamsRejectsManagedAndInvalid(t *testing.T) {
	for _, body := range []string{"path: /x", "exec.start: ls", "vnet: 1", "Bad.Key: 1", "allow.x: 'a b'"} {
		d := doc("  db:\n    release: 15.1-RELEASE\n    params:\n      " + body + "\n")
		if _, err := Parse(strings.NewReader(d)); err == nil {
			t.Errorf("%q: expected an error", body)
		}
	}
}

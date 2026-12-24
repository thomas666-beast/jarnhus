package spec

import (
	"strings"
	"testing"
)

func doc(jails string) string {
	return "version: 1\njails:\n" + jails
}

func TestOrderFollowsDependsOn(t *testing.T) {
	f, err := Parse(strings.NewReader(doc(`  web:
    release: 15.1-RELEASE
    depends_on: [app]
  app:
    release: 15.1-RELEASE
    depends_on: [db]
  db:
    release: 15.1-RELEASE
`)))
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Order()
	if err != nil || strings.Join(got, ",") != "db,app,web" {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestOrderWithoutDependsOnIsAlphabetical(t *testing.T) {
	f, err := Parse(strings.NewReader(doc("  b:\n    release: 15.1-RELEASE\n  a:\n    release: 15.1-RELEASE\n")))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := f.Order(); strings.Join(got, ",") != "a,b" {
		t.Fatalf("got %v", got)
	}
}

func TestDependsOnErrors(t *testing.T) {
	cases := map[string]string{
		"unknown": "  a:\n    release: 15.1-RELEASE\n    depends_on: [nope]\n",
		"self":    "  a:\n    release: 15.1-RELEASE\n    depends_on: [a]\n",
		"cycle": "  a:\n    release: 15.1-RELEASE\n    depends_on: [b]\n" +
			"  b:\n    release: 15.1-RELEASE\n    depends_on: [a]\n",
	}
	for name, jails := range cases {
		if _, err := Parse(strings.NewReader(doc(jails))); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

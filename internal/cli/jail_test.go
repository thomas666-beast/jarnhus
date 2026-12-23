package cli

import (
	"reflect"
	"testing"
)

func TestCommandAfterName(t *testing.T) {
	cases := []struct {
		in   []string
		want []string
	}{
		{[]string{"a", "--", "uname", "-a"}, []string{"uname", "-a"}},
		{[]string{"a", "uname", "-a"}, []string{"uname", "-a"}},
		{[]string{"a", "--"}, []string{}},
		{[]string{"a", "--", "--", "x"}, []string{"--", "x"}},
	}
	for _, c := range cases {
		got := commandAfterName(c.in)
		if len(got) == 0 && len(c.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("commandAfterName(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

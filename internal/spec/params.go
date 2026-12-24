package spec

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	paramKeyRe       = regexp.MustCompile(`^[a-z][a-z0-9_.]*$`)
	paramValRe       = regexp.MustCompile(`^[A-Za-z0-9_./:@+-]*$`)
	reservedParams   = map[string]bool{"name": true, "path": true, "persist": true, "vnet": true, "interface": true, "jid": true, "ip4": true, "ip6": true}
	reservedPrefixes = []string{"exec.", "mount.", "ip4.", "ip6.", "vnet.", "host."}
)

func reservedParam(key string) bool {
	if reservedParams[key] {
		return true
	}
	for _, p := range reservedPrefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func checkParams(add func(string, ...any), jail string, params map[string]string) {
	for _, k := range sortedKeys(params) {
		switch {
		case !paramKeyRe.MatchString(k):
			add("jail %q: params: invalid parameter name %q", jail, k)
		case reservedParam(k):
			add("jail %q: params: %q is managed by jarnhus and cannot be set", jail, k)
		}
		if !paramValRe.MatchString(params[k]) {
			add("jail %q: params: invalid value %q for %s", jail, params[k], k)
		}
	}
}

// ParamLines returns the jail.conf lines for the jail's params, sorted by name.
func (j Jail) ParamLines() []string {
	var lines []string
	for _, k := range sortedKeys(j.Params) {
		lines = append(lines, fmt.Sprintf("%s = %q;", k, j.Params[k]))
	}
	return lines
}

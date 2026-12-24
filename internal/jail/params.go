package jail

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ParamsCurrent reports whether the jail's jail.conf already has every line.
func (m *Manager) ParamsCurrent(name string, lines []string) (bool, error) {
	data, err := os.ReadFile(m.confPath(name))
	if err != nil {
		return false, err
	}
	for _, l := range lines {
		if !strings.Contains(string(data), l) {
			return false, nil
		}
	}
	return true, nil
}

// SetParams adds parameter lines such as `allow.sysvipc = "1";` to the jail's
// jail.conf, before its closing brace. Lines already present are skipped.
func (m *Manager) SetParams(name string, lines []string) error {
	if len(lines) == 0 {
		return nil
	}
	if m.Exec.DryRun {
		for _, l := range lines {
			fmt.Fprintf(m.Out, "dry-run jail.conf %s: %s\n", name, l)
		}
		return nil
	}
	path := m.confPath(name)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(data)
	end := strings.LastIndex(text, "}")
	if end < 0 {
		return fmt.Errorf("%s has no closing brace", path)
	}
	var add strings.Builder
	for _, l := range lines {
		if !strings.Contains(text, l) {
			add.WriteString("\t" + l + "\n")
		}
	}
	if add.Len() == 0 {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".jarnhus-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(text[:end] + add.String() + text[end:]); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

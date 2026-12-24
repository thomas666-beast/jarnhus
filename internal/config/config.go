package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

const SystemPath = "/usr/local/etc/jarnhus/config.yaml"

// Sample is written by "jarnhus config init". Every value is commented out, so
// the file changes nothing until you edit it.
const Sample = `# Járnhús configuration. Flags and environment variables override these values.
# "~" means the home directory of the user who ran jarnhus (also under sudo).

# state_dir: /var/db/jarnhus
# log_dir: /var/log/jarnhus
# pool: zroot/jails
# jails_dir: /usr/local/jails
# conf_dir: /etc/jail.conf.d
# spec: jarnhus.yaml

# Defaults for "jarnhus create" network flags.
# network:
#   bridge: bridge0
#   interface: vtnet0
#   gateway: 10.10.0.1
#   nat: true
`

type Network struct {
	Bridge    string `yaml:"bridge"`
	Interface string `yaml:"interface"`
	Gateway   string `yaml:"gateway"`
	NAT       *bool  `yaml:"nat"`
}

type File struct {
	StateDir string  `yaml:"state_dir"`
	LogDir   string  `yaml:"log_dir"`
	Pool     string  `yaml:"pool"`
	JailsDir string  `yaml:"jails_dir"`
	ConfDir  string  `yaml:"conf_dir"`
	Spec     string  `yaml:"spec"`
	Network  Network `yaml:"network"`
}

// HomeDir returns the invoking user's home, even when running under sudo or doas.
func HomeDir() string {
	if os.Geteuid() == 0 {
		for _, env := range []string{"SUDO_USER", "DOAS_USER"} {
			if name := os.Getenv(env); name != "" {
				if u, err := user.Lookup(name); err == nil {
					return u.HomeDir
				}
			}
		}
	}
	h, _ := os.UserHomeDir()
	return h
}

// Expand replaces a leading "~" or "~/" with home.
func Expand(p, home string) string {
	switch {
	case p == "~":
		return home
	case strings.HasPrefix(p, "~/"):
		return filepath.Join(home, p[2:])
	}
	return p
}

// Candidates lists the config files searched when none is given explicitly.
func Candidates(home string) []string {
	c := []string{SystemPath}
	if home != "" {
		c = append(c, filepath.Join(home, ".config", "jarnhus", "config.yaml"))
	}
	return c
}

// Parse reads a config document and rejects unknown keys. An empty file is valid.
func Parse(r io.Reader) (File, error) {
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	var f File
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return File{}, err
	}
	return f, nil
}

func (f *File) expand(home string) {
	for _, p := range []*string{&f.StateDir, &f.LogDir, &f.JailsDir, &f.ConfDir, &f.Spec} {
		*p = Expand(*p, home)
	}
}

func readFile(path string) (File, error) {
	fh, err := os.Open(path)
	if err != nil {
		return File{}, err
	}
	defer fh.Close()
	return Parse(fh)
}

// Load returns the config and the path it came from. An explicit path must
// exist; otherwise the first existing candidate is used, and having no file
// at all is not an error.
func Load(explicit string) (File, string, error) {
	home := HomeDir()
	paths := Candidates(home)
	if explicit != "" {
		paths = []string{Expand(explicit, home)}
	}
	for _, p := range paths {
		f, err := readFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			if explicit != "" {
				return File{}, "", fmt.Errorf("config file %s does not exist", p)
			}
			continue
		}
		if err != nil {
			return File{}, "", fmt.Errorf("%s: %w", p, err)
		}
		f.expand(home)
		return f, p, nil
	}
	return File{}, "", nil
}

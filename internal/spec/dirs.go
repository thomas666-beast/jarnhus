package spec

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ExpandDirs replaces every files entry whose src is a directory with one
// entry per regular file inside it. Modes are 0755 for executable files and
// 0644 for the rest; notify is passed on to each file.
func (f *File) ExpandDirs() error {
	for name, j := range f.Jails {
		var out []Copy
		for _, c := range j.Files {
			info, err := os.Stat(c.Src)
			if err != nil || !info.IsDir() {
				out = append(out, c)
				continue
			}
			err = filepath.WalkDir(c.Src, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() {
					if d.Name() == ".git" || d.Name() == "__pycache__" {
						return filepath.SkipDir
					}
					return nil
				}
				if !d.Type().IsRegular() || strings.HasSuffix(d.Name(), ".pyc") {
					return nil
				}
				rel, err := filepath.Rel(c.Src, p)
				if err != nil {
					return err
				}
				fi, err := d.Info()
				if err != nil {
					return err
				}
				mode := "0644"
				if fi.Mode().Perm()&0o111 != 0 {
					mode = "0755"
				}
				out = append(out, Copy{Src: p, Dest: path.Join(c.Dest, filepath.ToSlash(rel)), Mode: mode, Notify: c.Notify})
				return nil
			})
			if err != nil {
				return fmt.Errorf("jail %q: files: %w", name, err)
			}
		}
		seen := map[string]bool{}
		for _, c := range out {
			if seen[c.Dest] {
				return fmt.Errorf("jail %q: files: dest %q is listed twice", name, c.Dest)
			}
			seen[c.Dest] = true
		}
		j.Files = out
		f.Jails[name] = j
	}
	return nil
}

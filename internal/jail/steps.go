package jail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/spec"
	"github.com/thomas666-beast/jarnhus/internal/state"
)

func hashFile(path string) (string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// sourceHash hashes what a copy would write: inline content or the source file.
func sourceHash(c spec.Copy) (string, error) {
	if c.Content != "" {
		sum := sha256.Sum256([]byte(c.Content))
		return hex.EncodeToString(sum[:]), nil
	}
	return hashFile(c.Src)
}

// resolveInRoot maps an absolute jail path to a host path and refuses paths
// that would leave the jail root through a symlink.
func resolveInRoot(root, dest string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	target := filepath.Join(realRoot, filepath.Clean(dest))
	anc := filepath.Dir(target)
	for {
		if _, err := os.Lstat(anc); err == nil {
			break
		}
		parent := filepath.Dir(anc)
		if parent == anc {
			break
		}
		anc = parent
	}
	realAnc, err := filepath.EvalSymlinks(anc)
	if err != nil {
		return "", err
	}
	if realAnc != realRoot && !strings.HasPrefix(realAnc, realRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("%s resolves outside the jail root", dest)
	}
	return target, nil
}

// FileCurrent reports whether the jail's copy of c.Dest already matches the
// source content and mode.
func (m *Manager) FileCurrent(name string, c spec.Copy) (bool, error) {
	mode, err := c.FileMode()
	if err != nil {
		return false, err
	}
	dst, err := resolveInRoot(m.Storage.Path(name), c.Dest)
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != mode {
		return false, nil
	}
	want, err := sourceHash(c)
	if err != nil {
		return false, err
	}
	have, err := hashFile(dst)
	if err != nil {
		return false, err
	}
	return want == have, nil
}

// CopyFiles writes each file into the jail root. It works on a stopped jail.
func (m *Manager) CopyFiles(ctx context.Context, name string, files []spec.Copy) error {
	for _, c := range files {
		label := c.Src
		if c.Content != "" {
			label = "(generated)"
		}
		if m.Exec.DryRun {
			fmt.Fprintf(m.Out, "dry-run copy %s -> %s:%s\n", label, name, c.Dest)
			continue
		}
		if err := m.copyFile(name, c); err != nil {
			return fmt.Errorf("copy %s to %s: %w", label, c.Dest, err)
		}
		fmt.Fprintf(m.Out, "copied %s -> %s:%s\n", label, name, c.Dest)
	}
	return nil
}

func (m *Manager) copyFile(name string, c spec.Copy) error {
	mode, err := c.FileMode()
	if err != nil {
		return err
	}
	dst, err := resolveInRoot(m.Storage.Path(name), c.Dest)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	var in io.Reader = strings.NewReader(c.Content)
	if c.Content == "" {
		fh, err := os.Open(c.Src)
		if err != nil {
			return err
		}
		defer fh.Close()
		in = fh
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".jarnhus-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chown(tmpName, 0, 0); err != nil {
		return err
	}
	return os.Rename(tmpName, dst)
}

// RunSteps runs each command inside the running jail and records finished
// "once" steps in state. Step IDs start with "run-", which the CLI streams
// to the terminal while the command runs.
func (m *Manager) RunSteps(ctx context.Context, name string, steps []spec.Step) error {
	for _, s := range steps {
		if m.Exec.DryRun {
			fmt.Fprintf(m.Out, "dry-run run %q in %s: %s\n", s.Name, name, strings.Join(s.Command, " "))
			continue
		}
		argv, err := m.JexecArgv(ctx, name, s.Command)
		if err != nil {
			return err
		}
		fmt.Fprintf(m.Out, "running %s in %s\n", s.Name, name)
		op := executor.Operation{
			ID: "run-" + name + "-" + s.Name, Kind: executor.KindCmdRun, Origin: "jail", Argv: argv,
		}
		res, err := m.Exec.Capture(ctx, op)
		if err != nil {
			return fmt.Errorf("step %q: %w", s.Name, err)
		}
		if res.ExitCode != 0 {
			return fmt.Errorf("step %q: %w", s.Name, &executor.FailedError{Op: op, Result: res})
		}
		if !s.Once() {
			continue
		}
		if err := m.State.Update(func(st *state.State) error {
			j, ok := st.Jails[name]
			if !ok {
				return fmt.Errorf("jail %q not found", name)
			}
			if j.AppliedSteps == nil {
				j.AppliedSteps = map[string]string{}
			}
			j.AppliedSteps[s.Key()] = s.Hash()
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

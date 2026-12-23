package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/thomas666-beast/jarnhus/internal/executor"
)

type Type string

const (
	ZFS Type = "zfs"
	Dir Type = "dir"
)

var ErrNoSnapshots = errors.New("snapshots require ZFS storage")

type Manager struct {
	Exec     *executor.Executor
	Type     Type
	Dataset  string // parent dataset, e.g. zroot/jails
	JailsDir string // where jail roots are mounted, e.g. /usr/local/jails
}

func (m *Manager) Path(name string) string       { return filepath.Join(m.JailsDir, name) }
func (m *Manager) DatasetFor(name string) string { return m.Dataset + "/" + name }

func (m *Manager) run(ctx context.Context, id string, argv ...string) error {
	return m.Exec.Do(ctx, executor.Operation{
		ID: id, Kind: executor.KindCmdRun, Origin: "storage", Argv: argv,
	})
}

// Detect picks ZFS when the pool of m.Dataset exists, otherwise plain directories.
func (m *Manager) Detect(ctx context.Context) Type {
	pool := strings.SplitN(m.Dataset, "/", 2)[0]
	res, err := m.Exec.Capture(ctx, executor.Operation{
		ID: "storage-detect", Kind: executor.KindCmdRun, Origin: "storage", ReadOnly: true,
		Argv: []string{"zpool", "list", "-H", "-o", "name", pool},
	})
	if err != nil || res.ExitCode != 0 {
		m.Type = Dir
	} else {
		m.Type = ZFS
	}
	return m.Type
}

func (m *Manager) Create(ctx context.Context, name string) error {
	id := "storage-create-" + name
	if m.Type == ZFS {
		return m.run(ctx, id, "zfs", "create", "-p", "-o", "mountpoint="+m.Path(name), m.DatasetFor(name))
	}
	return m.run(ctx, id, "mkdir", "-p", m.Path(name))
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Populate copies an extracted release into the jail root, preserving
// permissions, flags and hard links.
func (m *Manager) Populate(ctx context.Context, releaseDir, name string) error {
	script := fmt.Sprintf("set -o pipefail; tar -C %s -cf - . | tar -C %s -xpf -",
		shQuote(releaseDir), shQuote(m.Path(name)))
	return m.run(ctx, "storage-populate-"+name, "sh", "-c", script)
}

func (m *Manager) Snapshot(ctx context.Context, name, tag string) error {
	if m.Type != ZFS {
		return ErrNoSnapshots
	}
	return m.run(ctx, "storage-snapshot-"+name, "zfs", "snapshot", m.DatasetFor(name)+"@"+tag)
}

func (m *Manager) Destroy(ctx context.Context, name string) error {
	if m.Type == ZFS {
		return m.run(ctx, "storage-destroy-"+name, "zfs", "destroy", "-r", m.DatasetFor(name))
	}
	if err := m.run(ctx, "storage-unflag-"+name, "chflags", "-R", "noschg", m.Path(name)); err != nil {
		return err
	}
	return m.run(ctx, "storage-destroy-"+name, "rm", "-rf", m.Path(name))
}

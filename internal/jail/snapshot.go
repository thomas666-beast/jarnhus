package jail

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/storage"
)

// ErrNoSnapshots means the jail is not on ZFS, so it cannot be snapshotted.
var ErrNoSnapshots = errors.New("jail does not use ZFS storage")

var (
	now     = time.Now
	labelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
)

type Snapshot struct {
	Name    string // short name, without the dataset prefix
	Created time.Time
}

func (m *Manager) zfsOp(id string, readOnly bool, argv ...string) executor.Operation {
	return executor.Operation{
		ID: id, Kind: executor.KindCmdRun, Origin: "snapshot", ReadOnly: readOnly, Argv: argv,
	}
}

func (m *Manager) zfsDataset(name string) (string, error) {
	j, err := m.Get(name)
	if err != nil {
		return "", err
	}
	if j.Storage != string(storage.ZFS) || j.Dataset == "" {
		return "", fmt.Errorf("jail %q: %w; snapshots need ZFS", name, ErrNoSnapshots)
	}
	return j.Dataset, nil
}

// Snapshot takes a snapshot named <label>-<UTC timestamp> and returns its short name.
func (m *Manager) Snapshot(ctx context.Context, name, label string) (string, error) {
	if !labelRe.MatchString(label) {
		return "", fmt.Errorf("invalid snapshot label %q (letters, digits, '_', '-', '.')", label)
	}
	ds, err := m.zfsDataset(name)
	if err != nil {
		return "", err
	}
	snap := label + "-" + now().UTC().Format("20060102T150405Z")
	err = m.Exec.Do(ctx, m.zfsOp("zfs-snapshot-"+name, false, "zfs", "snapshot", ds+"@"+snap))
	return snap, err
}

// Snapshots lists the jail's own snapshots, oldest first.
func (m *Manager) Snapshots(ctx context.Context, name string) ([]Snapshot, error) {
	ds, err := m.zfsDataset(name)
	if err != nil {
		return nil, err
	}
	res, err := m.Exec.Capture(ctx, m.zfsOp("zfs-list-"+name, true,
		"zfs", "list", "-H", "-p", "-t", "snapshot", "-d", "1", "-o", "name,creation", "-s", "creation", ds))
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("zfs list failed: %s", strings.TrimSpace(res.Stderr))
	}
	var out []Snapshot
	for _, line := range strings.Split(strings.TrimSpace(res.Stdout), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 2 || !strings.HasPrefix(f[0], ds+"@") {
			continue
		}
		sec, err := strconv.ParseInt(strings.TrimSpace(f[1]), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("unexpected zfs output %q", line)
		}
		out = append(out, Snapshot{Name: strings.TrimPrefix(f[0], ds+"@"), Created: time.Unix(sec, 0).UTC()})
	}
	return out, nil
}

// Rollback restores the jail's dataset to snap. The jail must be stopped.
// confirm receives the newer snapshots that rollback will destroy.
func (m *Manager) Rollback(ctx context.Context, name, snap string, confirm func(newer []string) bool) error {
	ds, err := m.zfsDataset(name)
	if err != nil {
		return err
	}
	up, err := m.Running(ctx, name)
	if err != nil {
		return err
	}
	if up {
		return fmt.Errorf("jail %q is running; stop it first: jarnhus stop %s", name, name)
	}
	snaps, err := m.Snapshots(ctx, name)
	if err != nil {
		return err
	}
	idx := -1
	for i, s := range snaps {
		if s.Name == snap {
			idx = i
		}
	}
	if idx < 0 {
		return fmt.Errorf("snapshot %q not found for jail %q; list them with: jarnhus snapshots %s", snap, name, name)
	}
	var newer []string
	for _, s := range snaps[idx+1:] {
		newer = append(newer, s.Name)
	}
	if !confirm(newer) {
		return ErrAborted
	}
	return m.Exec.Do(ctx, m.zfsOp("zfs-rollback-"+name, false, "zfs", "rollback", "-r", ds+"@"+snap))
}

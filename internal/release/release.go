package release

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/thomas666-beast/jarnhus/internal/executor"
)

var versionRe = regexp.MustCompile(`^\d+\.\d+-(RELEASE|RC\d+|BETA\d+)$`)

type Manager struct {
	Root        string
	BaseURL     string
	Arch        string
	HTTP        *http.Client
	Exec        *executor.Executor
	NewProgress func(label string, total int64) io.WriteCloser
}

type Meta struct {
	Version string    `json:"version"`
	SHA256  string    `json:"sha256"`
	Fetched time.Time `json:"fetched"`
}

type Info struct {
	Version string
	Bytes   int64
	Fetched time.Time
}

func ValidVersion(v string) bool { return versionRe.MatchString(v) }

func ParseManifest(r io.Reader, file string) (string, error) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == file {
			return f[1], nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("%s not found in MANIFEST", file)
}

func (m *Manager) dir(v string) string  { return filepath.Join(m.Root, v) }
func (m *Manager) meta(v string) string { return filepath.Join(m.Root, v+".json") }

func (m *Manager) Cached(v string) bool {
	_, err := os.Stat(m.meta(v))
	return err == nil
}

func (m *Manager) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp, nil
}

func (m *Manager) Fetch(ctx context.Context, version string) error {
	if !ValidVersion(version) {
		return fmt.Errorf("invalid release %q (expected e.g. 15.1-RELEASE)", version)
	}
	if m.Cached(version) {
		return nil
	}
	if err := os.MkdirAll(m.Root, 0o755); err != nil {
		return err
	}

	tmp, err := os.MkdirTemp(m.Root, ".fetch-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	archive := filepath.Join(tmp, "base.txz")
	root := filepath.Join(tmp, "root")

	extract := executor.Operation{
		ID: "release-extract-" + version, Kind: executor.KindCmdRun, Origin: "release",
		Argv: []string{"tar", "-xpf", archive, "-C", root},
	}
	if m.Exec.DryRun {
		return m.Exec.Do(ctx, extract)
	}

	base := fmt.Sprintf("%s/releases/%s/%s", m.BaseURL, m.Arch, version)

	resp, err := m.get(ctx, base+"/MANIFEST")
	if err != nil {
		return err
	}
	want, err := ParseManifest(resp.Body, "base.txz")
	resp.Body.Close()
	if err != nil {
		return err
	}

	resp, err = m.get(ctx, base+"/base.txz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	out, err := os.Create(archive)
	if err != nil {
		return err
	}
	h := sha256.New()

	var w io.Writer = io.MultiWriter(out, h)
	var pb io.WriteCloser
	if m.NewProgress != nil {
		pb = m.NewProgress("base.txz", resp.ContentLength)
		w = io.MultiWriter(out, h, pb)
	}
	_, err = io.Copy(w, resp.Body)
	if pb != nil {
		pb.Close()
	}
	if err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}

	got := hex.EncodeToString(h.Sum(nil))
	if got != want {
		return fmt.Errorf("checksum mismatch for %s base.txz: got %s, want %s", version, got, want)
	}

	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if err := m.Exec.Do(ctx, extract); err != nil {
		return err
	}
	if err := os.Rename(root, m.dir(version)); err != nil {
		return err
	}

	data, err := json.MarshalIndent(Meta{Version: version, SHA256: got, Fetched: time.Now().UTC()}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.meta(version), data, 0o644)
}

func dirSize(path string) int64 {
	var n int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, e := d.Info(); e == nil {
			n += info.Size()
		}
		return nil
	})
	return n
}

func (m *Manager) List() ([]Info, error) {
	entries, err := os.ReadDir(m.Root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Info
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || !m.Cached(name) {
			continue
		}
		info := Info{Version: name, Bytes: dirSize(m.dir(name))}
		if data, err := os.ReadFile(m.meta(name)); err == nil {
			var meta Meta
			if json.Unmarshal(data, &meta) == nil {
				info.Fetched = meta.Fetched
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

func (m *Manager) Prune(inUse map[string]bool, confirm func(Info) bool) ([]string, error) {
	all, err := m.List()
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, r := range all {
		if inUse[r.Version] || !confirm(r) {
			continue
		}
		if err := os.RemoveAll(m.dir(r.Version)); err != nil {
			return removed, err
		}
		if err := os.Remove(m.meta(r.Version)); err != nil && !os.IsNotExist(err) {
			return removed, err
		}
		removed = append(removed, r.Version)
	}
	return removed, nil
}

func (m *Manager) Dir(v string) string { return m.dir(v) }

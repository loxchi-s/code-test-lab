// Package cgroupv2 implements resourcecontrol.Manager for delegated cgroup v2.
package cgroupv2

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/resourcecontrol"
)

var (
	ErrUnavailable = errors.New("required cgroup v2 capability unavailable")
	ErrUnsafePath  = errors.New("unsafe cgroup path")
	ErrNotEmpty    = errors.New("resource group still contains processes")
)

var requiredFiles = []string{
	"memory.max", "memory.swap.max", "cpu.max", "pids.max", "cgroup.procs",
}

type Manager struct {
	root string
	fs   FileSystem
}

func New(root string, fs FileSystem) (*Manager, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || root == string(filepath.Separator) {
		return nil, fmt.Errorf("%w: root must be a clean absolute path below /", ErrUnsafePath)
	}
	if fs == nil {
		fs = osFileSystem{}
	}
	info, err := fs.Lstat(root)
	if err != nil {
		return nil, fmt.Errorf("inspect cgroup root: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: root is not a real directory", ErrUnsafePath)
	}
	isCgroup2, err := fs.IsCgroup2(root)
	if err != nil {
		return nil, fmt.Errorf("identify cgroup filesystem: %w", err)
	}
	if !isCgroup2 {
		return nil, fmt.Errorf("%w: configured root is not a cgroup v2 mount", ErrUnavailable)
	}
	return &Manager{root: root, fs: fs}, nil
}

func (m *Manager) Create(ctx context.Context, id string, limits resourcecontrol.Limits) (resourcecontrol.Group, error) {
	if ctx == nil {
		return nil, fmt.Errorf("cgroup creation context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validID(id) {
		return nil, fmt.Errorf("%w: invalid group identifier", ErrUnsafePath)
	}
	if err := limits.Validate(); err != nil {
		return nil, err
	}
	if err := m.checkDelegation(); err != nil {
		return nil, err
	}

	path := join(m.root, id)
	if _, err := m.fs.Lstat(path); err == nil {
		return nil, fmt.Errorf("%w: group already exists", ErrUnsafePath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect target group: %w", err)
	}
	if err := m.fs.Mkdir(path, 0o700); err != nil {
		return nil, fmt.Errorf("create cgroup: %w", err)
	}
	g := &group{path: path, fs: m.fs}

	if err := g.checkFiles(); err != nil {
		return nil, g.rollback(err)
	}
	settings := []struct{ file, value string }{
		{"memory.max", strconv.FormatInt(limits.MemoryBytes, 10)},
		{"memory.swap.max", strconv.FormatInt(limits.MemorySwapBytes, 10)},
		{"cpu.max", fmt.Sprintf("%d %d", limits.CPUQuotaMicros, limits.CPUPeriodMicros)},
		{"pids.max", strconv.FormatInt(limits.PidsMax, 10)},
	}
	for _, setting := range settings {
		if err := ctx.Err(); err != nil {
			return nil, g.rollback(err)
		}
		if err := m.fs.WriteControl(join(path, setting.file), []byte(setting.value)); err != nil {
			return nil, g.rollback(fmt.Errorf("write %s: %w", setting.file, err))
		}
		actual, err := m.fs.ReadFile(join(path, setting.file))
		if err != nil {
			return nil, g.rollback(fmt.Errorf("read back %s: %w", setting.file, err))
		}
		if strings.TrimSpace(string(actual)) != setting.value {
			return nil, g.rollback(fmt.Errorf("%w: %s read-back mismatch", ErrUnavailable, setting.file))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, g.rollback(err)
	}
	return g, nil
}

func (m *Manager) checkDelegation() error {
	isCgroup2, err := m.fs.IsCgroup2(m.root)
	if err != nil {
		return fmt.Errorf("revalidate cgroup v2 mount: %w", err)
	}
	if !isCgroup2 {
		return fmt.Errorf("%w: configured root is no longer a cgroup v2 mount", ErrUnavailable)
	}
	controllers, err := m.fs.ReadFile(join(m.root, "cgroup.controllers"))
	if err != nil {
		return fmt.Errorf("%w: read controllers: %v", ErrUnavailable, err)
	}
	enabled, err := m.fs.ReadFile(join(m.root, "cgroup.subtree_control"))
	if err != nil {
		return fmt.Errorf("%w: read subtree_control: %v", ErrUnavailable, err)
	}
	for _, controller := range []string{"cpu", "memory", "pids"} {
		if !containsWord(string(controllers), controller) || !containsWord(string(enabled), controller) {
			return fmt.Errorf("%w: controller %s is not available and enabled in parent subtree", ErrUnavailable, controller)
		}
	}
	return nil
}

type group struct {
	path string
	fs   FileSystem
}

func (g *group) checkFiles() error {
	isCgroup2, err := g.fs.IsCgroup2(g.path)
	if err != nil {
		return fmt.Errorf("revalidate resource group filesystem: %w", err)
	}
	if !isCgroup2 {
		return fmt.Errorf("%w: resource group is no longer on cgroup v2", ErrUnavailable)
	}
	info, err := g.fs.Lstat(g.path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrUnsafePath
	}
	for _, name := range requiredFiles {
		info, err := g.fs.Lstat(join(g.path, name))
		if err != nil {
			return fmt.Errorf("%w: %s: %v", ErrUnavailable, name, err)
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: control file %s is not a regular file", ErrUnsafePath, name)
		}
	}
	return nil
}

// OpenLaunchTarget returns an O_RDONLY directory descriptor suitable for
// clone3(CLONE_INTO_CGROUP). The caller must keep it open until process start
// completes, then close it.
func (g *group) OpenLaunchTarget() (resourcecontrol.LaunchTarget, error) {
	if err := g.checkFiles(); err != nil {
		return nil, err
	}
	file, err := g.fs.OpenDirectory(g.path)
	if err != nil {
		return nil, fmt.Errorf("open cgroup launch target: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("inspect cgroup launch target: %w", err), file.Close())
	}
	if !info.IsDir() {
		return nil, errors.Join(ErrUnsafePath, file.Close())
	}
	pathInfo, err := g.fs.Lstat(g.path)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("revalidate cgroup launch path: %w", err), file.Close())
	}
	if !pathInfo.IsDir() || pathInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(pathInfo, info) {
		return nil, errors.Join(fmt.Errorf("%w: cgroup path changed while opening launch target", ErrUnsafePath), file.Close())
	}
	return &launchTarget{file: file}, nil
}

type launchTarget struct {
	file *os.File
}

func (t *launchTarget) FileDescriptor() int {
	if t == nil || t.file == nil {
		return -1
	}
	return int(t.file.Fd())
}

func (t *launchTarget) Close() error {
	if t == nil || t.file == nil {
		return nil
	}
	return t.file.Close()
}

func (g *group) Contains(pid int) (bool, error) {
	if pid <= 0 {
		return false, resourcecontrol.ErrInvalidPID
	}
	if err := g.checkFiles(); err != nil {
		return false, err
	}
	data, err := g.fs.ReadFile(join(g.path, "cgroup.procs"))
	if err != nil {
		return false, fmt.Errorf("read process membership: %w", err)
	}
	for _, line := range strings.Fields(string(data)) {
		value, err := strconv.Atoi(line)
		if err != nil {
			return false, fmt.Errorf("invalid cgroup.procs entry: %w", err)
		}
		if value == pid {
			return true, nil
		}
	}
	return false, nil
}

func (g *group) Remove() error {
	if err := g.checkFiles(); err != nil {
		return err
	}
	data, err := g.fs.ReadFile(join(g.path, "cgroup.procs"))
	if err != nil {
		return fmt.Errorf("inspect processes before cleanup: %w", err)
	}
	if len(strings.Fields(string(data))) != 0 {
		return ErrNotEmpty
	}
	if err := g.fs.Remove(g.path); err != nil {
		return fmt.Errorf("remove cgroup: %w", err)
	}
	return nil
}

func (g *group) rollback(cause error) error {
	if err := g.fs.Remove(g.path); err != nil {
		return errors.Join(cause, fmt.Errorf("rollback cgroup: %w", err))
	}
	return cause
}

func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func containsWord(list, word string) bool {
	for _, item := range strings.Fields(list) {
		if item == word {
			return true
		}
	}
	return false
}

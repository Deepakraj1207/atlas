//go:build windows

package regclean

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
)

// New returns the registry cleaner. dataDir keeps the backups.
func New(dataDir string, rec core.ActivityRecorder, log *slog.Logger) core.RegistryCleaner {
	return newService(winRegistry{}, &winSystem{ready: map[string]readyAt{}}, dataDir, rec, log)
}

// ---- the registry ----

type winRegistry struct{}

func root(hive string) registry.Key {
	if hive == "HKLM" {
		return registry.LOCAL_MACHINE
	}
	return registry.CURRENT_USER
}

func open(hive, path string, view, access uint32) (registry.Key, error) {
	return registry.OpenKey(root(hive), path, access|view)
}

func (winRegistry) subkeys(hive, path string, view uint32) []string {
	k, err := open(hive, path, view, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	return names
}

func (winRegistry) values(hive, path string, view uint32) []namedValue {
	k, err := open(hive, path, view, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadValueNames(-1)
	out := make([]namedValue, 0, len(names))
	for _, n := range names {
		v, _, _ := k.GetStringValue(n)
		out = append(out, namedValue{Name: n, Data: v})
	}
	return out
}

func (winRegistry) str(hive, path, name string, view uint32) (string, bool) {
	k, err := open(hive, path, view, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	return v, err == nil
}

func (winRegistry) dword(hive, path, name string, view uint32) (uint64, bool) {
	k, err := open(hive, path, view, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	return v, err == nil
}

func (winRegistry) exists(hive, path string, view uint32) bool {
	k, err := open(hive, path, view, registry.READ)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

// trustedInstaller is NT SERVICE\TrustedInstaller.
const trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

func (winRegistry) protected(r ref, admin bool) bool {
	k, err := open(r.Hive, r.Path, r.View, registry.READ)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		return true // not even readable
	}
	sd, err := windows.GetSecurityInfo(windows.Handle(k), windows.SE_REGISTRY_KEY, windows.OWNER_SECURITY_INFORMATION)
	k.Close()
	if err == nil {
		if owner, _, err := sd.Owner(); err == nil && owner != nil && owner.String() == trustedInstaller {
			return true
		}
	}
	if r.Hive == "HKLM" && !admin {
		return false // can't tell yet; the fix needs administrator rights first
	}
	need := uint32(registry.ALL_ACCESS)
	if r.HasValue {
		need = registry.SET_VALUE
	}
	k, err = open(r.Hive, r.Path, r.View, need)
	if err != nil {
		return errors.Is(err, fs.ErrPermission)
	}
	k.Close()
	return false
}

func (winRegistry) raw(r ref) ([]byte, uint32, bool) {
	k, err := open(r.Hive, r.Path, r.View, registry.QUERY_VALUE)
	if err != nil {
		return nil, 0, false
	}
	defer k.Close()
	n, typ, err := k.GetValue(r.Value, nil)
	if err != nil && !errors.Is(err, registry.ErrShortBuffer) {
		return nil, 0, false
	}
	buf := make([]byte, n)
	n, typ, err = k.GetValue(r.Value, buf)
	if err != nil {
		return nil, 0, false
	}
	return buf[:n], typ, true
}

var (
	advapi32          = windows.NewLazySystemDLL("advapi32.dll")
	procRegSetValueEx = advapi32.NewProc("RegSetValueExW")
	procRegDeleteKey  = advapi32.NewProc("RegDeleteKeyExW")
)

func (winRegistry) setRaw(r ref, data []byte, typ uint32) error {
	k, _, err := registry.CreateKey(root(r.Hive), r.Path, registry.SET_VALUE|r.View)
	if err != nil {
		return err
	}
	defer k.Close()
	name, err := windows.UTF16PtrFromString(r.Value)
	if err != nil {
		return err
	}
	var p *byte
	if len(data) > 0 {
		p = &data[0]
	}
	rc, _, _ := procRegSetValueEx.Call(uintptr(k), uintptr(unsafe.Pointer(name)), 0, uintptr(typ), uintptr(unsafe.Pointer(p)), uintptr(len(data)))
	if rc != 0 {
		return syscall.Errno(rc)
	}
	return nil
}

func (winRegistry) deleteValue(r ref) error {
	k, err := open(r.Hive, r.Path, r.View, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.DeleteValue(r.Value)
}

func (w winRegistry) deleteTree(r ref) error {
	k, err := open(r.Hive, r.Path, r.View, registry.ALL_ACCESS)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	subs, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, c := range subs {
		if err := w.deleteTree(keyRef(r.Hive, r.Path+`\`+c, r.View)); err != nil {
			return err
		}
	}
	path, err := windows.UTF16PtrFromString(r.Path)
	if err != nil {
		return err
	}
	rc, _, _ := procRegDeleteKey.Call(uintptr(root(r.Hive)), uintptr(unsafe.Pointer(path)), uintptr(r.View), 0)
	if rc != 0 {
		return syscall.Errno(rc)
	}
	return nil
}

// regTimeout is how long one reg.exe export or import may take.
const regTimeout = 5 * time.Minute

func regExe(args ...string) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), regTimeout)
	defer cancel()
	win := os.Getenv("SystemRoot")
	if win == "" {
		win = `C:\Windows`
	}
	cmd := exec.CommandContext(ctx, filepath.Join(win, "System32", "reg.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	return err == nil, string(out)
}

func viewArg(view uint32) []string {
	switch view {
	case view32:
		return []string{"/reg:32"}
	case view64:
		return []string{"/reg:64"}
	}
	return nil
}

func (winRegistry) export(r ref, file string) bool {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return false
	}
	ok, _ := regExe(append([]string{"export", r.Hive + `\` + r.Path, file, "/y"}, viewArg(r.View)...)...)
	if _, err := os.Stat(file); !ok || err != nil {
		_ = os.Remove(file) // a half-written file is not a backup
		return false
	}
	return true
}

func (winRegistry) importFile(file string, view uint32) (bool, string) {
	return regExe(append([]string{"import", file}, viewArg(view)...)...)
}

// ---- the system ----

type readyAt struct {
	ok bool
	at time.Time
}

type winSystem struct {
	mu    sync.Mutex
	ready map[string]readyAt
}

func (*winSystem) admin() bool { return windows.GetCurrentProcessToken().IsElevated() }

// driveReady remembers each answer for a few seconds: a scan asks about
// the same drive hundreds of times.
func (s *winSystem) driveReady(r string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.ready[r]; ok && time.Since(c.at) < 10*time.Second {
		return c.ok
	}
	ok := false
	if p, err := windows.UTF16PtrFromString(r); err == nil && windows.GetDriveType(p) == windows.DRIVE_FIXED {
		f, err := os.Open(r)
		if err == nil {
			_, err = f.Readdirnames(1)
			f.Close()
			ok = err == nil
		}
	}
	s.ready[r] = readyAt{ok, time.Now()}
	return ok
}

func (*winSystem) stat(p string) statKind {
	_, err := os.Stat(p)
	switch {
	case err == nil:
		return statExists
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, windows.ERROR_DIRECTORY):
		return statMissing
	}
	return statUnknown
}

func (*winSystem) env(name string) string { return os.Getenv(name) }

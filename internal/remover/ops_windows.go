//go:build windows

package remover

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/winps"
)

// WinOps are the quarantine's changes on Windows: reg.exe backups and
// imports, the registry, sc.exe, schtasks and the firewall.
type WinOps struct{}

// NewOps is this PC's Ops.
func NewOps() Ops { return WinOps{} }

const regTimeout = 2 * time.Minute

func run(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := hidden(exec.CommandContext(ctx, name, args...))
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(decodeConsole(out))
	if ctx.Err() != nil {
		return text, errors.New("Timed out")
	}
	if err != nil {
		if text == "" {
			text = err.Error()
		}
		return text, errors.New(trunc(text, 300))
	}
	return text, nil
}

// decodeConsole: reg.exe and sc.exe write in the console's code page.
func decodeConsole(b []byte) string {
	if s := string(b); !strings.ContainsRune(s, '�') {
		return s
	}
	out := make([]rune, len(b))
	for i, c := range b {
		out[i] = rune(c)
	}
	return string(out)
}

func viewFlag(view int) []string {
	switch view {
	case V32:
		return []string{"/reg:32"}
	case V64:
		return []string{"/reg:64"}
	}
	return nil
}

func (WinOps) KeyExists(r RegRef) bool {
	k, err := openKey(r)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

func (WinOps) ExportKey(r RegRef, file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	args := append([]string{"export", r.Hive + `\` + r.Path, file, "/y"}, viewFlag(r.View)...)
	if _, err := run(regTimeout, "reg", args...); err != nil {
		os.Remove(file) // a half-written file is not a backup
		return err
	}
	if _, err := os.Stat(file); err != nil {
		return err
	}
	return nil
}

var (
	advapi            = windows.NewLazySystemDLL("advapi32.dll")
	procRegDeleteTree = advapi.NewProc("RegDeleteTreeW")
)

// DeleteKey deletes a key and everything under it, in its view.
func (WinOps) DeleteKey(r RegRef) error {
	i := strings.LastIndex(r.Path, `\`)
	if i <= 0 {
		return errors.New("refusing to delete a top-level key")
	}
	parent, name := r.Path[:i], r.Path[i+1:]
	k, err := registry.OpenKey(hiveKey(r.Hive), parent, registry.ALL_ACCESS|uint32(r.View))
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	defer k.Close()
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	rc, _, _ := procRegDeleteTree.Call(uintptr(k), uintptr(unsafe.Pointer(p)))
	if rc != 0 && windows.Errno(rc) != windows.ERROR_FILE_NOT_FOUND {
		return windows.Errno(rc)
	}
	return nil
}

func (WinOps) ImportReg(file string, view int) error {
	_, err := run(regTimeout, "reg", append([]string{"import", file}, viewFlag(view)...)...)
	return err
}

func (WinOps) ReadValue(r RegRef) (RegValue, bool) {
	if r.Value == nil {
		return RegValue{}, false
	}
	k, err := openKey(r)
	if err != nil {
		return RegValue{}, false
	}
	defer k.Close()
	name := *r.Value
	_, typ, err := k.GetValue(name, nil)
	if err != nil && err != registry.ErrShortBuffer {
		return RegValue{}, false
	}
	v := RegValue{Type: typ}
	switch typ {
	case registry.SZ, registry.EXPAND_SZ:
		v.S, _, err = k.GetStringValue(name)
	case registry.MULTI_SZ:
		v.Strings, _, err = k.GetStringsValue(name)
	case registry.DWORD, registry.QWORD:
		v.N, _, err = k.GetIntegerValue(name)
	default:
		v.B, _, err = k.GetBinaryValue(name)
		if err != nil { // NONE or another type: its raw bytes
			buf := make([]byte, 64*1024)
			n, _, err2 := k.GetValue(name, buf)
			v.B, err = buf[:n], err2
		}
	}
	return v, err == nil
}

func (WinOps) SetValue(r RegRef, v RegValue) error {
	if r.Value == nil {
		return errors.New("no value name")
	}
	k, _, err := registry.CreateKey(hiveKey(r.Hive), r.Path, registry.SET_VALUE|uint32(r.View))
	if err != nil {
		return err
	}
	defer k.Close()
	name := *r.Value
	switch v.Type {
	case registry.SZ:
		return k.SetStringValue(name, v.S)
	case registry.EXPAND_SZ:
		return k.SetExpandStringValue(name, v.S)
	case registry.MULTI_SZ:
		return k.SetStringsValue(name, v.Strings)
	case registry.DWORD:
		return k.SetDWordValue(name, uint32(v.N))
	case registry.QWORD:
		return k.SetQWordValue(name, v.N)
	}
	return setRaw(k, name, v.Type, v.B)
}

var procRegSetValueEx = advapi.NewProc("RegSetValueExW")

func setRaw(k registry.Key, name string, typ uint32, data []byte) error {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var d *byte
	if len(data) > 0 {
		d = &data[0]
	}
	rc, _, _ := procRegSetValueEx.Call(uintptr(k), uintptr(unsafe.Pointer(p)), 0, uintptr(typ), uintptr(unsafe.Pointer(d)), uintptr(len(data)))
	if rc != 0 {
		return windows.Errno(rc)
	}
	return nil
}

func (WinOps) DeleteValue(r RegRef) error {
	if r.Value == nil {
		return errors.New("no value name")
	}
	k, err := registry.OpenKey(hiveKey(r.Hive), r.Path, registry.SET_VALUE|uint32(r.View))
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(*r.Value); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

func (WinOps) DeleteService(name string) error {
	_, _ = run(time.Minute, "sc", "stop", name)
	out, err := run(time.Minute, "sc", "delete", name)
	if err != nil && !strings.Contains(out, "1060") { // 1060: it no longer exists
		return err
	}
	return nil
}

// ExportTask is a task's XML, in UTF-8 so a name outside the console's
// code page comes back right; the name travels in a variable so cmd reads
// none of its characters.
func (WinOps) ExportTask(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := hidden(exec.CommandContext(ctx, "cmd", "/d", "/c", `chcp 65001 >nul & schtasks /Query /TN "%ATLAS_TASK_NAME%" /XML`))
	cmd.Env = append(os.Environ(), "ATLAS_TASK_NAME="+path)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	x := strings.TrimPrefix(string(out), "\ufeff")
	if !strings.Contains(x, "<Task") {
		return "", errors.New("no task definition")
	}
	return x, nil
}

func (WinOps) DeleteTask(path string) error {
	_, err := run(time.Minute, "schtasks", "/Delete", "/TN", path, "/F")
	return err
}

func (WinOps) CreateTask(path, xmlFile string) error {
	_, err := run(time.Minute, "schtasks", "/Create", "/TN", path, "/XML", xmlFile, "/F")
	return err
}

func (WinOps) RemoveFirewallRules(names []string) {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = winps.Quote(n)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, _ = winps.Run(ctx, "Remove-NetFirewallRule -Name "+strings.Join(q, ",")+" -ErrorAction SilentlyContinue; exit 0")
}

func envKey(scope string) (registry.Key, string) {
	if scope == "user" {
		return registry.CURRENT_USER, "Environment"
	}
	return registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
}

func (WinOps) EnvPath(scope string) (string, error) {
	root, path := envKey(scope)
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	s, _, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return s, err
}

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
)

func (WinOps) SetEnvPath(scope, value string) error {
	root, path := envKey(scope)
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	_, typ, _ := k.GetValue("Path", nil)
	if typ == registry.SZ {
		err = k.SetStringValue("Path", value)
	} else {
		err = k.SetExpandStringValue("Path", value)
	}
	k.Close()
	if err != nil {
		return err
	}
	// Tell running programs PATH changed (WM_SETTINGCHANGE, "Environment").
	env, _ := windows.UTF16PtrFromString("Environment")
	var res uintptr
	procSendMessageTimeoutW.Call(0xFFFF, 0x1A, 0, uintptr(unsafe.Pointer(env)), 0x2, 3000, uintptr(unsafe.Pointer(&res)))
	return nil
}

func (WinOps) MoveOnReboot(src, dst string) bool {
	s, err1 := windows.UTF16PtrFromString(src)
	d, err2 := windows.UTF16PtrFromString(dst)
	if err1 != nil || err2 != nil {
		return false
	}
	return windows.MoveFileEx(s, d, windows.MOVEFILE_DELAY_UNTIL_REBOOT|windows.MOVEFILE_REPLACE_EXISTING) == nil
}

func (WinOps) DeleteOnReboot(p string) bool {
	s, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return false
	}
	return windows.MoveFileEx(s, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT) == nil
}

// IsLink: a folder that is a reparse point, or a file that is a symbolic
// link (a compressed or OneDrive file holds its own data: not a link).
func (WinOps) IsLink(p string) bool {
	a := attrs(p)
	if a == windows.INVALID_FILE_ATTRIBUTES || a&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false
	}
	if a&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return true
	}
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&fs.ModeSymlink != 0
}

func (WinOps) ReadLink(p string) (LinkInfo, error) {
	t, err := os.Readlink(p)
	if err != nil {
		return LinkInfo{}, err
	}
	switch {
	case strings.HasPrefix(t, `\\?\UNC\`):
		t = `\\` + t[8:]
	case strings.HasPrefix(t, `\\?\`), strings.HasPrefix(t, `\??\`):
		t = t[4:]
	}
	a := attrs(p)
	dir := a != windows.INVALID_FILE_ATTRIBUTES && a&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	fi, _ := os.Lstat(p)
	junction := dir && fi != nil && fi.Mode()&fs.ModeSymlink == 0
	return LinkInfo{Path: p, Target: t, Dir: dir, Junction: junction}, nil
}

// MakeLink makes a removed link again: a junction needs no rights, a
// symbolic link needs Developer Mode or administrator rights.
func (WinOps) MakeLink(p string, l LinkInfo) error {
	if l.Junction {
		if _, err := run(time.Minute, "cmd", "/d", "/c", "mklink", "/J", p, l.Target); err != nil {
			return fmt.Errorf("couldn't make the junction again: %w", err)
		}
		return nil
	}
	return os.Symlink(l.Target, p)
}

// RemoveLink removes the link itself, never its target.
func (WinOps) RemoveLink(p string) error {
	a := attrs(p)
	if a != windows.INVALID_FILE_ATTRIBUTES && a&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		s, err := windows.UTF16PtrFromString(p)
		if err != nil {
			return err
		}
		return windows.RemoveDirectory(s)
	}
	return os.Remove(p)
}

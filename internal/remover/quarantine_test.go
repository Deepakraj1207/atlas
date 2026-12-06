package remover

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

// fakeOps is an in-memory registry, service list, task list and PATH.
type fakeOps struct {
	PosixOps
	keys     map[string]bool
	vals     map[string]RegValue
	exported map[string][]string // .reg file → keys it holds
	services map[string]bool
	tasks    map[string]string
	env      map[string]string
	failKey  bool
}

func newFakeOps() *fakeOps {
	return &fakeOps{keys: map[string]bool{}, vals: map[string]RegValue{}, exported: map[string][]string{},
		services: map[string]bool{}, tasks: map[string]string{}, env: map[string]string{}}
}

func kid(r RegRef) string {
	return strings.ToLower(RegRef{Hive: r.Hive, Path: r.Path, View: r.View}.String())
}
func vid(r RegRef) string { return strings.ToLower(r.String()) }

func (f *fakeOps) KeyExists(r RegRef) bool { return f.keys[kid(r)] }
func (f *fakeOps) ExportKey(r RegRef, file string) error {
	if f.failKey || !f.keys[kid(r)] {
		return errors.New("export failed")
	}
	_ = os.MkdirAll(filepath.Dir(file), 0o755)
	f.exported[file] = []string{kid(r)}
	return os.WriteFile(file, []byte("Windows Registry Editor Version 5.00"), 0o644)
}
func (f *fakeOps) DeleteKey(r RegRef) error { delete(f.keys, kid(r)); return nil }
func (f *fakeOps) ImportReg(file string, _ int) error {
	ks, ok := f.exported[file]
	if !ok {
		return errors.New("no such .reg")
	}
	for _, k := range ks {
		f.keys[k] = true
	}
	return nil
}
func (f *fakeOps) ReadValue(r RegRef) (RegValue, bool) { v, ok := f.vals[vid(r)]; return v, ok }
func (f *fakeOps) SetValue(r RegRef, v RegValue) error { f.vals[vid(r)] = v; return nil }
func (f *fakeOps) DeleteValue(r RegRef) error          { delete(f.vals, vid(r)); return nil }
func (f *fakeOps) DeleteService(n string) error {
	delete(f.services, n)
	delete(f.keys, kid(RegRef{Hive: "HKLM", Path: `SYSTEM\CurrentControlSet\Services\` + n}))
	return nil
}
func (f *fakeOps) ExportTask(p string) (string, error) {
	x, ok := f.tasks[p]
	if !ok {
		return "", errors.New("no task")
	}
	return x, nil
}
func (f *fakeOps) DeleteTask(p string) error { delete(f.tasks, p); return nil }
func (f *fakeOps) CreateTask(p, file string) error {
	if _, err := os.Stat(file); err != nil {
		return err
	}
	f.tasks[p] = "<Task/>"
	return nil
}
func (f *fakeOps) EnvPath(s string) (string, error)   { return f.env[s], nil }
func (f *fakeOps) SetEnvPath(s, v string) error       { f.env[s] = v; return nil }
func (f *fakeOps) RemoveFirewallRules(names []string) {}

func leftover(kind, target string) core.Leftover {
	return core.Leftover{Kind: kind, Target: target, Display: target}
}

func TestQuarantineRegistryServicesTasksPath(t *testing.T) {
	f := newFakeWin()
	ops := newFakeOps()
	root := t.TempDir()
	q := &Quarantine{Root: root, Sys: f, Ops: ops}
	key := RegRef{Hive: "HKCU", Path: `Software\Acme Paint`}
	ops.keys[kid(key)] = true
	run := Val("HKCU", `Software\Microsoft\Windows\CurrentVersion\Run`, 0, "AcmeTray")
	ops.vals[vid(run)] = RegValue{Type: 1, S: `"C:\Program Files\Acme Paint\tray.exe"`}
	svc := RegRef{Hive: "HKLM", Path: `SYSTEM\CurrentControlSet\Services\AcmeUpd`}
	ops.keys[kid(svc)] = true
	ops.services["AcmeUpd"] = true
	ops.tasks[`\Acme Update`] = "<Task/>"
	ops.env["user"] = `C:\Tools;C:\Program Files\Acme Paint\bin;C:\Other;c:\program files\acme paint\bin\`
	fw := Val("HKLM", fwRulesKey, 0, "{1}")
	ops.vals[vid(fw)] = RegValue{Type: 1, S: "v2|App=x"}
	hkcuSoftware := RegRef{Hive: "HKCU", Path: `Software`}
	ops.keys[kid(hkcuSoftware)] = true

	items := []core.Leftover{
		leftover("regkey", key.String()), leftover("regvalue", run.String()), leftover("service", "AcmeUpd"),
		leftover("task", `\Acme Update`), leftover("envpath", `user|C:\Program Files\Acme Paint\bin`),
		{Kind: "fwrule", Target: "{1}", Display: "fw", FwData: "v2|App=x"},
		leftover("regkey", hkcuSoftware.String()), leftover("task", `\Microsoft\Windows\X`),
	}
	res, err := q.Remove(Program{ID: "1", Name: "Acme Paint"}, items, nil, "quarantine", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK != 6 || res.Skipped != 2 {
		t.Fatalf("%+v", res)
	}
	if ops.keys[kid(key)] || len(ops.vals) != 0 || ops.services["AcmeUpd"] || ops.tasks[`\Acme Update`] != "" ||
		ops.env["user"] != `C:\Tools;C:\Other` || !ops.keys[kid(hkcuSoftware)] {
		t.Fatalf("after removal: %+v", ops)
	}
	rr, err := q.Restore(res.Session, nil, nil)
	if err != nil || rr.OK != 6 || !rr.NeedsReboot {
		t.Fatalf("restore %+v %v", rr, err)
	}
	if !ops.keys[kid(key)] || ops.vals[vid(run)].S == "" || !ops.keys[kid(svc)] || ops.tasks[`\Acme Update`] == "" ||
		ops.vals[vid(fw)].S != "v2|App=x" ||
		ops.env["user"] != `C:\Tools;C:\Program Files\Acme Paint\bin;C:\Other;c:\program files\acme paint\bin\` {
		t.Fatalf("after restore: %+v", ops)
	}
}

func TestNoBackupNoDelete(t *testing.T) {
	f := newFakeWin()
	ops := newFakeOps()
	q := &Quarantine{Root: t.TempDir(), Sys: f, Ops: ops}
	key := RegRef{Hive: "HKCU", Path: `Software\Acme Paint`}
	ops.keys[kid(key)] = true
	ops.failKey = true
	res, _ := q.Remove(Program{ID: "1", Name: "Acme Paint"}, []core.Leftover{leftover("regkey", key.String()),
		leftover("task", `\Missing`)}, nil, "quarantine", nil)
	if res.Failed != 2 || !ops.keys[kid(key)] || !strings.Contains(strings.Join(res.Errors, " "), "backup") {
		t.Fatalf("%+v", res)
	}
}

func TestPathWithAndWithout(t *testing.T) {
	parts := []string{"a", `C:\X\`, "b", `c:\x`}
	keep, rem := pathWithout(parts, `C:\x`)
	if strings.Join(keep, ";") != "a;b" || len(rem) != 2 {
		t.Fatalf("%v %v", keep, rem)
	}
	if got := strings.Join(pathWith(keep, rem), ";"); got != strings.Join(parts, ";") {
		t.Errorf("%s", got)
	}
}

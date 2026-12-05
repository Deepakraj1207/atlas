//go:build windows

package regclean

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

// TestScanReadsThisComputer scans the real registry. It only reads.
func TestScanReadsThisComputer(t *testing.T) {
	s := New(t.TempDir(), nil, nil)
	start := time.Now()
	groups, err := s.Scan(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups {
		t.Logf("%s: %d", g.Name, len(g.Items))
		for _, e := range g.Items {
			t.Logf("  %s — %s", e.Key, e.Why)
		}
	}
	t.Logf("admin %v, %s", s.Admin(), time.Since(start).Round(time.Millisecond))
}

// TestBackupDeleteAndRestoreAScratchKey uses the real registry calls on a
// key of its own under HKCU\Software, removed afterwards. CI only.
func TestBackupDeleteAndRestoreAScratchKey(t *testing.T) {
	if os.Getenv("CI") != "true" {
		t.Skip("changes the registry (a scratch key of its own); runs on CI")
	}
	path := fmt.Sprintf(`Software\ATLAS-regclean-test-%d`, time.Now().UnixNano())
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path+`\child`, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.SetStringValue("Name", "value"); err != nil {
		t.Fatal(err)
	}
	k.Close()
	var reg winRegistry
	r := keyRef("HKCU", path, 0)
	t.Cleanup(func() { _ = reg.deleteTree(r) })

	if reg.protected(r, false) {
		t.Fatal("the user's own key is protected")
	}
	// a value, as bytes and type
	v := valueRef("HKCU", path+`\child`, 0, "Name")
	data, typ, ok := reg.raw(v)
	if !ok || typ != registry.SZ {
		t.Fatalf("raw: %v %d", ok, typ)
	}
	if err := reg.deleteValue(v); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.str("HKCU", path+`\child`, "Name", 0); ok {
		t.Fatal("value not deleted")
	}
	if err := reg.setRaw(v, data, typ); err != nil {
		t.Fatal(err)
	}
	if got, _ := reg.str("HKCU", path+`\child`, "Name", 0); got != "value" {
		t.Fatalf("value put back as %q", got)
	}
	// a key, through reg.exe
	file := filepath.Join(t.TempDir(), "000.reg")
	if !reg.export(r, file) {
		t.Fatal("export failed")
	}
	if err := reg.deleteTree(r); err != nil {
		t.Fatal(err)
	}
	if reg.exists("HKCU", path, 0) {
		t.Fatal("key not deleted")
	}
	if ok, out := reg.importFile(file, 0); !ok {
		t.Fatalf("import: %s", out)
	}
	if got, _ := reg.str("HKCU", path+`\child`, "Name", 0); got != "value" {
		t.Fatalf("key put back without its value: %q", got)
	}
}

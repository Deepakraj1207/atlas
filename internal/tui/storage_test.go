package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

func stor(m Model) *screens.Storage { return m.leaf().(*screens.Storage) }

// scanHome opens the Storage Checker and scans the test home folder.
func scanHome(t *testing.T) (Model, string) {
	t.Helper()
	m, _, _, home := bootSystem(t)
	m = open(t, m, nav.StorageChecker, "Map")
	v := m.View()
	mustShow(t, v, "Where to look", "Your home folder")
	m = press(t, m, "enter")
	if m.Data().StorageScan == nil {
		t.Fatalf("Enter didn't scan: %q", m.Status().Text)
	}
	if !strings.HasPrefix(m.Status().Text, "Scanned ") {
		t.Errorf("status = %q", m.Status().Text)
	}
	return m, home
}

// The six tabs follow one scan: the map, the tree, the types, the largest
// files, duplicates and the comparison with the previous scan.
func TestStorageCheckerTabs(t *testing.T) {
	m, _ := scanHome(t)
	if stor(m).Tab() != screens.StorMap {
		t.Fatalf("tab = %d", stor(m).Tab())
	}
	mustShow(t, m.View(), "home as blocks", "Downloads")

	m = press(t, m, "v") // the selected block in Folders
	if stor(m).Tab() != screens.StorFolders {
		t.Fatalf("v opened tab %d", stor(m).Tab())
	}
	mustShow(t, m.View(), "Share", "Downloads", "Music")

	m = press(t, m, "right")
	mustShow(t, m.View(), "How home is split up")
	m = press(t, m, "right")
	mustShow(t, m.View(), "big.iso", "2.0 MB")
	m = press(t, m, "right")
	mustShow(t, m.View(), "Enter finds them")
	m = press(t, m, "enter")
	if runtime.GOOS == "windows" {
		// The temporary folder is under AppData, which the search leaves
		// out as StellarHub does.
		mustShow(t, m.View(), "No duplicate files")
	} else {
		if d := m.Data().StorageDups; d == nil || len(d.Groups) != 1 {
			t.Fatalf("duplicates = %+v (%q)", d, m.Status().Text)
		}
		mustShow(t, m.View(), "▾ song", filepath.Join("home", "Music"), filepath.Join("home", "Downloads"))
	}
	m = press(t, m, "right")
	mustShow(t, m.View(), "This is the first scan of home")
}

// Largest: d previews sending the file to the bin, Enter does it, u puts it
// back.
func TestStorageRecycleAndUndo(t *testing.T) {
	m, home := scanHome(t)
	m = open(t, m, nav.StorageChecker, "Largest")
	big := filepath.Join(home, "Downloads", "big.iso")
	if !strings.Contains(m.View(), "big.iso") {
		t.Fatalf("largest:\n%s", m.View())
	}
	m = press(t, m, "d")
	if !m.PreviewOpen() {
		t.Fatal("d should preview")
	}
	m = press(t, m, "enter")
	if _, err := os.Stat(big); !os.IsNotExist(err) {
		t.Fatalf("big.iso still there: %v (%q)", err, m.Status().Text)
	}
	if len(m.Data().StorageUndo) != 1 || !strings.Contains(m.View(), "song") || strings.Contains(m.View(), "■ big.iso") {
		t.Errorf("after delete undo=%v\n%s", m.Data().StorageUndo, m.View())
	}
	m = press(t, m, "u")
	if !m.PreviewOpen() {
		t.Fatal("u should preview")
	}
	m = press(t, m, "enter")
	if _, err := os.Stat(big); err != nil {
		t.Fatalf("not restored: %v (%q)", err, m.Status().Text)
	}
	if !strings.Contains(m.View(), "■ big.iso") {
		t.Errorf("restored file missing:\n%s", m.View())
	}
}

// Every tab fits small and large terminals, before and after a scan.
func TestStorageFitsEverySize(t *testing.T) {
	m, _, _, _ := bootSystem(t)
	m = open(t, m, nav.StorageChecker, "Map")
	check := func(m Model, label string) {
		t.Helper()
		for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 45}} {
			next, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			v := next.(Model).View()
			lines := strings.Split(v, "\n")
			if len(lines) > sz[1] {
				t.Errorf("%s at %dx%d: %d lines", label, sz[0], sz[1], len(lines))
			}
			for _, l := range lines {
				if w := lipgloss.Width(l); w > sz[0] {
					t.Errorf("%s at %dx%d: line %d wide: %q", label, sz[0], sz[1], w, l)
					break
				}
			}
		}
	}
	for _, name := range screens.StorageTabNames() {
		m = open(t, m, nav.StorageChecker, name)
		check(m, name+" before a scan")
	}
	m = open(t, m, nav.StorageChecker, "Map")
	m = press(t, m, "enter")
	for _, name := range screens.StorageTabNames() {
		m = open(t, m, nav.StorageChecker, name)
		if name == "Duplicates" {
			m = press(t, m, "enter")
		}
		check(m, name)
	}
}

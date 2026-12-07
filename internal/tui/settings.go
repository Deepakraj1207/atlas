package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
	"github.com/deepakraj1207/atlas/internal/winps"
)

// settingsModule is StellarHub's Settings, with the sections a terminal
// can show (D106).
func settingsModule() *screens.Module {
	tab := func(name string, k screens.SetKind) screens.ModuleTab {
		return screens.ModuleTab{Name: name, Screen: screens.NewSettingsTab(k)}
	}
	tools := tab("Tools", screens.SetTools)
	tools.Hidden = runtime.GOOS != "windows"
	// Profiles shows once there is a profile service (initProfiles).
	prof := tab("Profiles", screens.SetProfiles)
	prof.Hidden = true
	// Backups shows once there is a backups service (initBackups).
	bk := screens.ModuleTab{Name: "Backups", Screen: screens.NewBackups(), Hidden: true}
	return screens.NewModule("Settings",
		tab("Appearance", screens.SetAppearance),
		tab("Home", screens.SetHome),
		prof,
		tab("General", screens.SetGeneral),
		tools,
		tab("Data", screens.SetData),
		bk,
		tab("Shortcuts", screens.SetShortcuts),
		tab("Administrator", screens.SetAdmin),
		tab("Updates", screens.SetUpdates),
		tab("About", screens.SetAbout))
}

// dark resolves Settings › Appearance › Mode.
func (m Model) dark() bool {
	switch m.cfg.UI.ColorMode {
	case config.ColorLight:
		return false
	case config.ColorDark:
		return true
	}
	return m.more.termDark
}

// applyLook builds the theme the settings ask for.
func (m *Model) applyLook() {
	dark := m.dark()
	m.theme = theme.Build(theme.LookOf(m.cfg.UI, dark))
	m.cfg.UI.Theme = config.ThemeLight
	if dark {
		m.cfg.UI.Theme = config.ThemeDark
	}
	m.data.Settings.Dark = dark
	m.spinner.Style = m.theme.Accent
}

// openAt opens the module Settings › Home › When the app opens chooses.
func (m *Model) openAt() {
	switch m.cfg.UI.StartView {
	case config.StartMonitor:
		m.nav.Go(nav.LiveMonitor)
	case config.StartLast:
		for _, s := range nav.All() {
			if s.Title() == m.cfg.UI.LastView {
				m.nav.Go(s)
			}
		}
	}
}

// trackLast remembers the module open, for "Where I left off".
func (m Model) trackLast() (Model, tea.Cmd) {
	if m.cfg.UI.StartView != config.StartLast {
		return m, nil
	}
	cur := m.nav.Current().Title()
	if cur == m.cfg.UI.LastView {
		return m, nil
	}
	m.cfg.UI.LastView = cur
	return m, m.save("")
}

type (
	settingsExportedMsg struct {
		path string
		err  error
	}
	settingsImportedMsg struct {
		res config.Result
		err error
	}
	atlasUpdateMsg struct {
		u   screens.ATLASUpdate
		err error
	}
	atlasCheckTick struct{}
)

// atlasLatestURL is where ATLAS's latest release is read (tests replace it).
var atlasLatestURL = "https://api.github.com/repos/deepakraj1207/atlas/releases/latest"

// atlasCheckAtStart checks for a new ATLAS when it opens (tests: off).
var atlasCheckAtStart = true

// atlasCheckEvery is how often ATLAS looks for a new version while open
// (StellarHub: when it opens and every few hours).
const atlasCheckEvery = 6 * time.Hour

// updateSettings handles the Settings tabs' messages.
func (m Model) updateSettings(msg tea.Msg) (Model, tea.Cmd, bool) {
	d := &m.data.Settings
	switch msg := msg.(type) {
	case screens.SetUIMsg:
		msg.Apply(&m.cfg)
		m.applyLook()
		m.showRegistryTab()
		return m, m.save(msg.What), true

	case screens.OpenToolMsg:
		if runtime.GOOS != "windows" {
			return m, nil, true
		}
		cmd := exec.Command("cmd.exe", "/c", "start", "", msg.Exe)
		if err := cmd.Start(); err != nil {
			return m, m.setStatus(components.Status{Text: "Couldn't open " + msg.Name + ": " + err.Error(), Kind: components.StatusError}), true
		}
		go func() { _ = cmd.Wait() }()
		m.log.Info("opened a Windows tool", "tool", msg.Exe)
		return m, m.setStatus(components.Status{Text: msg.Name + " opened."}), true

	case screens.OpenDataFolderMsg:
		dir := filepath.Dir(m.cfgRes.Path)
		if m.dbPath != "" {
			dir = filepath.Dir(m.dbPath)
		}
		if err := openFolder(dir); err != nil {
			return m, m.setStatus(components.Status{Text: "Couldn't open the data folder: " + err.Error(), Kind: components.StatusError}), true
		}
		return m, m.setStatus(components.Status{Text: "Opened " + dir}), true

	case screens.SettingsExportMsg:
		cfg := m.cfg
		return m, func() tea.Msg {
			p, err := exportSettings(cfg, time.Now())
			return settingsExportedMsg{p, err}
		}, true
	case settingsExportedMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "Settings weren't exported: " + msg.err.Error(), Kind: components.StatusError}), true
		}
		d.ExportedTo = msg.path
		return m, m.setStatus(components.Status{Text: "Settings exported to " + msg.path, Kind: components.StatusSuccess}), true

	case screens.SettingsImportMsg:
		path := msg.Path
		return m, func() tea.Msg {
			if _, err := os.Stat(path); err != nil {
				return settingsImportedMsg{err: errors.New("there is no file at " + path)}
			}
			res := config.Load(path)
			if res.Err != nil {
				return settingsImportedMsg{err: errors.New("that file has no valid settings")}
			}
			return settingsImportedMsg{res: res}
		}, true
	case settingsImportedMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "Nothing was imported: " + msg.err.Error() + ".", Kind: components.StatusWarning}), true
		}
		m.cfg = msg.res.Config
		m.applyLook()
		m.showRegistryTab()
		return m, m.save("Settings imported"), true

	case screens.SettingsResetMsg:
		old := m.cfg
		d.Undo = &old
		m.cfg = config.Default()
		m.cfg.UI.LastView = old.UI.LastView
		m.applyLook()
		m.showRegistryTab()
		m.recordSettingsReset()
		return m, m.saveNote("Settings reset", "Your routines, history and kits were kept. Undo is in Settings › Data.", components.StatusSuccess), true
	case screens.SettingsUndoResetMsg:
		if d.Undo == nil {
			return m, nil, true
		}
		m.cfg, d.Undo = *d.Undo, nil
		m.applyLook()
		m.showRegistryTab()
		return m, m.save("Settings brought back"), true

	case screens.CheckATLASUpdateMsg:
		if d.Checking {
			return m, nil, true
		}
		d.Checking, d.CheckErr = true, ""
		return m, checkATLAS(m.version), true
	case atlasCheckTick:
		var cmds []tea.Cmd
		if m.cfg.UI.CheckUpdates && !d.Checking {
			d.Checking = true
			cmds = append(cmds, checkATLAS(m.version))
		}
		cmds = append(cmds, tea.Tick(atlasCheckEvery, func(time.Time) tea.Msg { return atlasCheckTick{} }))
		return m, tea.Batch(cmds...), true
	case atlasUpdateMsg:
		d.Checking = false
		if msg.err != nil {
			m.log.Info("check for ATLAS updates", "error", msg.err)
			d.CheckErr = "GitHub couldn't be reached: " + msg.err.Error()
			return m, nil, true
		}
		u := msg.u
		d.Update = &u
		if u.Newer && u.Latest != m.cfg.UI.SkipVersion && m.nav.Current() != nav.Settings {
			return m, m.setStatus(components.Status{Text: "ATLAS " + u.Latest + " is available. See Settings › Updates.", Kind: components.StatusWarning}), true
		}
		return m, nil, true
	}
	return m, nil, false
}

func (m Model) recordSettingsReset() {
	m.log.Info("settings reset")
}

func openFolder(dir string) error {
	if runtime.GOOS == "windows" {
		return winps.Open(dir)
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	cmd := exec.Command(opener, dir)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// exportSettings writes the settings to Downloads, never over a file.
func exportSettings(cfg config.Config, now time.Time) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads")
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		dir = home
	}
	base := "atlas-settings-" + now.Format("2006-01-02")
	path := filepath.Join(dir, base+".yaml")
	for i := 2; ; i++ {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			break
		}
		path = filepath.Join(dir, fmt.Sprintf("%s (%d).yaml", base, i))
	}
	return path, config.Save(path, cfg, false)
}

// checkATLAS asks GitHub for ATLAS's latest release. Only the request for
// that page is sent.
func checkATLAS(current string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, atlasLatestURL, nil)
		if err != nil {
			return atlasUpdateMsg{err: err}
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "ATLAS")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return atlasUpdateMsg{err: err}
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return atlasUpdateMsg{u: screens.ATLASUpdate{Latest: current, At: time.Now()}}
		}
		if resp.StatusCode != http.StatusOK {
			return atlasUpdateMsg{err: fmt.Errorf("it answered %s", resp.Status)}
		}
		var rel struct {
			Tag  string `json:"tag_name"`
			URL  string `json:"html_url"`
			Pre  bool   `json:"prerelease"`
			Drft bool   `json:"draft"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
			return atlasUpdateMsg{err: err}
		}
		latest := strings.TrimPrefix(rel.Tag, "v")
		return atlasUpdateMsg{u: screens.ATLASUpdate{Latest: latest, URL: rel.URL, Newer: newerVersion(latest, current), At: time.Now()}}
	}
}

// newerVersion reports whether a is a later version than b (1.2.10 > 1.2.9).
// A development build is never behind.
func newerVersion(a, b string) bool {
	b = strings.TrimPrefix(b, "v")
	if b == "" || strings.Contains(b, "dev") {
		return false
	}
	parse := func(v string) []int {
		v, _, _ = strings.Cut(v, "-")
		var out []int
		for _, p := range strings.Split(v, ".") {
			n, _ := strconv.Atoi(p)
			out = append(out, n)
		}
		return out
	}
	x, y := parse(a), parse(b)
	for i := 0; i < max(len(x), len(y)); i++ {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return p > q
		}
	}
	return false
}

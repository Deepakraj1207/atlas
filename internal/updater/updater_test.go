package updater

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

const upgradeOut = `Name                       Id                         Version       Available      Source
-----------------------------------------------------------------------------------------------
Google Chrome              Google.Chrome              131.0.6778.86 131.0.6778.109 winget
7-Zip 24.08 (x64)          7zip.7zip                  24.08         25.01          winget
Microsoft .NET Runtime 8   Microsoft.DotNet.Runtime.8 8.0.21        8.0.22         winget
Node.js                    OpenJS.NodeJS.LTS          24.19.0       24.20.0        winget
Windows Terminal           9N0DX20HK701               1.23.12811    1.23.13013     msstore
Spotify                    Spotify.Spotify            Unknown       1.2.50         winget
OBS Studio                 OBSProject.OBSStudio       31.1.2        32.0.2         winget
6 upgrades available.
`

const listOut = `Name                       Id                                 Version       Available Source
------------------------------------------------------------------------------------------------
Google Chrome              Google.Chrome                      131.0.6778.86 131.0.67… winget
FL Studio 2026             ARP\Machine\X64\FL Studio 2026     26.1.3.5570
Calculator                 MSIX\Microsoft.WindowsCalculator_1 11.2508.4.0
Microsoft .NET Runtime 9   Microsoft.DotNet.Runtime.9         9.0.11                  winget
Microsoft.UI.Xaml.2.8      Microsoft.UI.Xaml.2.8              8.2501.31001            winget
Git                        Git.Git                            2.56.0                  winget
`

const pinOut = `Name        Id                   Version Source
------------------------------------------------
OBS Studio  OBSProject.OBSStudio 31.1.2  winget
`

func TestBuildApps(t *testing.T) {
	r := BuildApps(upgradeOut, listOut, pinOut, []Installed{
		{Name: "Google Chrome", Publisher: "Google LLC"},
		{Name: "FL Studio 2026", Publisher: "Image-Line", URL: "https://www.image-line.com/", KeyName: "FL Studio 2026"},
	}, "131.0.1")
	cats := map[string]string{}
	for _, it := range r.Items {
		cats[it.ID] = it.Cat
	}
	want := map[string]string{"Google.Chrome": "apps", "7zip.7zip": "apps", "Microsoft.DotNet.Runtime.8": "runtimes",
		"OpenJS.NodeJS.LTS": "dev", "9N0DX20HK701": "store", "Spotify.Spotify": "apps", "OBSProject.OBSStudio": "apps"}
	for id, c := range want {
		if cats[id] != c {
			t.Errorf("%s: category %q, want %q", id, cats[id], c)
		}
	}
	if len(r.Items) != len(want) {
		t.Fatalf("items %+v", r.Items)
	}
	for _, it := range r.Items {
		switch it.ID {
		case "Google.Chrome":
			if it.Pub != "Google LLC" || it.From != "131.0.6778.86" || it.To != "131.0.6778.109" || it.MB != -1 {
				t.Errorf("chrome %+v", it)
			}
		case "Spotify.Spotify":
			if !it.UnknownVersion || !it.Optional || it.From != "unknown" || len(it.Notes) == 0 {
				t.Errorf("an unknown installed version is optional: %+v", it)
			}
		case "9N0DX20HK701":
			if it.Pub != "Microsoft Store" {
				t.Errorf("store publisher %+v", it)
			}
		case "OBSProject.OBSStudio":
			if !it.Pinned {
				t.Error("pinned apps are listed as pinned")
			}
		}
	}
	if len(r.Unknown) != 1 || r.Unknown[0].Pub != "Image-Line" || r.Unknown[0].URL == "" {
		t.Errorf("outside winget %+v", r.Unknown)
	}
	if len(r.StoreOK) != 1 || r.StoreOK[0].Name != "Calculator" {
		t.Errorf("store ok %+v", r.StoreOK)
	}
	names := []string{}
	for _, x := range r.RuntimesOK {
		names = append(names, x.Name)
	}
	if strings.Join(names, ",") != "Microsoft .NET Runtime 9,WebView2 Runtime" {
		t.Errorf("components: no framework packages, WebView2 added: %v", names)
	}
	if len(r.DevOK) != 1 || r.DevOK[0].Name != "Git" {
		t.Errorf("dev ok %+v", r.DevOK)
	}
}

func TestCheckFailedAndVersions(t *testing.T) {
	if CheckFailed(0, upgradeOut, 6) {
		t.Error("rows mean winget answered")
	}
	if CheckFailed(0, "Name Id\n------------------\n", 0) {
		t.Error("an empty table still means winget answered")
	}
	if !CheckFailed(int(int32(-1978335212+0)), "Failed when searching source: winget\nAn unexpected error occurred", 0) {
		t.Error("an error with no table is a failure")
	}
	if !CheckFailed(-1, "", 0) {
		t.Error("an unknown exit code with nothing is a failure")
	}
	for v, unk := range map[string]bool{"Unknown": true, "desconocido": true, "< 1.8": true, "": true, "1.2.3": false} {
		if UnknownVersion(v) != unk {
			t.Errorf("UnknownVersion(%q)", v)
		}
	}
	if Category("Microsoft.AppInstaller", "winget") != "store" || Category("Python.Python.3.13", "") != "dev" || Category("Azul.Zulu.21", "") != "runtimes" {
		t.Error("categories")
	}
	for in, want := range map[string]string{
		"7-Zip - 24.08":          "7-Zip",
		"WindowsTerminal.1.23":   "Windows Terminal 1.23",
		"Notepad++ (64-bit x64)": "Notepad++ (64-bit x64)",
		"VLC media player":       "VLC media player",
	} {
		if got := DisplayName(in); got != want {
			t.Errorf("DisplayName(%q) = %q, want %q", in, got, want)
		}
	}
	if CleanVersion("> 1.8.10") != "1.8.10" {
		t.Error("clean version")
	}
}

func TestNotesAndProgress(t *testing.T) {
	n := ParseNotes("Found Google Chrome [Google.Chrome]\nVersion: 131\nRelease Notes:\n  - Fixes 7 security bugs.\n  * Faster tabs\n  # heading\nRelease Notes Url: https://example.test/notes\nInstaller:\n  Type: msi\n")
	if strings.Join(n.Notes, "|") != "Fixes 7 security bugs.|Faster tabs" || n.URL != "https://example.test/notes" {
		t.Errorf("notes %+v", n)
	}
	for line, want := range map[string][2]float64{"  ██████  12.5 MB / 80.0 MB": {12.5, 80}, "1,5 GB / 2,0 GB": {1536, 2048}, "512 KB / 1 MB": {.5, 1}} {
		got, tot, ok := DownloadSizes(line)
		if !ok || got != want[0] || tot != want[1] {
			t.Errorf("%q: %v %v %v", line, got, tot, ok)
		}
	}
	if _, _, ok := DownloadSizes("Installing…"); ok {
		t.Error("no sizes")
	}
}

func TestDescribe(t *testing.T) {
	info, reboot := Describe(int(int32(-1978335226)), "Installer failed with exit code: 1603\nInstaller log is available at: C:\\Users\\a\\AppData\\Local\\Temp\\WinGet\\x.log", "Acme", true)
	if reboot || info.Code != "0x8A150006" || info.ICode != "1603" || !strings.Contains(info.Msg, "Acme's own installer failed") ||
		info.Log == "" || !info.Interactive {
		t.Errorf("msi failure %+v", info)
	}
	info, _ = Describe(int(int32(-1978334974)), "", "Acme", true)
	if info.Msg != failBusy {
		t.Errorf("busy %+v", info)
	}
	if !busyInstall(int(int32(-1978334974)), "") || !busyInstall(1, "Installer failed with exit code: 1618") || busyInstall(0, "") {
		t.Error("busy detection")
	}
	_, reboot = Describe(1, "Installer failed with exit code: 3010", "Acme", true)
	if !reboot {
		t.Error("3010 means installed, restart to finish")
	}
	info, _ = Describe(int(int32(-1978335212)), "", "Acme", true)
	if info.Msg != "winget can't find this package anymore." || info.Interactive {
		t.Errorf("not found %+v", info)
	}
}

const wuOut = `{"err":null,"updates":[{"id":"a1","title":"2026-11 Cumulative Update for Windows 11 (KB5072033)","kb":["5072033"],"cats":["Security Updates"],"mb":412.3,"reboot":true,"browse":false,"sev":"Critical","desc":"Fixes things."},
{"id":"a2","title":"2026-11 Cumulative Update Preview (KB5072590)","kb":["5072590"],"cats":["Updates"],"mb":420,"reboot":true,"browse":false,"sev":null,"desc":""},
{"id":"a3","title":"9NRZT3Q9R3DL-Microsoft.Servicing","kb":[],"cats":"Updates","mb":18,"reboot":false,"browse":false,"sev":"","desc":""}],
"hist":[{"t":"October cumulative update","d":"2026-10-15T10:00:00Z","rc":2,"hr":0},{"t":"October cumulative update","d":"2026-10-15T10:00:30Z","rc":2,"hr":0},{"t":"Preview","d":"2026-09-25T10:00:00Z","rc":4,"hr":-2145124322}],
"reboot":false,"pause":"2026-12-20T00:00:00Z","mpMode":"Normal","sig":"1.441.212.0","sigDate":"2026-12-05T08:00:00Z","av":{"n":"Windows Defender"},"build":"26200.7019","ver":"25H2","prod":"Windows 10 Pro"}`

func TestParseWU(t *testing.T) {
	w, err := ParseWU("WARNING: x\n" + wuOut)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Updates) != 3 || w.Updates[0].Cat != "security" || w.Updates[0].KB != "KB5072033" || !w.Updates[0].Admin {
		t.Fatalf("updates %+v", w.Updates)
	}
	if !w.Updates[1].Optional || w.Updates[1].Cat != "windows" || w.Updates[2].Name != "Microsoft.Servicing" {
		t.Errorf("optional and titles %+v", w.Updates[1:])
	}
	if len(w.History) != 2 || w.History[1].OK || w.History[1].Code != "0x8024001E" {
		t.Errorf("history: deduplicated, failures with their code %+v", w.History)
	}
	if w.Product != "Windows 11 Pro" || !w.Defender.On || w.Pause.IsZero() || len(w.Defender.Others) != 0 {
		t.Errorf("state %+v", w)
	}
	if _, err := ParseWU(`{"err":-2145107924}`); err == nil || !strings.Contains(err.Error(), "0x8024402C") {
		t.Errorf("a failed search is an error, never no updates: %v", err)
	}
	for mode, on := range map[string]bool{"Normal": true, "ejecución normal": true, "Passive mode": false, "Modo pasivo": false, "Not running": false, "": false} {
		if DefenderRunning(mode) != on {
			t.Errorf("DefenderRunning(%q)", mode)
		}
	}
	var r core.UpdResult
	ParseWUInstall("RESULT|2|1", &r)
	if r.St != "done" || !r.Reboot {
		t.Errorf("%+v", r)
	}
	ParseWUInstall("RESULT|none", &r)
	if r.St != "fail" {
		t.Errorf("%+v", r)
	}
}

type recs struct{ a []core.Activity }

func (r *recs) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.a = append(r.a, a)
	return 1, nil
}

func fakeService(t *testing.T) *Service {
	s := New(t.TempDir(), nil)
	s.Look = func(n string) (string, error) {
		switch n {
		case "winget", "python3", "node", "npm", "git":
			return "/bin/" + n, nil
		case "py": // Windows' Python launcher
			return "/bin/python3", nil
		}
		return "", errors.New("missing")
	}
	return s
}

func TestInstallWingetRetriesWhenBusy(t *testing.T) {
	old := busyWait
	busyWait = time.Millisecond
	defer func() { busyWait = old }()
	s := fakeService(t)
	rec := &recs{}
	s.Rec = rec
	calls := 0
	var args []string
	s.Stream = func(ctx context.Context, on func(string), name string, a ...string) (int, string, error) {
		calls++
		args = a
		if calls == 1 {
			return int(int32(-1978334974)), "Another installation is in progress", nil
		}
		on("  ██  20.0 MB / 40.0 MB")
		on("Starting package install...")
		return 0, "Successfully installed", nil
	}
	var seen []core.UpdProgress
	r := s.Install(context.Background(), core.UpdItem{ID: "7zip.7zip", WID: "7zip.7zip", Kind: "winget", Name: "7-Zip", To: "25.01", Source: "winget"}, false,
		func(p core.UpdProgress) { seen = append(seen, p) })
	if r.St != "done" || calls != 2 {
		t.Fatalf("%+v after %d runs", r, calls)
	}
	if strings.Join(args, " ") != "upgrade --id 7zip.7zip --exact --silent --accept-package-agreements --accept-source-agreements --disable-interactivity --source winget" {
		t.Errorf("args %v", args)
	}
	wait, down, inst := false, false, false
	for _, p := range seen {
		wait = wait || p.Wait
		down = down || (p.St == "down" && p.P == .5 && p.MB == 40)
		inst = inst || p.St == "inst"
	}
	if !wait || !down || !inst {
		t.Errorf("progress %+v", seen)
	}
	if len(rec.a) != 1 || rec.a[0].Title != "7-Zip updated" || rec.a[0].Summary != "To version 25.01." {
		t.Errorf("recorded %+v", rec.a)
	}

	// A failure says why, and is recorded too.
	s.Stream = func(ctx context.Context, on func(string), name string, a ...string) (int, string, error) {
		args = a
		return int(int32(-1978335226)), "Installer failed with exit code: 1603", nil
	}
	r = s.Install(context.Background(), core.UpdItem{WID: "x.y", Kind: "winget", Name: "Acme"}, true, nil)
	if r.St != "fail" || r.Info == nil || !strings.Contains(r.Msg, "Acme's own installer") || !strings.Contains(strings.Join(args, " "), "--interactive") {
		t.Errorf("fail %+v %v", r, args)
	}
	if last := rec.a[len(rec.a)-1]; last.Outcome != core.OutcomeFailed || !strings.Contains(last.Details, "0x8A150006") {
		t.Errorf("recorded %+v", last)
	}
	// Windows Update without administrator rights waits for them.
	if r := s.Install(context.Background(), core.UpdItem{Kind: "wu"}, false, nil); r.St != "fail" {
		t.Errorf("no Windows here: %+v", r)
	}
}

func TestScanAppsAndDev(t *testing.T) {
	s := fakeService(t)
	s.Run = func(ctx context.Context, name string, a ...string) (int, string, error) {
		j := strings.Join(a, " ")
		switch {
		case strings.HasPrefix(j, "upgrade"):
			return 0, upgradeOut, nil
		case strings.HasPrefix(j, "list"):
			return 0, listOut, nil
		case strings.HasPrefix(j, "pin list"):
			return 0, pinOut, nil
		case name == "/bin/python3" && j == "--version":
			return 0, "Python 3.13.1\n", nil
		case name == "/bin/python3":
			return 0, `[{"name":"pip","version":"26.1","latest_version":"26.3","latest_filetype":"wheel"}]`, nil
		case name == "/bin/node":
			return 0, "v24.19.0\n", nil
		case name == "/bin/npm":
			return 1, `{"typescript":{"current":"5.9.3","wanted":"5.9.3","latest":"6.0.2"}}`, nil
		case name == "/bin/git":
			return 0, "git version 2.56.0.windows.1\n", nil
		}
		return 1, "", nil
	}
	a, err := s.ScanApps(context.Background(), func(float64, string) {})
	if err != nil || len(a.Items) != 7 || a.At.IsZero() {
		t.Fatalf("%v %+v", err, a)
	}
	d, err := s.ScanDev(context.Background(), func(float64, string) {})
	if err != nil || d.Python != "3.13.1" || len(d.Pip) != 1 || d.Pip[0].To != "26.3" || d.Node != "24.19.0" ||
		len(d.Npm) != 1 || d.Npm[0].To != "6.0.2" || d.Git != "2.56.0.windows.1" {
		t.Fatalf("%v %+v", err, d)
	}
	// Results are kept for the next session.
	s2 := New(s.dir, nil)
	if c := s2.Cached(); c.Apps == nil || len(c.Apps.Items) != 7 || c.Dev == nil || c.Dev.Git == "" {
		t.Errorf("cache %+v", c)
	}
	// No internet: never "up to date".
	s.Run = func(ctx context.Context, name string, a ...string) (int, string, error) {
		return int(int32(-2147012889)), "Failed when searching source: winget\n0x80072ee7 : The server name could not be resolved.", nil
	}
	a, _ = s.ScanApps(context.Background(), func(float64, string) {})
	if a.Failed != "offline" {
		t.Errorf("offline %+v", a)
	}
	// No winget at all.
	s.Look = func(string) (string, error) { return "", errors.New("no") }
	if a, _ := s.ScanApps(context.Background(), func(float64, string) {}); a.Winget {
		t.Error("no winget")
	}
	if _, err := s.ScanWindows(context.Background(), func(float64, string) {}); err != ErrWindowsOnly {
		t.Errorf("windows only: %v", err)
	}
}

func TestSettingsKept(t *testing.T) {
	s := fakeService(t)
	told := 0
	s.OnSchedule = func(core.UpdSchedule) error { told++; return nil }
	if sc := s.Schedule(); sc.On || sc.Freq != "week" || sc.Day != 6 || !sc.Inc["apps"] || sc.Inc["dev"] {
		t.Errorf("StellarHub's defaults %+v", sc)
	}
	sc := s.Schedule()
	sc.On, sc.Exclude = true, []string{"Spotify"}
	if err := s.SaveSchedule(sc); err != nil || told != 1 {
		t.Fatal(err)
	}
	_ = s.Ignore("Google.Chrome", "131.0.6778.109")
	s2 := New(s.dir, nil)
	if got := s2.Schedule(); !got.On || got.Exclude[0] != "Spotify" {
		t.Errorf("schedule %+v", got)
	}
	if s2.Ignored()["Google.Chrome"] != "131.0.6778.109" {
		t.Error("ignored versions are kept")
	}
	_ = s2.Unignore("Google.Chrome")
	if len(New(s.dir, nil).Ignored()) != 0 {
		t.Error("unignore")
	}
	if _, err := s.SetPause(context.Background(), 1); err != ErrWindowsOnly {
		t.Errorf("pause off Windows: %v", err)
	}
	if PkgCommand("npm", []string{"typescript"}) != "npm install -g typescript@latest" || PkgCommand("pip", []string{"pip", "rich"}) != "python -m pip install -U pip rich" {
		t.Error("package commands")
	}
}

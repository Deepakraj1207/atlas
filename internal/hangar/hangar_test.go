package hangar

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/updater"
)

func TestCatalogIsStellarHubs(t *testing.T) {
	if len(Catalog) != 155 {
		t.Errorf("%d apps", len(Catalog))
	}
	seen := map[string]bool{}
	for i, a := range Catalog {
		if !IDRE.MatchString(a.ID) || seen[a.ID] || a.Name == "" || a.Desc == "" || CatName(a.Cat) == "" {
			t.Errorf("entry %d: %+v", i, a)
		}
		seen[a.ID] = true
	}
	// Share codes number apps by position: these must never move.
	for id, n := range map[string]int{"Google.Chrome": 0, "Mozilla.Firefox": 1, "Microsoft.DotNet.AspNetCore.8": 154} {
		if byID[id] != n {
			t.Errorf("%s is at %d, not %d", id, byID[id], n)
		}
	}
	if a, _ := Find("9MV0B5HZVK9Z"); a.Source() != "msstore" {
		t.Error("Store product IDs install from the Store")
	}
	if len(Kits) != 8 {
		t.Errorf("%d kits", len(Kits))
	}
	for _, k := range Kits {
		if len(k.KitApps()) != len(k.Apps) {
			t.Errorf("kit %s names an app the catalog doesn't have", k.ID)
		}
	}
}

func TestShareCodesMatchStellarHub(t *testing.T) {
	// Codes made by StellarHub's own kitCode.
	cases := []struct {
		name string
		ids  []core.HangarApp
		code string
	}{
		{"My kit", []core.HangarApp{{ID: "Google.Chrome"}, {ID: "7zip.7zip"}, {ID: "Microsoft.DotNet.AspNetCore.8"}, {ID: "9MV0B5HZVK9Z"}},
			"HG1.AQAAAAAAAAEAAAAAgAAAAAAAAAQ.eyJuIjoiTXkga2l0In0"},
		{"", []core.HangarApp{{ID: "Mozilla.Firefox"}}, "HG1.Ag"},
		{"Ünïcode & <tags>", []core.HangarApp{{ID: "VideoLAN.VLC"}, {ID: "Foo.Bar", Name: "Foo Bar"}, {ID: "Rainmeter.Rainmeter", Name: "Rainmeter"}},
			"HG1.AAAQ.eyJuIjoiw5xuw69jb2RlICYgPHRhZ3M-IiwieCI6W1siRm9vLkJhciIsIkZvbyBCYXIiXSxbIlJhaW5tZXRlci5SYWlubWV0ZXIiLCJSYWlubWV0ZXIiXV19"},
	}
	for _, c := range cases {
		if got := KitCode(c.name, c.ids); got != c.code {
			t.Errorf("%q: %s\nwant %s", c.name, got, c.code)
		}
		name, apps, ok := ParseCode("Here you go: " + c.code + " ")
		if !ok || name != c.name || len(apps) != len(c.ids) {
			t.Errorf("parse %q: %v %q %+v", c.code, ok, name, apps)
		}
	}
	_, apps, _ := ParseCode(cases[2].code)
	if apps[1].Name != "Foo Bar" || apps[1].Source != "winget" || apps[0].Pub != "VideoLAN" {
		t.Errorf("apps outside the catalog keep their name: %+v", apps)
	}
	for _, bad := range []string{"", "hello", "HG1.", "HG1.!!", "HG1.AAAQ.bm90IGpzb24"} {
		if _, _, ok := ParseCode(bad); ok {
			t.Errorf("%q isn't a code", bad)
		}
	}
}

func TestCleanKit(t *testing.T) {
	name, apps, ok := CleanKit([]byte(`{"format":"stellarhub-hangar-kit","name":"  Work   PC ","apps":["Git.Git",{"id":"git.git"},{"id":"bad id"},{"id":"9NBLGGH4NNS1","name":"App Installer"},{"id":"Foo.Bar","source":"weird"}]}`))
	if !ok || name != "Work PC" || len(apps) != 3 || apps[1].Source != "msstore" || apps[2].Source != "winget" || apps[0].Name != "Git.Git" {
		t.Errorf("%v %q %+v", ok, name, apps)
	}
	if _, apps, ok := CleanKit([]byte(`["7zip.7zip"]`)); !ok || len(apps) != 1 {
		t.Error("a plain list of IDs is a kit")
	}
	for _, bad := range []string{`{}`, `[]`, `"x"`, `{"apps":[1,2]}`, `not json`} {
		if _, _, ok := CleanKit([]byte(bad)); ok {
			t.Errorf("%s isn't a kit", bad)
		}
	}
}

func TestMatchInstalled(t *testing.T) {
	apps := []App{{ID: "7zip.7zip", Name: "7-Zip"}, {ID: "Python.Python.3.13", Name: "Python 3.13"}, {ID: "Valve.Steam", Name: "Steam"},
		{ID: "VideoLAN.VLC", Name: "VLC media player"}, {ID: "Notepad++.Notepad++", Name: "Notepad++"}}
	rows := [][2]string{{"7-Zip 24.08 (x64)", `ARP\Machine\X64\7-Zip`}, {"Python 3.12.4 (64-bit)", "Python.Python.3.12"},
		{"Steam", `ARP\Machine\X86\Steam`}, {"VLC media pl…", "videolan.vlc"}}
	got := strings.Join(MatchInstalled(apps, rows), " ")
	if got != "7zip.7zip Valve.Steam VideoLAN.VLC" {
		t.Errorf("got %q", got)
	}
}

// fake runs winget answers from a table: the first matching key of args.
type fake struct {
	calls   [][]string
	answers func(args []string) (int, string)
}

func newSvc(t *testing.T, f *fake) *Service {
	t.Helper()
	w := updater.New(t.TempDir(), nil)
	w.Look = func(n string) (string, error) {
		if n == "winget" {
			return "/bin/winget", nil
		}
		return "", errors.New("missing")
	}
	run := func(ctx context.Context, name string, args ...string) (int, string, error) {
		f.calls = append(f.calls, args)
		c, out := f.answers(args)
		return c, out, ctx.Err()
	}
	w.Run = run
	w.Stream = func(ctx context.Context, onText func(string), name string, args ...string) (int, string, error) {
		c, out, err := run(ctx, name, args...)
		for _, l := range strings.Split(out, "\n") {
			onText(l)
		}
		return c, out, err
	}
	s := New(t.TempDir(), w)
	s.Now = func() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC) }
	s.ExportDir = t.TempDir()
	return s
}

const listOut = `Name                 Id                    Version   Source
-----------------------------------------------------------------
Google Chrome        Google.Chrome         131.0     winget
7-Zip 24.08 (x64)    ARP\Machine\X64\7-Zip 24.08
`

const searchOut = `Name               Id                       Version   Match         Source
---------------------------------------------------------------------------
Firefox ESR        Mozilla.Firefox.ESR      140.5.0   Tag: firefox  winget
Firefox            9NZVDKPMR9RD             Unknown                 msstore
Google Chrome      Google.Chrome            131.0                   winget
`

func TestScanAndSearch(t *testing.T) {
	f := &fake{answers: func(a []string) (int, string) {
		switch a[0] {
		case "list":
			return 0, listOut
		case "search":
			return 0, searchOut
		}
		return 1, ""
	}}
	s := newSvc(t, f)
	if s.Cached() != nil {
		t.Error("nothing kept yet")
	}
	r, err := s.ScanInstalled(context.Background())
	if err != nil || !r.Winget || strings.Join(r.Installed, " ") != "Google.Chrome 7zip.7zip" {
		t.Fatalf("%v %+v", err, r)
	}
	if c := s.Cached(); c == nil || len(c.IDs) != 2 {
		t.Errorf("kept %+v", c)
	}
	res, err := s.Search(context.Background(), "  fire   fox ")
	if err != nil || res.Q != "fire fox" || len(res.Items) != 3 {
		t.Fatalf("%v %+v", err, res)
	}
	if it := res.Items[1]; it.Source != "msstore" || it.Version != "" || it.Name != "Firefox" {
		t.Errorf("store row %+v", it)
	}
	if !res.Items[2].Installed || res.Items[0].Installed {
		t.Errorf("installed marks %+v", res.Items)
	}
	if res, _ := s.Search(context.Background(), "f"); len(res.Items) != 0 {
		t.Error("one letter isn't searched")
	}
}

func TestInstall(t *testing.T) {
	var answer func(a []string) (int, string)
	f := &fake{answers: func(a []string) (int, string) { return answer(a) }}
	s := newSvc(t, f)
	rec := &recorder{}
	s.Rec = rec
	var prog []core.UpdProgress
	report := func(p core.UpdProgress) { prog = append(prog, p) }
	firefox := core.HangarApp{ID: "Mozilla.Firefox"}

	// Silent, skipping what is installed, for everyone.
	answer = func(a []string) (int, string) {
		return 0, "Downloading https://x/y.exe\n  12.0 MB / 60.0 MB\nStarting package install...\nSuccessfully installed"
	}
	r := s.Install(context.Background(), firefox, core.HangarOpts{Scope: "machine", Skip: true}, "run1", false, report)
	if r.St != "done" || r.MB != 60 {
		t.Fatalf("%+v", r)
	}
	want := "install --id Mozilla.Firefox --exact --source winget --silent --accept-package-agreements --accept-source-agreements --disable-interactivity --no-upgrade --scope machine"
	if got := strings.Join(f.calls[0], " "); got != want {
		t.Errorf("command\n%s\nwant\n%s", got, want)
	}
	sawInst := false
	for _, p := range prog {
		sawInst = sawInst || p.St == "inst"
	}
	if !sawInst {
		t.Error("the install phase is reported")
	}

	// No installer for that scope: installed the package's own way.
	f.calls = nil
	answer = func(a []string) (int, string) {
		if strings.Contains(strings.Join(a, " "), "--scope") {
			return int(int32(-1978335216)), "No applicable installer found" // 0x8A150010
		}
		return 0, "Successfully installed"
	}
	r = s.Install(context.Background(), core.HangarApp{ID: "Valve.Steam"}, core.HangarOpts{Scope: "user", Skip: true}, "run1", false, nil)
	if r.St != "done" || r.Msg != "This app only installs for all users." || len(f.calls) != 2 {
		t.Errorf("scope fallback %+v %v", r, f.calls)
	}

	// Already installed, up to date, failed.
	for _, c := range []struct {
		code uint32
		st   string
	}{{0x8A150061, "skip"}, {0x8A15002B, "skip"}, {0x8A150101, "fail"}} {
		code, st := c.code, c.st
		answer = func(a []string) (int, string) { return int(int32(code)), "Installer failed with exit code: 1603" }
		r = s.Install(context.Background(), core.HangarApp{ID: "VideoLAN.VLC"}, core.HangarOpts{}, "run2", false, nil)
		if r.St != st {
			t.Errorf("%#x: %+v", code, r)
		}
		if st == "fail" && (r.Info == nil || r.Msg == "") {
			t.Errorf("a failure says why: %+v", r)
		}
	}

	// Store apps are always per user: no scope.
	f.calls = nil
	answer = func(a []string) (int, string) { return 0, "Successfully installed" }
	s.Install(context.Background(), core.HangarApp{ID: "9MV0B5HZVK9Z"}, core.HangarOpts{Scope: "machine"}, "run3", true, nil)
	if got := strings.Join(f.calls[0], " "); strings.Contains(got, "--scope") || !strings.Contains(got, "--source msstore --interactive") || strings.Contains(got, "--no-upgrade") {
		t.Errorf("store command %s", got)
	}

	// Cancelled: not in the history.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := s.Install(ctx, core.HangarApp{ID: "Zoom.Zoom"}, core.HangarOpts{}, "run4", false, nil); r.St != "cancel" {
		t.Errorf("cancel %+v", r)
	}

	h := s.History()
	if len(h) != 3 || h[0].Run != "run3" || h[2].Run != "run1" || len(h[2].Items) != 2 || h[2].Scope != "machine" || len(h[1].Items) != 1 {
		t.Fatalf("history %+v", h)
	}
	if h[1].Items[0].St != "fail" {
		t.Errorf("the last result for an app replaces the earlier one: %+v", h[1].Items)
	}
	if rec.n["hangar.install"] != 4 {
		t.Errorf("recorded %v", rec.n)
	}
	old, err := s.ClearHistory()
	if err != nil || len(old) != 3 || len(s.History()) != 0 {
		t.Fatal("clear")
	}
	if s.RestoreHistory(old); len(s.History()) != 3 {
		t.Error("undo")
	}
}

type recorder struct{ n map[string]int }

func (r *recorder) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	if r.n == nil {
		r.n = map[string]int{}
	}
	r.n[a.Kind]++
	return 1, nil
}

func TestPrefsAndKitFiles(t *testing.T) {
	s := newSvc(t, &fake{answers: func([]string) (int, string) { return 0, "" }})
	if p := s.Prefs(); !p.Opts.Skip || len(p.Sel) != 0 {
		t.Errorf("defaults %+v", p)
	}
	p := core.HangarPrefs{Sel: []core.HangarApp{{ID: "Git.Git"}, {ID: "Foo.Bar", Name: "Foo"}}, Opts: core.HangarOpts{Scope: "user"},
		Kits: []core.HangarKit{{ID: "k1", Name: "Mine", Apps: []core.HangarApp{{ID: "Git.Git", Name: "Git"}}}}}
	if err := s.SavePrefs(p); err != nil {
		t.Fatal(err)
	}
	got := s.Prefs()
	if got.Opts.Skip || got.Opts.Scope != "user" || got.Sel[0].Name != "Git" || got.Sel[1].Source != "winget" || got.Kits[0].Name != "Mine" {
		t.Errorf("kept %+v", got)
	}
	k := core.HangarKit{Name: "A/B: kit", Apps: []core.HangarApp{{ID: "Git.Git", Name: "Git", Source: "winget"}}}
	path, err := s.ExportKit(k)
	if err != nil || filepath.Base(path) != "AB kit.json" {
		t.Fatalf("%v %s", err, path)
	}
	path2, _ := s.ExportKit(k)
	if filepath.Base(path2) != "AB kit (2).json" {
		t.Errorf("never over another file: %s", path2)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"format": "stellarhub-hangar-kit"`) || !strings.Contains(string(b), `"created": "2026-12-06"`) {
		t.Errorf("file %s", b)
	}
	in, err := s.ImportKit(`"` + path + `"`)
	if err != nil || in.Name != "A/B: kit" || len(in.Apps) != 1 {
		t.Errorf("import %v %+v", err, in)
	}
	bad := filepath.Join(t.TempDir(), "x.json")
	_ = os.WriteFile(bad, []byte(`{"hello":1}`), 0o644)
	if _, err := s.ImportKit(bad); !errors.Is(err, ErrNotAKit) {
		t.Errorf("not a kit: %v", err)
	}
	if _, err := s.ImportKit(filepath.Join(t.TempDir(), "none.json")); err == nil {
		t.Error("missing file")
	}
	if _, err := s.ExportKit(core.HangarKit{Name: "x"}); err == nil {
		t.Error("an empty kit isn't saved")
	}
}

func TestNoWinget(t *testing.T) {
	s := newSvc(t, &fake{answers: func([]string) (int, string) { return 0, "" }})
	s.W.Look = func(string) (string, error) { return "", errors.New("no") }
	if r, _ := s.ScanInstalled(context.Background()); r.Winget {
		t.Error("scan")
	}
	if r, _ := s.Search(context.Background(), "firefox"); r.Winget {
		t.Error("search")
	}
	if r := s.Install(context.Background(), core.HangarApp{ID: "Git.Git"}, core.HangarOpts{}, "r", false, nil); r.St != "fail" || !strings.Contains(r.Msg, "App Installer") {
		t.Errorf("install %+v", r)
	}
	if st := s.Status(context.Background()); st.Winget {
		t.Error("status")
	}
}

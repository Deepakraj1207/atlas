package autopilot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
	"github.com/deepakraj1207/atlas/internal/updater"
	"github.com/deepakraj1207/atlas/internal/winps"
)

type actResult struct {
	kind, text string // kind: ok, skip, decide, bad
	gb         float64
	upd        int
}

func ok(t string) actResult   { return actResult{kind: "ok", text: t} }
func skip(t string) actResult { return actResult{kind: "skip", text: t} }
func bad(t string) actResult  { return actResult{kind: "bad", text: t} }

const needAdmin = "skipped: needs ATLAS running as administrator"

// cleanMap is which cleanup categories each of StellarHub's choices means
// (its CLEAN_MAP).
var cleanMap = map[string][]string{
	"Windows temporary files": {"win_temp"}, "User temporary files": {"user_temp"},
	"Browser caches": {"chrome", "edge", "brave", "opera", "firefox"}, "Thumbnails": {"thumbs"},
	"Crash dumps": {"dumps"}, "Windows Update leftovers": {"wu_cache"}, "Delivery Optimization": {"do_cache"},
	"Shader caches": {"nvidia"}, "Old logs": nil, "Program leftovers": nil,
}

func cleanIDs(a core.RoutineItem) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range routines.Strs(a.P, "cats") {
		for _, id := range cleanMap[c] {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Power plans Windows ships, and the power mode used where a plan can't
// be set (Modern Standby PCs, Linux).
var (
	powerPlans = map[string]string{"saver": "a1841308-3540-4fab-bc81-f71556f20b4a", "balanced": "381b4222-f694-41f0-9685-ff5bb260df2e",
		"high": "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c", "max": "e9a42b02-d5df-448d-aa00-03f14749eb61"}
	overlay  = map[string]string{"saver": "efficiency", "balanced": "balanced", "high": "best", "max": "best"}
	planDone = map[string]string{"saver": "switched to the power saver plan", "balanced": "switched to the balanced plan",
		"high": "switched to the high performance plan", "max": "switched to the maximum plan"}
	overlayDone = map[string]string{"efficiency": "power mode set to best power efficiency", "balanced": "power mode set to balanced",
		"best": "power mode set to best performance"}
)

// act runs one step (StellarHub's _act).
func (s *Service) act(ctx context.Context, a core.RoutineItem, r core.Routine, attended bool) (res actResult) {
	defer func() {
		if p := recover(); p != nil {
			s.log.Error("routine step", "step", a.K, "panic", p)
			res = bad(fmt.Sprintf("failed: %v", p))
		}
	}()
	p := a.P
	if why := s.unavailable()["a:"+a.K]; why != "" {
		return skip("skipped: " + why)
	}
	if d, _ := routines.Find("a", a.K); d.Admin && !s.d.Elevated && !noAdminNeeded(a) {
		return skip(needAdmin)
	}
	switch a.K {
	case "clean":
		ids := cleanIDs(a)
		if len(ids) == 0 {
			return skip("none of the chosen categories can be cleaned")
		}
		return s.clean(ctx, ids)
	case "recycle":
		res := s.clean(ctx, []string{"recycle"})
		if res.kind == "ok" {
			res.text = core.RecycleBinName() + " emptied (" + n1(res.gb) + " GB)"
		}
		return res
	case "oldDl":
		return s.oldDownloads(ctx, routines.Int(p, "days"), routines.Str(p, "to"))
	case "dupes":
		return s.dupes(ctx, routines.Int(p, "min"))
	case "drvScan":
		sr, err := s.d.Drivers.Search(ctx, nil)
		if err != nil {
			return failure(err)
		}
		return ok(plural(len(sr.Updates), "%d new driver found", "%d new drivers found"))
	case "drvInstall":
		return s.installDrivers(ctx, routines.Str(p, "mode"))
	case "drvBackup":
		return s.backupDrivers(ctx, routines.Int(p, "keep"))
	case "apps", "store":
		return s.updateApps(ctx, a)
	case "winUpd":
		return s.windowsUpdate(ctx, routines.Str(p, "mode"), false)
	case "defender":
		return s.defender(ctx)
	case "restore":
		err := s.d.Optimizer.RestorePoint(ctx, "ATLAS Scheduled Tasks: "+r.Name)
		switch {
		case errors.Is(err, core.ErrNeedsAdmin):
			return skip(needAdmin)
		case err != nil:
			return skip(core.Sentence(err.Error()))
		}
		return ok("restore point created")
	case "sfc":
		kinds := []string{routines.Str(p, "kind")}
		if kinds[0] == "both" {
			kinds = []string{"sfc", "dism"}
		}
		for _, k := range kinds {
			if res := s.repair(ctx, k); res.kind == "bad" {
				return res
			}
		}
		if len(kinds) > 1 {
			return ok("SFC and DISM finished")
		}
		return ok(strings.ToUpper(kinds[0]) + " finished")
	case "net":
		name, args := "ipconfig", []string{"/flushdns"}
		if runtime.GOOS != "windows" {
			name, args = "resolvectl", []string{"flush-caches"}
		}
		if _, err := runOut(ctx, name, args...); err != nil {
			return bad(name + " couldn’t flush the DNS cache")
		}
		return ok("DNS cache flushed")
	case "explorer":
		if res := s.repair(ctx, "explorer"); res.kind == "bad" {
			return res
		}
		return ok("File Explorer restarted")
	case "scanDisk":
		return s.scanDisk(ctx, routines.Str(p, "drive"), routines.Int(p, "gb"))
	case "plan":
		return s.powerPlan(ctx, routines.Str(p, "plan"))
	case "game":
		on := routines.Str(p, "on") != "off"
		if _, err := s.d.Optimizer.SetPerf(ctx, "gameMode", fmt.Sprint(on)); err != nil {
			return failure(err)
		}
		return ok(map[bool]string{true: "Game Mode turned on", false: "Game Mode turned off"}[on])
	case "closeApp":
		return s.closeApp(ctx, routines.Str(p, "app"))
	case "openApp":
		path := strings.Trim(strings.TrimSpace(routines.Str(p, "path")), `"`)
		if _, err := os.Stat(path); path == "" || err != nil {
			return bad("“" + path + "” doesn’t exist")
		}
		if err := s.p.open(path); err != nil {
			return failure(err)
		}
		return ok("opened " + filepath.Base(path))
	case "cmd":
		return s.command(ctx, routines.Str(p, "cmd"))
	case "mute":
		k, t := s.mute(max(routines.Int(p, "min"), 1))
		return actResult{kind: k, text: t}
	case "wait":
		m := max(routines.Int(p, "min"), 1)
		select {
		case <-ctx.Done():
			return skip("Cancelled")
		case <-time.After(time.Duration(m) * time.Minute):
		}
		return ok(fmt.Sprintf("waited %d min", m))
	case "power":
		return s.power(ctx, routines.Str(p, "what"), routines.Int(p, "count"), r)
	}
	return skip("this action isn’t available")
}

func failure(err error) actResult {
	if errors.Is(err, core.ErrNeedsAdmin) {
		return skip(needAdmin)
	}
	return bad("failed: " + core.Sentence(err.Error()))
}

func (s *Service) clean(ctx context.Context, ids []string) actResult {
	res, err := s.d.Junk.Clean(ctx, ids, nil, nil)
	if err != nil {
		return failure(err)
	}
	gb := float64(res.Freed) / (1 << 30)
	out := actResult{kind: "ok", gb: gb, text: n1(gb) + " GB freed"}
	var why []string
	if n := len(res.SkippedAdmin); n > 0 {
		why = append(why, plural(n, "%d category skipped (needs administrator)", "%d categories skipped (need administrator)"))
	}
	if n := len(res.Busy); n > 0 {
		why = append(why, plural(n, "%d skipped because its program is open", "%d skipped because their programs are open"))
	}
	if len(why) > 0 {
		out.kind = "skip"
		out.text += ", " + strings.Join(why, ", ")
	}
	return out
}

// oldDownloads sends files in Downloads that nobody touched for days to
// the Recycle Bin. Never a permanent delete; folders are left alone.
func (s *Service) oldDownloads(ctx context.Context, days int, to string) actResult {
	if to == "quar" {
		return skip("moving downloads to quarantine isn’t in ATLAS yet: choose the " + core.RecycleBinName())
	}
	dir := s.p.downloads()
	home := filepath.Clean(s.d.Home)
	if dir == "" || filepath.Clean(dir) == home || filepath.Dir(filepath.Clean(dir)) == filepath.Clean(dir) {
		return skip("the downloads folder (" + dir + ") isn’t a safe place to clean, so nothing was touched")
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return bad("couldn’t read the downloads folder (" + err.Error() + ")")
	}
	limit := s.now().AddDate(0, 0, -max(days, 1))
	var files []core.StorageFile
	for _, e := range ents {
		if !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(limit) {
			continue
		}
		files = append(files, core.StorageFile{Path: filepath.Join(dir, e.Name()), Name: e.Name(), Size: info.Size(), Mod: info.ModTime()})
	}
	if len(files) == 0 {
		return ok("no downloads that old")
	}
	tr := s.d.Storage.Trash(ctx, core.StorageTrashRequest{Files: files})
	gb := float64(tr.Freed) / (1 << 30)
	text := plural(len(tr.Done), "%d old download sent to the ", "%d old downloads sent to the ") + core.RecycleBinName()
	if len(tr.NoBin)+len(tr.Failed) > 0 {
		return actResult{kind: "skip", gb: gb, text: text + fmt.Sprintf(", %d left alone (they can’t go to the %s)", len(tr.NoBin)+len(tr.Failed), core.RecycleBinName())}
	}
	return actResult{kind: "ok", gb: gb, text: text}
}

func systemRoot(home string) string {
	if runtime.GOOS == "windows" {
		d := os.Getenv("SystemDrive")
		if d == "" {
			d = "C:"
		}
		return d + `\`
	}
	return home
}

func (s *Service) dupes(ctx context.Context, minMB int) actResult {
	minMB = max(minMB, 1)
	sc, err := s.d.Storage.Scan(ctx, systemRoot(s.d.Home), nil)
	if err != nil {
		return failure(err)
	}
	res, err := s.d.Storage.Duplicates(ctx, sc.FilesFrom(int64(minMB)<<20), minMB, nil)
	if err != nil {
		return failure(err)
	}
	if res.Wasted > 0 {
		return ok(fmt.Sprintf("%d groups of duplicates found, %s GB repeated", len(res.Groups), n1(float64(res.Wasted)/(1<<30))))
	}
	return ok(fmt.Sprintf("%d groups of duplicates found", len(res.Groups)))
}

func (s *Service) installDrivers(ctx context.Context, mode string) actResult {
	sr, err := s.d.Drivers.Search(ctx, nil)
	if err != nil {
		return failure(err)
	}
	if len(sr.Updates) == 0 {
		return ok("no new drivers")
	}
	if mode == "" || mode == "ask" {
		return actResult{kind: "decide", text: plural(len(sr.Updates), "%d new driver is waiting for your approval in Driver Updater",
			"%d new drivers are waiting for your approval in Driver Updater")}
	}
	var ids []string
	for _, u := range sr.Updates {
		if u.Risky() || (mode == "rec" && !u.Preselect) {
			continue
		}
		ids = append(ids, u.ID)
	}
	if len(ids) == 0 {
		return skip("none of the new drivers is safe to install without you: choose them in Driver Updater")
	}
	out, err := s.d.Drivers.Install(ctx, ids, nil)
	if err != nil {
		return failure(err)
	}
	n := 0
	for _, x := range out.Results {
		if x.OK {
			n++
		}
	}
	kind := "ok"
	if n != len(ids) {
		kind = "skip"
	}
	return actResult{kind: kind, upd: n, text: fmt.Sprintf("%d of %d drivers installed", n, len(ids))}
}

func (s *Service) backupDrivers(ctx context.Context, keep int) actResult {
	if _, err := s.d.Drivers.Export(ctx, "", nil); err != nil {
		return failure(err)
	}
	bs := s.d.Drivers.Backups()
	sort.Slice(bs, func(i, j int) bool { return bs[i].Date.After(bs[j].Date) })
	keep = max(keep, 1)
	if len(bs) <= keep {
		return ok("drivers backed up")
	}
	n := 0
	for _, b := range bs[keep:] {
		if res, err := s.d.Drivers.DeleteBackup(ctx, b.Path); err == nil && res.OK {
			n++
		}
	}
	return ok(plural(n, "drivers backed up, %d old copy sent to the ", "drivers backed up, %d old copies sent to the ") + core.RecycleBinName())
}

// runJob runs steps without a terminal: their output goes to the log.
// Steps that would ask for your password are left for you.
func runJob(newJob func([]core.UpdateStep) core.TerminalJob, steps []core.UpdateStep) ([]core.StepResult, int, error) {
	var ready []core.UpdateStep
	asks := 0
	for _, st := range steps {
		switch {
		case st.Blocked != "":
		case st.Elevation == core.ElevationSudo || st.Elevation == core.ElevationPolkit:
			asks++
		default:
			ready = append(ready, st)
		}
	}
	if len(ready) == 0 {
		return nil, asks, nil
	}
	j := newJob(ready)
	var out bytes.Buffer
	j.SetStdin(strings.NewReader(""))
	j.SetStdout(&out)
	j.SetStderr(&out)
	err := j.Run()
	return j.Results(), asks, err
}

// skipped: the update is one of the apps never touched.
func skipped(u core.Update, skip []string) bool {
	for _, n := range skip {
		if strings.EqualFold(n, u.Name) || strings.EqualFold(n, u.PackageID) || strings.EqualFold(n, updater.DisplayName(u.Name)) {
			return true
		}
	}
	return false
}

func (s *Service) updateApps(ctx context.Context, a core.RoutineItem) actResult {
	scope := routines.Str(a.P, "scope")
	if a.K == "apps" && scope == "sec" {
		if runtime.GOOS != "windows" {
			return skip("security-only updates are a Windows Update choice; choose “All” to update your system")
		}
		return s.windowsUpdate(ctx, "install", true)
	}
	chk, err := s.d.Updates.Check(ctx, nil)
	if err != nil && len(chk.Updates) == 0 {
		return failure(err)
	}
	var items []core.Update
	want := strings.Split(strings.ToLower(routines.Str(a.P, "list")), ",")
	// cats and skip are set by Program Updater's Schedule tab: the groups
	// it includes and the apps it never touches.
	var cats map[string]bool
	if c := routines.Str(a.P, "cats"); c != "" {
		cats = map[string]bool{}
		for _, k := range strings.Split(c, ",") {
			cats[strings.TrimSpace(k)] = true
		}
	}
	skip := routines.SkipList(a.P)
	for _, u := range chk.Updates {
		if u.Held || skipped(u, skip) {
			continue
		}
		if cats != nil && !cats[updater.Category(u.PackageID, u.Origin)] {
			continue
		}
		if a.K == "store" && !strings.EqualFold(u.Origin, "msstore") {
			continue
		}
		if a.K == "apps" && scope == "list" {
			hit := false
			for _, w := range want {
				if w = strings.TrimSpace(w); w != "" && strings.Contains(strings.ToLower(u.Name), w) {
					hit = true
				}
			}
			if !hit {
				continue
			}
		}
		items = append(items, u)
	}
	if len(items) == 0 {
		return ok("everything is already up to date")
	}
	results, asks, err := runJob(s.d.Updates.NewJob, s.d.Updates.Plan(items))
	if len(results) > 0 {
		if _, rerr := s.d.Updates.RecordResults(context.WithoutCancel(ctx), results); rerr != nil {
			s.log.Error("record update results", "error", rerr)
		}
	}
	done := 0
	for _, r := range results {
		if r.Status == core.StepDone {
			done += max(len(r.Step.Updates), 1)
		}
	}
	text := fmt.Sprintf("%d of %d apps updated", done, len(items))
	if asks > 0 {
		text += ", the rest need your password: update them in Program Updater"
	}
	if err != nil && done == 0 {
		return bad(text + " (" + core.Sentence(err.Error()) + ")")
	}
	kind := "ok"
	if done < len(items) {
		kind = "skip"
	}
	return actResult{kind: kind, upd: done, text: text}
}

// Windows Update through its own COM interface. "Only check" only reads.
const (
	wuSearch = `$s=New-Object -ComObject Microsoft.Update.Session;` +
		`$r=$s.CreateUpdateSearcher().Search("IsInstalled=0 and Type='Software' and IsHidden=0");`
	wuSecurity = `$sec='0FA1201D-4330-4FA8-8AE9-B877473B6441';`
	wuCount    = wuSearch + `$n=0;foreach($u in $r.Updates){if($want -ne '1' -or ($u.Categories|?{$_.CategoryID -eq $sec})){$n++}};$n`
	wuInstall  = wuSearch + `$c=New-Object -ComObject Microsoft.Update.UpdateColl;` +
		`foreach($u in $r.Updates){if($want -ne '1' -or ($u.Categories|?{$_.CategoryID -eq $sec})){if(-not $u.EulaAccepted){$u.AcceptEula()};[void]$c.Add($u)}};` +
		`if($c.Count -eq 0){'0 0 False';exit};$d=$s.CreateUpdateDownloader();$d.Updates=$c;[void]$d.Download();` +
		`$i=$s.CreateUpdateInstaller();$i.Updates=$c;$x=$i.Install();$ok=0;for($k=0;$k -lt $c.Count;$k++){if($x.GetUpdateResult($k).ResultCode -eq 2){$ok++}};` +
		`"$ok $($c.Count) $($x.RebootRequired)"`
)

func (s *Service) windowsUpdate(ctx context.Context, mode string, security bool) actResult {
	sec := "0"
	if security {
		sec = "1"
	}
	pre := wuSecurity + "$want='" + sec + "';"
	if mode == "" || mode == "search" || mode == "download" {
		out, err := winps.Run(ctx, pre+wuCount)
		if err != nil {
			return failure(err)
		}
		var n int
		fmt.Sscan(strings.TrimSpace(string(out)), &n)
		t := plural(n, "%d Windows update available", "%d Windows updates available")
		if mode == "download" {
			t += " (downloading on its own isn’t available: choose “Install”)"
		}
		return ok(t)
	}
	if !s.d.Elevated {
		return skip(needAdmin)
	}
	out, err := winps.Run(ctx, pre+wuInstall)
	if err != nil {
		return failure(err)
	}
	var done, total int
	var reboot string
	fmt.Sscan(strings.TrimSpace(string(out)), &done, &total, &reboot)
	if total == 0 {
		return ok("Windows is up to date")
	}
	t := fmt.Sprintf("%d of %d Windows updates installed", done, total)
	if strings.EqualFold(reboot, "True") {
		t += "; restart to finish"
	}
	kind := "ok"
	if done < total {
		kind = "skip"
	}
	return actResult{kind: kind, upd: done, text: t}
}

func (s *Service) defender(ctx context.Context) actResult {
	exe := filepath.Join(os.Getenv("ProgramFiles"), "Windows Defender", "MpCmdRun.exe")
	if _, err := os.Stat(exe); err != nil {
		return skip("Defender isn’t active (another antivirus protects the PC)")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-SignatureUpdate")
	hide(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return bad("Defender couldn’t update: " + firstLine(string(out)))
	}
	return ok("Defender definitions updated")
}

// repair runs one of Super Optimizer's repairs and records it there.
func (s *Service) repair(ctx context.Context, id string) actResult {
	steps, err := s.d.Optimizer.RepairSteps(id)
	if err != nil {
		return failure(err)
	}
	results, asks, err := runJob(s.d.Optimizer.NewJob, steps)
	if len(results) > 0 {
		if _, rerr := s.d.Optimizer.Record(context.WithoutCancel(ctx), results); rerr != nil {
			s.log.Error("record repair", "error", rerr)
		}
	}
	if asks > 0 && len(results) == 0 {
		return skip("it needs your password: run it from Super Optimizer › Repair")
	}
	if err != nil {
		return failure(err)
	}
	for _, r := range results {
		if r.Status != core.StepDone {
			msg := r.Note
			if msg == "" {
				msg = string(r.Status)
			}
			return bad(strings.ToUpper(id) + ": " + msg)
		}
	}
	if len(results) == 0 {
		for _, st := range steps {
			if st.Blocked != "" {
				return skip(core.Sentence(st.Blocked))
			}
		}
	}
	return ok(strings.ToUpper(id) + " finished")
}

func (s *Service) scanDisk(ctx context.Context, drive string, gbWarn int) actResult {
	root := drive
	if runtime.GOOS == "windows" {
		root = strings.TrimRight(drive, `\`) + `\`
	}
	if _, err := s.d.Storage.Scan(ctx, root, nil); err != nil {
		return failure(err)
	}
	cmp, err := s.d.Storage.Compare(ctx, root)
	if err != nil {
		return failure(err)
	}
	if cmp.Prev.IsZero() {
		return ok(drive + " analyzed (next time it can compare)")
	}
	gb := float64(cmp.Delta) / (1 << 30)
	if gb > float64(gbWarn) {
		return actResult{kind: "decide", text: drive + " grew " + n1(gb) + " GB since the last analysis — have a look in Storage Checker"}
	}
	return ok(drive + " grew " + n1(gb) + " GB since the last analysis")
}

func (s *Service) powerPlan(ctx context.Context, plan string) actResult {
	if plan == "" {
		plan = "balanced"
	}
	if runtime.GOOS == "windows" {
		if _, err := s.d.Optimizer.SetPerf(ctx, "plan", powerPlans[plan]); err == nil {
			return ok(planDone[plan])
		}
	}
	key := "ac"
	if runtime.GOOS == "windows" {
		if ac, _, ok := (&probes{s: s, ctx: ctx}).power(); ok && !ac {
			key = "dc"
		}
	}
	if _, err := s.d.Optimizer.SetPerf(ctx, key, overlay[plan]); err != nil {
		return failure(err)
	}
	return ok(overlayDone[overlay[plan]])
}

func (s *Service) closeApp(ctx context.Context, app string) actResult {
	names := routines.AppProcesses[app]
	if names == nil {
		names = []string{strings.ToLower(strings.TrimSuffix(app, ".exe"))}
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	snap, err := s.d.Monitor.Sample(ctx)
	if err != nil {
		return failure(err)
	}
	n := 0
	for _, p := range snap.Procs {
		if want[strings.ToLower(strings.TrimSuffix(p.Name, ".exe"))] {
			if _, err := s.d.Monitor.EndProcess(ctx, p); err == nil {
				n++
			}
		}
	}
	if n == 0 {
		return ok(app + " wasn’t open")
	}
	return ok(app + " closed")
}

func (s *Service) command(ctx context.Context, c string) actResult {
	c = strings.TrimSpace(c)
	if c == "" {
		return bad("no command to run")
	}
	if s.d.Elevated {
		return skip(asUserElevated)
	}
	cmd := s.p.shell(ctx, c)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return bad("the command took too long and was stopped")
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 20 {
		lines = lines[len(lines)-20:]
	}
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			s.log.Info("routine command output", "line", l)
		}
	}
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		return failure(err)
	}
	t := fmt.Sprintf("command finished (exit code %d)", code)
	if code != 0 {
		return bad(t)
	}
	return ok(t)
}

func (s *Service) power(ctx context.Context, what string, count int, r core.Routine) actResult {
	count = max(count, 0)
	if (what == "restart" || what == "off") && runtime.GOOS == "windows" {
		if err := s.p.powerOff(ctx, what == "restart", count, "ATLAS Scheduled Tasks. To cancel: shutdown /a"); err != nil {
			return failure(err)
		}
		return ok(map[bool]string{true: "restart", false: "shutdown"}[what == "restart"] + fmt.Sprintf(" scheduled in %d s (cancel with shutdown /a)", count))
	}
	if count > 0 {
		verb := map[string]string{"sleep": "sleep", "restart": "restart", "off": "shut down"}[what]
		_ = s.p.notify(ctx, "ATLAS scheduled tasks", fmt.Sprintf("The PC will %s in %d s. Move the mouse to stop it.", verb, count), false)
		if !s.countdown(ctx, time.Duration(count)*time.Second) {
			return skip(verb + " cancelled: you used the PC")
		}
	}
	switch what {
	case "restart", "off":
		if err := s.p.powerOff(ctx, what == "restart", 0, ""); err != nil {
			return failure(err)
		}
		return ok(map[bool]string{true: "the PC is restarting", false: "the PC is shutting down"}[what == "restart"])
	}
	if err := s.p.sleep(); err != nil {
		return failure(err)
	}
	return ok("the PC went to sleep")
}

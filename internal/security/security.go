// Package security checks how well the computer is protected (antivirus,
// firewall, updates, encryption, Secure Boot…), shows which apps used the
// camera, microphone or location and which programs listen on the network,
// and switches a short list of privacy and advertising settings. On
// Windows it also removes preinstalled apps most people don't need.
//
// Each platform gathers raw facts; this file turns them into plain-language
// checks so the wording is the same everywhere and can be tested anywhere.
// Every setting ATLAS changes is recorded with its old value so it can be
// put back exactly.
package security

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// facts is what a platform found. Pointers are nil when unknown.
type facts struct {
	windows bool

	// Windows.
	av         []avProduct
	avErr      string
	defender   *defenderStatus
	firewall   map[string]bool // profile → on
	lastPatch  time.Time
	secureBoot *bool
	uefi       *bool
	tpm        *bool
	bitlocker  int // -1 unknown; see bitlockerState
	uac        *bool
	rdp        *bool
	smb1       *bool
	autoLogon  bool

	// Linux.
	firewallName  string
	firewallOn    *bool
	rootEncrypted *bool
	autoUpdates   *bool
	autoHow       string
	rebootNeeded  bool
	sshRunning    bool
	sshPassword   bool
	sshRoot       bool
}

type avProduct struct {
	Name  string `json:"name"`
	State int    `json:"state"`
}

type defenderStatus struct {
	On       bool `json:"on"`
	RealTime bool `json:"rt"`
	SigAge   int  `json:"age"`
}

// avEnabled and avCurrent decode Security Center's productState.
func avEnabled(state int) bool { return (state>>12)&0xF == 1 }
func avCurrent(state int) bool { return (state>>4)&0xF == 0 }

func ptr(b bool) *bool { return &b }

// platform gathers facts and makes changes on one operating system.
type platform interface {
	facts(ctx context.Context) (facts, []string)
	uses(ctx context.Context) []core.CapabilityUse
	listeners(ctx context.Context) ([]core.Listener, string)
	tweakDefs() []tweakDef
	// tweak reads one tweak's state; set changes it.
	readTweak(d tweakDef) (applied, can bool, note string)
	saveTweak(d tweakDef) (saved []savedValue, err error)
	setTweak(d tweakDef, apply bool, saved []savedValue, hadSaved bool) error
	bloat(ctx context.Context) ([]core.BloatApp, error)
	removeApp(ctx context.Context, a core.BloatApp) error
	// autostarts gathers what starts by itself; hooksOK is false when a
	// sign-in or launch hook differs from the default.
	autostarts(ctx context.Context) (items []rawStart, hooksOK bool, problems []string)
	setAutostart(ctx context.Context, a core.Autostart, on bool) error
}

// tweakDef describes a setting. Windows tweaks are registry values under
// HKEY_CURRENT_USER; Linux ones are GNOME settings.
type tweakDef struct {
	ID, Group, Title, Explain string
	Reg                       []regValue
	// GSettings: schema, key, and the private value.
	Schema, Key, Value string
	Note               string

	// Section is the heading the setting is listed under; Weight is what
	// it takes off the privacy score while the feature is on, and
	// Recommend is whether turning it off is recommended.
	Section   string
	Weight    float64
	Recommend bool
	// Vals are a tracking setting's registry values (StellarHub's
	// TRACKING): the first that exists says whether the Windows feature is
	// on; when none exists it is DefaultOn. Lock values, when present,
	// mean an organization manages it.
	Vals      []trackVal
	DefaultOn bool
	Lock      []trackVal
}

// trackVal is one registry value of a tracking setting.
type trackVal struct {
	Hive, Key, Name string // Hive is "HKCU" or "HKLM"
	Str             bool   // REG_SZ instead of REG_DWORD
	// Off turns the feature off; On turns it on ("" deletes the value).
	Off, On string
}

// admin reports whether changing the setting needs administrator rights.
func (d tweakDef) admin() bool {
	for _, v := range d.Vals {
		if v.Hive == "HKLM" {
			return true
		}
	}
	return false
}

type regValue struct {
	Key, Name string
	Applied   uint32
}

// savedValue is a setting's value before ATLAS changed it.
type savedValue struct {
	Where   string `json:"where"`
	Existed bool   `json:"existed"`
	Value   string `json:"value"`
}

// Service implements core.SecurityService.
type Service struct {
	p       platform
	rec     core.ActivityRecorder
	log     *slog.Logger
	backups string // file of saved values
	mu      sync.Mutex
	now     func() time.Time
}

// New creates the service. dataDir holds the saved values; rec may be nil.
func New(dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	return newService(newPlatform(), dataDir, rec, log)
}

func newService(p platform, dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{p: p, rec: rec, log: log, now: time.Now}
	if dataDir != "" {
		s.backups = filepath.Join(dataDir, "settings-backup.json")
	}
	return s
}

// Check gathers every check. It only reads.
func (s *Service) Check(ctx context.Context) (core.SecurityReport, error) {
	f, problems := s.p.facts(ctx)
	r := core.SecurityReport{At: s.now(), Problems: problems}
	r.Uses = s.p.uses(ctx)
	sort.SliceStable(r.Uses, func(i, j int) bool {
		if r.Uses[i].InUse != r.Uses[j].InUse {
			return r.Uses[i].InUse
		}
		return r.Uses[i].LastUsed.After(r.Uses[j].LastUsed)
	})
	ls, lerr := s.p.listeners(ctx)
	if lerr != "" {
		r.Problems = append(r.Problems, "Couldn't list network listeners: "+lerr)
	}
	sort.SliceStable(ls, func(i, j int) bool {
		if ls[i].Public != ls[j].Public {
			return ls[i].Public
		}
		return ls[i].Port < ls[j].Port
	})
	r.Listeners = dedupeListeners(ls)
	r.Checks = checksFrom(f, s.now())
	r.Checks = append(r.Checks, portCheck(r.Listeners, lerr == ""), usesCheck(r.Uses))
	r.Tweaks = s.tweaks("privacy")
	return r, ctx.Err()
}

// dedupeListeners merges a program listening on the same port over both
// IPv4 and IPv6 (0.0.0.0 and ::), which would otherwise be listed twice.
// Call it on a sorted list: the first (public) entry is kept.
func dedupeListeners(ls []core.Listener) []core.Listener {
	seen := map[string]bool{}
	out := ls[:0:0]
	for _, l := range ls {
		k := fmt.Sprintf("%s|%d|%d|%s|%t", l.Proto, l.Port, l.PID, l.Process, l.Public)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, l)
	}
	return out
}

// Debloat lists preinstalled apps and ad settings. It only reads.
func (s *Service) Debloat(ctx context.Context) (core.DebloatReport, error) {
	r := core.DebloatReport{At: s.now(), Tweaks: s.tweaks("ads")}
	apps, err := s.p.bloat(ctx)
	if err == errUnsupported {
		return r, nil
	}
	r.Supported = true
	if err != nil {
		r.Problems = append(r.Problems, "Couldn't list the installed apps: "+err.Error())
	}
	sort.SliceStable(apps, func(i, j int) bool { return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name) })
	r.Apps = apps
	return r, ctx.Err()
}

var errUnsupported = fmt.Errorf("not on this system")

func (s *Service) tweaks(group string) []core.Tweak {
	var out []core.Tweak
	for _, d := range s.p.tweakDefs() {
		if d.Group != group {
			continue
		}
		applied, can, note := s.p.readTweak(d)
		if note == "" {
			note = d.Note
		}
		out = append(out, core.Tweak{ID: d.ID, Group: d.Group, Title: d.Title, Explain: d.Explain, Applied: applied, CanChange: can, Note: note, Where: d.where(),
			Section: d.Section, Weight: d.Weight, Recommend: d.Recommend, Tracking: len(d.Vals) > 0, Admin: d.admin()})
	}
	return out
}

func (d tweakDef) where() string {
	if d.Schema != "" {
		return "gsettings " + d.Schema + " " + d.Key
	}
	var parts []string
	for _, r := range d.Reg {
		parts = append(parts, `HKCU\`+r.Key+`\`+r.Name)
	}
	for _, v := range d.Vals {
		parts = append(parts, v.Hive+`\`+v.Key+`\`+v.Name)
	}
	return strings.Join(parts, "; ")
}

// def finds a setting by its group and id. The same id can be in both
// groups (StellarHub lists "Tips and suggestions" under privacy and
// debloat); they change the same values, so they share a backup.
func (s *Service) def(group, id string) (tweakDef, bool) {
	var found *tweakDef
	defs := s.p.tweakDefs()
	for i, d := range defs {
		if d.ID == id && (d.Group == group || found == nil) {
			found = &defs[i]
		}
	}
	if found == nil {
		return tweakDef{}, false
	}
	return *found, true
}

// SetTweak applies or undoes a tweak. The first time it is applied the old
// values are saved; undoing puts exactly those back.
func (s *Service) SetTweak(ctx context.Context, t core.Tweak, apply bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	summary, err := func() (string, error) {
		d, ok := s.def(t.Group, t.ID)
		if !ok {
			return "", fmt.Errorf("ATLAS doesn't know the setting %q", t.Title)
		}
		if _, can, note := s.p.readTweak(d); !can {
			return "", fmt.Errorf("it can't be changed here. %s", note)
		}
		all := s.loadBackups()
		saved, had := all[d.ID]
		if apply && !had {
			cur, err := s.p.saveTweak(d)
			if err != nil {
				return "", fmt.Errorf("couldn't read the current value, so nothing was changed: %w", err)
			}
			all[d.ID] = cur
			if err := s.storeBackups(all); err != nil {
				return "", fmt.Errorf("couldn't keep the current value, so nothing was changed: %w", err)
			}
			saved, had = cur, true
		}
		if err := s.p.setTweak(d, apply, saved, had); err != nil {
			return "", err
		}
		if applied, _, _ := s.p.readTweak(d); applied != apply {
			return "", fmt.Errorf("the change didn't stick (Windows may manage this setting)")
		}
		if !apply && had {
			delete(all, d.ID)
			_ = s.storeBackups(all)
		}
		switch {
		case len(d.Vals) > 0 && apply:
			return d.Title + ": turned off. You can turn it back on here at any time.", nil
		case len(d.Vals) > 0:
			return d.Title + ": turned on.", nil
		case apply:
			return d.Title + ": done. You can undo it here at any time.", nil
		}
		return d.Title + ": put back as it was.", nil
	}()
	title := t.Title
	switch {
	case t.Tracking:
		title = map[bool]string{true: "Turned off: ", false: "Turned on: "}[apply] + t.Title
	case !apply:
		title = "Undid: " + t.Title
	}
	s.record(ctx, "settings."+map[bool]string{true: "apply", false: "undo"}[apply], title, summary, t.Where, err)
	return summary, err
}

// RemoveApp removes a preinstalled app for the current user.
func (s *Service) RemoveApp(ctx context.Context, a core.BloatApp) (string, error) {
	var err error
	if !a.CanRemove {
		err = fmt.Errorf("ATLAS can't remove %s. %s", a.Name, a.Note)
	} else {
		err = s.p.removeApp(ctx, a)
	}
	summary := ""
	if err == nil {
		summary = "Removed " + a.Name + " for you. It can be installed again from the Microsoft Store."
	}
	s.record(ctx, "debloat.remove", "Removed "+a.Name, summary, "Package: "+a.Package, err)
	return summary, err
}

func (s *Service) record(ctx context.Context, kind, title, summary, details string, err error) {
	a := core.Activity{At: s.now(), Kind: kind, Title: title, Outcome: core.OutcomeSuccess, Summary: summary, Details: details}
	if err != nil {
		a.Outcome, a.Summary = core.OutcomeFailed, "Not changed: "+err.Error()
		s.log.Error(kind, "title", title, "error", err)
	} else {
		s.log.Info(kind, "title", title)
	}
	if s.rec != nil {
		if _, rerr := s.rec.AddActivity(context.WithoutCancel(ctx), a); rerr != nil {
			s.log.Error("record activity", "error", rerr)
		}
	}
}

func (s *Service) loadBackups() map[string][]savedValue {
	out := map[string][]savedValue{}
	if s.backups == "" {
		return out
	}
	if b, err := os.ReadFile(s.backups); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	// Two settings were renamed to StellarHub's ids; their values are the
	// same.
	for old, now := range map[string]string{"language": "langlist", "trackapps": "launch"} {
		if v, ok := out[old]; ok {
			if _, has := out[now]; !has {
				out[now] = v
			}
			delete(out, old)
		}
	}
	return out
}

func (s *Service) storeBackups(all map[string][]savedValue) error {
	if s.backups == "" {
		return fmt.Errorf("ATLAS has no data folder")
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.backups), 0o700); err != nil {
		return err
	}
	tmp := s.backups + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.backups)
}

// --- turning facts into checks -----------------------------------------------

func checksFrom(f facts, now time.Time) []core.SecurityCheck {
	if f.windows {
		return windowsChecks(f, now)
	}
	return linuxChecks(f)
}

func windowsChecks(f facts, now time.Time) []core.SecurityCheck {
	var out []core.SecurityCheck
	add := func(c core.SecurityCheck) { out = append(out, c) }

	// Antivirus.
	av := core.SecurityCheck{ID: "antivirus", Title: "Antivirus", State: core.CheckUnknown, Summary: "Couldn't tell"}
	var on []avProduct
	for _, p := range f.av {
		if avEnabled(p.State) {
			on = append(on, p)
		}
	}
	switch {
	case len(on) > 0:
		av.State, av.Summary = core.CheckGood, on[0].Name+" is on"
		if !avCurrent(on[0].State) {
			av.State, av.Summary = core.CheckWarn, on[0].Name+" is on, but its virus definitions are out of date"
			av.Fix = "Open Windows Security and check for protection updates."
		}
	case f.defender != nil && f.defender.RealTime:
		av.State, av.Summary = core.CheckGood, "Microsoft Defender is on"
		if f.defender.SigAge > 7 {
			av.State, av.Summary = core.CheckWarn, fmt.Sprintf("Microsoft Defender is on, but its definitions are %d days old", f.defender.SigAge)
			av.Fix = "Open Windows Security and check for protection updates."
		}
	case len(f.av) > 0 || f.defender != nil:
		av.State, av.Summary = core.CheckBad, "No antivirus is turned on"
		av.Fix = "Open Windows Security › Virus & threat protection and turn on real-time protection."
	}
	for _, p := range f.av {
		av.Detail += fmt.Sprintf("%s: productState 0x%06X. ", p.Name, p.State)
	}
	if f.avErr != "" {
		av.Detail += f.avErr
	}
	add(av)

	// Firewall.
	fw := core.SecurityCheck{ID: "firewall", Title: "Firewall", State: core.CheckUnknown, Summary: "Couldn't tell"}
	if len(f.firewall) > 0 {
		var off []string
		names := make([]string, 0, len(f.firewall))
		for n := range f.firewall {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if !f.firewall[n] {
				off = append(off, n)
			}
		}
		if len(off) == 0 {
			fw.State, fw.Summary = core.CheckGood, "On for every kind of network"
		} else {
			fw.State, fw.Summary = core.CheckBad, "Off for "+strings.Join(off, ", ")+" networks"
			if len(off) == 1 && off[0] == "Domain" {
				fw.State = core.CheckWarn
			}
			fw.Fix = "Open Windows Security › Firewall & network protection and turn it on."
		}
	}
	add(fw)

	// Updates.
	up := core.SecurityCheck{ID: "patches", Title: "Windows updates", State: core.CheckUnknown, Summary: "Couldn't tell when Windows last updated"}
	if !f.lastPatch.IsZero() {
		days := int(now.Sub(f.lastPatch).Hours() / 24)
		up.Summary = fmt.Sprintf("Last update installed %s", ago(days))
		switch {
		case days <= 35:
			up.State = core.CheckGood
		case days <= 60:
			up.State, up.Fix = core.CheckWarn, "Open Settings › Windows Update and install what's waiting."
		default:
			up.State, up.Fix = core.CheckBad, "Windows hasn't updated in months. Open Settings › Windows Update."
		}
		up.Detail = "Newest entry in Get-HotFix: " + f.lastPatch.Format("2006-01-02")
	}
	add(up)

	// Encryption.
	enc := core.SecurityCheck{ID: "encryption", Title: "Drive encryption", State: core.CheckUnknown, Summary: "Couldn't tell"}
	switch f.bitlocker {
	case 1, 3, 6:
		enc.State, enc.Summary = core.CheckGood, "The system drive is encrypted with BitLocker"
	case 5:
		enc.State, enc.Summary, enc.Fix = core.CheckWarn, "BitLocker is paused", "Open Manage BitLocker and resume protection."
	case 4:
		enc.State, enc.Summary = core.CheckWarn, "BitLocker is being turned off"
	case 2:
		enc.State, enc.Summary = core.CheckWarn, "The system drive isn't encrypted"
		enc.Fix = "If this computer is lost or stolen, anyone can read the drive. Turn on BitLocker or Device encryption in Settings › Privacy & security."
	case 0:
		enc.State, enc.Summary = core.CheckInfo, "Not available on this computer"
		enc.Fix = "Windows Home only offers Device encryption on some computers, and it isn't offered on this one. Windows Pro adds BitLocker."
	}
	add(enc)

	// Secure Boot and TPM.
	sb := core.SecurityCheck{ID: "secureboot", Title: "Secure Boot", State: core.CheckUnknown, Summary: "Couldn't tell"}
	switch {
	case f.uefi != nil && !*f.uefi:
		sb.State, sb.Summary = core.CheckWarn, "Not available: the computer starts in legacy BIOS mode"
	case f.secureBoot != nil && *f.secureBoot:
		sb.State, sb.Summary = core.CheckGood, "On: only trusted software can start the computer"
	case f.secureBoot != nil:
		sb.State, sb.Summary = core.CheckWarn, "Off"
		sb.Fix = "It can be turned on in the computer's firmware (UEFI) settings."
	}
	add(sb)
	tpm := core.SecurityCheck{ID: "tpm", Title: "Security chip (TPM)", State: core.CheckUnknown, Summary: "Couldn't tell"}
	if f.tpm != nil {
		if *f.tpm {
			tpm.State, tpm.Summary = core.CheckGood, "Present"
		} else {
			tpm.State, tpm.Summary = core.CheckWarn, "Not found"
			tpm.Fix = "Windows 11 and BitLocker need one. It may be turned off in the firmware settings (often called fTPM or PTT)."
		}
	}
	add(tpm)

	// User Account Control.
	if f.uac != nil {
		c := core.SecurityCheck{ID: "uac", Title: "Permission prompts (UAC)", State: core.CheckGood, Summary: "On: programs ask before changing the system"}
		if !*f.uac {
			c.State, c.Summary = core.CheckBad, "Off: any program can change the system without asking"
			c.Fix = "Search Start for \"UAC\" and move the slider up."
		}
		add(c)
	}
	if f.rdp != nil {
		c := core.SecurityCheck{ID: "rdp", Title: "Remote Desktop", State: core.CheckGood, Summary: "Off"}
		if *f.rdp {
			c.State, c.Summary = core.CheckWarn, "On: other computers can ask to sign in to this one"
			c.Fix = "If you don't use it, turn it off in Settings › System › Remote Desktop."
		}
		add(c)
	}
	if f.smb1 != nil {
		c := core.SecurityCheck{ID: "smb1", Title: "Old file sharing (SMB 1)", State: core.CheckGood, Summary: "Off"}
		if *f.smb1 {
			c.State, c.Summary = core.CheckBad, "On: an old, unsafe way of sharing files is installed"
			c.Fix = "Turn off \"SMB 1.0/CIFS File Sharing Support\" in Windows Features."
		}
		add(c)
	}
	if f.autoLogon {
		add(core.SecurityCheck{ID: "autologon", Title: "Automatic sign-in", State: core.CheckBad,
			Summary: "Windows signs in by itself with a saved password",
			Fix:     "Anyone who turns the computer on gets in. Turn it off with netplwiz."})
	}
	return out
}

func linuxChecks(f facts) []core.SecurityCheck {
	var out []core.SecurityCheck
	fw := core.SecurityCheck{ID: "firewall", Title: "Firewall", State: core.CheckUnknown, Summary: "Couldn't tell"}
	switch {
	case f.firewallOn != nil && *f.firewallOn:
		fw.State, fw.Summary = core.CheckGood, f.firewallName+" is on"
	case f.firewallName != "":
		fw.State, fw.Summary = core.CheckWarn, f.firewallName+" is installed but off"
		fw.Fix = "Turn it on, for example with: sudo ufw enable"
	case f.firewallOn != nil:
		fw.State, fw.Summary = core.CheckWarn, "No firewall found"
		fw.Fix = "On a laptop that joins other networks, install and turn on ufw or firewalld."
	}
	out = append(out, fw)

	enc := core.SecurityCheck{ID: "encryption", Title: "Drive encryption", State: core.CheckUnknown, Summary: "Couldn't tell"}
	if f.rootEncrypted != nil {
		if *f.rootEncrypted {
			enc.State, enc.Summary = core.CheckGood, "The system drive is encrypted"
		} else {
			enc.State, enc.Summary = core.CheckWarn, "The system drive isn't encrypted"
			enc.Fix = "If this computer is lost, anyone can read the drive. Encryption is chosen when installing Linux."
		}
	}
	out = append(out, enc)

	sb := core.SecurityCheck{ID: "secureboot", Title: "Secure Boot", State: core.CheckUnknown, Summary: "Couldn't tell"}
	switch {
	case f.uefi != nil && !*f.uefi:
		sb.State, sb.Summary = core.CheckInfo, "Not available: the computer starts in legacy BIOS mode"
	case f.secureBoot != nil && *f.secureBoot:
		sb.State, sb.Summary = core.CheckGood, "On"
	case f.secureBoot != nil:
		sb.State, sb.Summary = core.CheckInfo, "Off"
	}
	out = append(out, sb)

	au := core.SecurityCheck{ID: "autoupdates", Title: "Automatic security updates", State: core.CheckUnknown, Summary: "Couldn't tell"}
	if f.autoUpdates != nil {
		if *f.autoUpdates {
			au.State, au.Summary = core.CheckGood, "On ("+f.autoHow+")"
		} else {
			au.State, au.Summary = core.CheckWarn, "Off"
			au.Fix = "Security fixes wait until you update by hand. " + f.autoHow
		}
	}
	out = append(out, au)

	if f.rebootNeeded {
		out = append(out, core.SecurityCheck{ID: "reboot", Title: "Restart", State: core.CheckWarn, Summary: "Updates are waiting for a restart", Fix: "Restart to finish installing them."})
	}
	if f.sshRunning {
		c := core.SecurityCheck{ID: "ssh", Title: "Remote sign-in (SSH)", State: core.CheckInfo, Summary: "On, with key sign-in only"}
		switch {
		case f.sshRoot && f.sshPassword:
			c.State, c.Summary, c.Fix = core.CheckBad, "On, and root can sign in with a password", "Set PermitRootLogin no and PasswordAuthentication no in /etc/ssh/sshd_config."
		case f.sshPassword:
			c.State, c.Summary, c.Fix = core.CheckWarn, "On, with password sign-in", "Keys are safer: set PasswordAuthentication no in /etc/ssh/sshd_config."
		}
		out = append(out, c)
	}
	return out
}

func ago(days int) string {
	switch {
	case days <= 0:
		return "today"
	case days == 1:
		return "yesterday"
	case days < 60:
		return fmt.Sprintf("%d days ago", days)
	}
	return fmt.Sprintf("%d months ago", days/30)
}

func portCheck(ls []core.Listener, known bool) core.SecurityCheck {
	c := core.SecurityCheck{ID: "ports", Title: "Open to the network", State: core.CheckUnknown, Summary: "Couldn't tell"}
	if !known {
		return c
	}
	var public, risky []string
	seen := map[int]bool{}
	for _, l := range ls {
		if !l.Public || seen[l.Port] {
			continue
		}
		seen[l.Port] = true
		public = append(public, fmt.Sprint(l.Port))
		if n, ok := core.RiskyPorts[l.Port]; ok {
			risky = append(risky, fmt.Sprintf("%s (%d)", n, l.Port))
		}
	}
	switch {
	case len(risky) > 0:
		c.State = core.CheckWarn
		c.Summary = "Reachable from other computers: " + strings.Join(risky, ", ")
		c.Fix = "If you don't use these, turn them off; the firewall should block them on public networks."
	case len(public) > 0:
		c.State = core.CheckInfo
		if len(public) == 1 {
			c.Summary = "1 port accepts connections from other computers; not a risky kind"
		} else {
			c.Summary = fmt.Sprintf("%d ports accept connections from other computers; none of the risky kinds", len(public))
		}
	default:
		c.State, c.Summary = core.CheckGood, "Nothing accepts connections from other computers"
	}
	c.Detail = "Ports: " + strings.Join(public, ", ")
	return c
}

func usesCheck(us []core.CapabilityUse) core.SecurityCheck {
	c := core.SecurityCheck{ID: "uses", Title: "Camera, microphone and location", State: core.CheckInfo}
	var now []string
	recent := 0
	for _, u := range us {
		if u.InUse {
			now = append(now, u.App+" ("+u.Capability+")")
		} else {
			recent++
		}
	}
	switch {
	case len(now) > 0:
		c.State, c.Summary = core.CheckWarn, "In use now by "+strings.Join(now, ", ")
	case recent > 0:
		c.Summary = fmt.Sprintf("%d apps used them before; see below", recent)
		if recent == 1 {
			c.Summary = "1 app used them before; see below"
		}
	default:
		c.Summary = "No app has used them, as far as the system records"
	}
	return c
}

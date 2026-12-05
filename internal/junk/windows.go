//go:build windows

package junk

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type winPlatform struct{}

func newPlatform() platform { return winPlatform{} }

func known(id *windows.KNOWNFOLDERID) string {
	p, err := windows.KnownFolderPath(id, 0)
	if err != nil {
		return ""
	}
	return p
}

// esc makes a known folder safe inside a glob pattern: on Windows "[" is
// the only special character a folder name can hold ("C:\Users\Ana [PC]").
func esc(p string) string { return strings.ReplaceAll(p, "[", "[[]") }

func join(base string, rest ...string) string {
	if base == "" {
		return ""
	}
	return filepath.Join(append([]string{esc(base)}, rest...)...)
}

func browser(id, label, userData, proc string) cat {
	subs := []string{"Cache", "Code Cache", "GPUCache", "DawnCache", "DawnGraphiteCache", "DawnWebGPUCache",
		"GrShaderCache", "ShaderCache", filepath.Join("Service Worker", "CacheStorage"), filepath.Join("Service Worker", "ScriptCache")}
	c := cat{id: id, label: label, group: "Browsers", process: proc, def: true,
		desc: "Page, code and GPU cache. Doesn't touch passwords, history or tabs."}
	if userData == "" {
		return c
	}
	for _, prof := range []string{"Default", "Profile *", "Guest Profile", "System Profile"} {
		for _, s := range subs {
			c.globs = append(c.globs, filepath.Join(userData, prof, s))
		}
	}
	for _, s := range []string{"ShaderCache", "GrShaderCache", "GraphiteDawnCache"} {
		c.globs = append(c.globs, filepath.Join(userData, s))
	}
	return c
}

func (winPlatform) categories() []cat {
	local, roam := known(windows.FOLDERID_LocalAppData), known(windows.FOLDERID_RoamingAppData)
	win, pd := known(windows.FOLDERID_Windows), known(windows.FOLDERID_ProgramData)
	c := []cat{
		{id: "user_temp", label: "User temporary files", group: "Windows", temp: true, def: true,
			desc: "Files programs leave in %TEMP%. Folders used recently or by a running program are kept."},
		{id: "win_temp", label: "Windows temporary files", group: "Windows", temp: true, def: true, admin: true,
			desc: "Leftovers from installations and system tasks."},
		{id: "thumbs", label: "Thumbnail cache", group: "Windows", def: true,
			files: []string{join(local, "Microsoft", "Windows", "Explorer", "thumbcache_*.db"), join(local, "Microsoft", "Windows", "Explorer", "iconcache_*.db")},
			desc:  "Windows rebuilds them when you open folders."},
		{id: "dumps", label: "Crash dumps and error reports", group: "Windows", def: true,
			globs: []string{join(local, "CrashDumps"), join(win, "Minidump"),
				join(pd, "Microsoft", "Windows", "WER", "ReportArchive"), join(pd, "Microsoft", "Windows", "WER", "ReportQueue"),
				join(local, "Microsoft", "Windows", "WER", "ReportArchive"), join(local, "Microsoft", "Windows", "WER", "ReportQueue")},
			files: []string{join(win, "MEMORY.DMP")},
			desc:  "Memory copies of programs that crashed. Only useful for debugging."},
		{id: "wu_cache", label: "Windows Update downloads", group: "Windows", admin: true,
			globs: []string{join(win, "SoftwareDistribution", "Download")},
			desc:  "Updates that are already installed. Unchecked by default."},
		{id: "do_cache", label: "Delivery Optimization", group: "Windows", admin: true,
			globs: []string{join(win, "ServiceProfiles", "NetworkService", "AppData", "Local", "Microsoft", "Windows", "DeliveryOptimization", "Cache")},
			desc:  "Pieces of updates your PC shares with other computers."},
		browser("chrome", "Google Chrome", join(local, "Google", "Chrome", "User Data"), "chrome.exe"),
		browser("edge", "Microsoft Edge", join(local, "Microsoft", "Edge", "User Data"), "msedge.exe"),
		browser("brave", "Brave", join(local, "BraveSoftware", "Brave-Browser", "User Data"), "brave.exe"),
		{id: "opera", label: "Opera", group: "Browsers", process: "opera.exe", def: true, desc: "Page cache.",
			globs: []string{join(local, "Opera Software", "Opera Stable", "Cache"), join(local, "Opera Software", "Opera GX Stable", "Cache")}},
		{id: "firefox", label: "Firefox", group: "Browsers", process: "firefox.exe", def: true, desc: "Page and startup cache.",
			globs: []string{join(local, "Mozilla", "Firefox", "Profiles", "*", "cache2"), join(local, "Mozilla", "Firefox", "Profiles", "*", "startupCache")}},
		{id: "discord", label: "Discord", group: "Apps", process: "discord.exe", def: true, desc: "Images and videos you've already seen.",
			globs: []string{join(roam, "discord", "Cache"), join(roam, "discord", "Code Cache"), join(roam, "discord", "GPUCache")}},
		{id: "spotify", label: "Spotify", group: "Apps", process: "spotify.exe", desc: "Cached songs that aren't downloaded for offline listening.",
			globs: []string{join(local, "Spotify", "Data"), join(local, "Spotify", "Browser", "Cache")}},
		{id: "steam_web", label: "Steam (built-in browser)", group: "Apps", process: "steamwebhelper.exe", def: true, desc: "Store and community cache.",
			globs: []string{join(local, "Steam", "htmlcache")}},
		{id: "nvidia", label: "NVIDIA/DirectX shader cache", group: "Apps",
			globs: []string{join(local, "NVIDIA", "DXCache"), join(local, "NVIDIA", "GLCache"), join(local, "D3DSCache")},
			desc:  "Games rebuild it; after cleaning, the first session may take longer to load."},
		{id: "recycle", label: "Recycle Bin", group: "Windows", def: true, recycle: true,
			desc: "Things you deleted. Once emptied, they can't be recovered."},
	}
	roots := map[string]string{"user_temp": longName(os.TempDir())}
	if win != "" {
		roots["win_temp"] = filepath.Join(win, "Temp")
	}
	for i := range c {
		if !c[i].temp {
			continue
		}
		root := roots[c[i].id]
		if why := tempRootProblem(root, c[i].id == "win_temp"); why != "" {
			c[i].refused, c[i].desc, c[i].def = why, why, false
			continue
		}
		c[i].globs = []string{esc(root)}
	}
	return c
}

func longName(p string) string {
	if !strings.Contains(p, "~") {
		return p
	}
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(u, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return p
	}
	return windows.UTF16ToString(buf[:n])
}

// tempRootProblem says why a temporary folder must not be emptied: missing,
// a link, a whole drive, the user's folder or a personal folder, or the
// Windows folder itself.
func tempRootProblem(root string, system bool) string {
	missing := "Skipped for safety: the temporary folder could not be found"
	if root == "" || !filepath.IsAbs(root) || filepath.VolumeName(root) == "" {
		return missing
	}
	n := normWin(root)
	if len(n) <= 3 {
		return "Skipped for safety: the temporary folder is a whole drive (" + root + ")"
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || (winPlatform{}).link(root, info) {
		return "Skipped for safety: the temporary folder (" + root + ") does not exist or is a link"
	}
	within := func(p, dir string) bool {
		d := normWin(dir)
		return d != "" && (p == d || strings.HasPrefix(p, strings.TrimRight(d, `\`)+`\`))
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Documents, windows.FOLDERID_Desktop, windows.FOLDERID_Downloads,
		windows.FOLDERID_Pictures, windows.FOLDERID_Music, windows.FOLDERID_Videos, windows.FOLDERID_SkyDrive} {
		if within(n, known(id)) {
			return "Skipped for safety: the temporary folder (" + root + ") is a personal folder or inside one"
		}
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Profile, windows.FOLDERID_LocalAppData, windows.FOLDERID_RoamingAppData,
		windows.FOLDERID_Windows, windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_ProgramData, windows.FOLDERID_System} {
		if k := known(id); k != "" && within(normWin(k), root) {
			return "Skipped for safety: the temporary folder (" + root + ") is, or contains, a protected folder"
		}
	}
	if !system {
		for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Windows, windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
			if within(n, known(id)) {
				return "Skipped for safety: the temporary folder (" + root + ") is, or contains, a protected folder"
			}
		}
	}
	return ""
}

func normWin(p string) string {
	if p == "" {
		return ""
	}
	return strings.ToLower(filepath.Clean(longName(p)))
}

func (winPlatform) norm(p string) string {
	return normWin(strings.TrimRight(strings.TrimSpace(p), `\`))
}

func (winPlatform) admin() bool { return windows.GetCurrentProcessToken().IsElevated() }

func (winPlatform) owned(fs.FileInfo) bool { return true }

func (winPlatform) link(_ string, info fs.FileInfo) bool {
	if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return true
	}
	if a, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return a.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
	}
	return false
}

// procs lists running programs with their program file and the paths in
// their command lines. Both are read with the least access Windows offers;
// no program's memory is read.
func (winPlatform) procs() []proc {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	me := uint32(os.Getpid())
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []proc
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == 0 || e.ProcessID == me {
			continue
		}
		p := proc{name: strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))}
		if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID); err == nil {
			buf := make([]uint16, windows.MAX_LONG_PATH)
			n := uint32(len(buf))
			if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
				p.paths = append(p.paths, windows.UTF16ToString(buf[:n]))
			}
			if cl := commandLine(h); cl != "" {
				p.paths = append(p.paths, cmdPaths([]string{cl}, ";")...)
			}
			windows.CloseHandle(h)
		}
		out = append(out, p)
	}
	return out
}

func commandLine(h windows.Handle) string {
	var need uint32
	_ = windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, nil, 0, &need)
	if need == 0 || need > 1<<20 {
		return ""
	}
	buf := make([]byte, need)
	if windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), need, &need) != nil {
		return ""
	}
	us := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
	return us.String()
}

var (
	shell32          = windows.NewLazySystemDLL("shell32.dll")
	procQueryRecycle = shell32.NewProc("SHQueryRecycleBinW")
	procEmptyRecycle = shell32.NewProc("SHEmptyRecycleBinW")
)

type shQueryRBInfo struct {
	size     uint32
	_        uint32
	i64Size  int64
	i64Items int64
}

func (winPlatform) recycleInfo() (int64, int64, bool) {
	if procQueryRecycle.Find() != nil {
		return 0, 0, false
	}
	var info shQueryRBInfo
	info.size = uint32(unsafe.Sizeof(info))
	if r, _, _ := procQueryRecycle.Call(0, uintptr(unsafe.Pointer(&info))); r != 0 {
		return 0, 0, true
	}
	return info.i64Size, info.i64Items, true
}

// emptyRecycle empties every drive's Recycle Bin without asking, showing
// progress or playing a sound (ATLAS asked in its preview).
func (winPlatform) emptyRecycle() error {
	if err := procEmptyRecycle.Find(); err != nil {
		return err
	}
	const noConfirm, noProgress, noSound = 0x1, 0x2, 0x4
	r, _, _ := procEmptyRecycle.Call(0, 0, noConfirm|noProgress|noSound)
	// S_OK, or E_UNEXPECTED when it was already empty.
	if r == 0 || uint32(r) == 0x8000FFFF {
		return nil
	}
	return windows.Errno(r)
}

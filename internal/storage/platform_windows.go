//go:build windows

package storage

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
)

func deviceOf(os.FileInfo) uint64 { return 0 }

// sameDevice is always true: Windows junctions and mount points are links,
// which the scan already skips.
func sameDevice(os.FileInfo, uint64) bool { return true }

func diskSpace(path string) (total, free uint64) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0
	}
	var totalFree uint64
	if windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree) != nil {
		return 0, 0
	}
	return total, free
}

// faCloud marks OneDrive placeholders: offline, recall on open, recall on
// data access. They aren't stored on this disk.
const faCloud = 0x1000 | 0x40000 | 0x400000

func cloudOnly(info os.FileInfo) bool {
	if a, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return a.FileAttributes&faCloud != 0
	}
	return false
}

func systemDrive(path string) bool {
	sd := os.Getenv("SystemDrive")
	if sd == "" {
		sd = "C:"
	}
	return strings.EqualFold(strings.TrimRight(path, `\`), sd)
}

func isDriveRoot(path string) bool {
	v := filepath.VolumeName(path)
	return v != "" && strings.EqualFold(strings.TrimRight(path, `\`), v)
}

func volumeOf(path string) string { return strings.ToUpper(filepath.VolumeName(path)) }

// seekPenalty asks the volume whether it pays for every seek (a spinning
// disk). The volume is opened with no access rights: no administrator.
func seekPenalty(path string) *bool {
	v := filepath.VolumeName(path)
	if len(v) != 2 || v[1] != ':' {
		return nil
	}
	name, _ := windows.UTF16PtrFromString(`\\.\` + v)
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	const ioctlStorageQueryProperty = 0x2D1400
	q := [3]uint32{7, 0, 0} // StorageDeviceSeekPenaltyProperty, PropertyStandardQuery
	var out [12]byte
	var got uint32
	if windows.DeviceIoControl(h, ioctlStorageQueryProperty, (*byte)(unsafe.Pointer(&q[0])), uint32(unsafe.Sizeof(q)), &out[0], uint32(len(out)), &got, nil) != nil || got < 9 {
		return nil
	}
	pen := out[8] != 0
	return &pen
}

// identity is the file's volume, file id, size, and creation, last-write
// and change times. NTFS moves the change time on every write, also when a
// program puts the last-write time back, so an edited file is always read
// again. The file is opened for its attributes only.
func identity(path string) (string, bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", false
	}
	const fileReadAttributes = 0x80
	h, err := windows.CreateFile(p, fileReadAttributes, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(h)
	var bh windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &bh) != nil {
		return "", false
	}
	var basic [5]int64 // FILE_BASIC_INFO: creation, access, write, change, attributes
	if windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic[0])), uint32(unsafe.Sizeof(basic))) != nil {
		return "", false
	}
	return fmt.Sprintf("%x:%x:%x:%x:%x:%x:%x:%x", bh.VolumeSerialNumber, bh.FileIndexHigh, bh.FileIndexLow, bh.FileSizeHigh, bh.FileSizeLow,
		basic[0], basic[2], basic[3]), true
}

func binFailure(error) string {
	return "Windows couldn't move it to the Recycle Bin (is it open, or does it need admin permissions?)."
}

// reveal shows a file selected in Explorer, or opens a folder.
func reveal(path string) error {
	args := []string{path}
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		args = []string{"/select,", filepath.Clean(path)}
	}
	cmd := exec.Command("explorer.exe", args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // Explorer exits 1 even when it worked
	return nil
}

// --- The Recycle Bin ----------------------------------------------------------

type winBin struct{}

func newRecycler(string) recycler { return winBin{} }

var (
	shell32         = windows.NewLazySystemDLL("shell32.dll")
	procSHFileOp    = shell32.NewProc("SHFileOperationW")
	procVolumeGUIDs = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetVolumeNameForVolumeMountPointW")
)

// shFileOpStruct is SHFILEOPSTRUCTW with the natural alignment of 64-bit
// Windows.
type shFileOpStruct struct {
	hwnd          uintptr
	wFunc         uint32
	pFrom         *uint16
	pTo           *uint16
	fFlags        uint16
	anyAborted    int32
	nameMappings  uintptr
	progressTitle *uint16
}

func shellDelete(path string, undo bool) error {
	if err := procSHFileOp.Find(); err != nil {
		return err
	}
	from := utf16.Encode([]rune(path + "\x00\x00"))
	op := shFileOpStruct{wFunc: 3, pFrom: &from[0]} // FO_DELETE
	op.fFlags = 0x0010 | 0x0004 | 0x0400            // NOCONFIRMATION | SILENT | NOERRORUI
	if undo {
		op.fFlags |= 0x0040 // ALLOWUNDO
	}
	r, _, _ := procSHFileOp.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 || op.anyAborted != 0 {
		return fmt.Errorf("the shell answered %#x", r)
	}
	return nil
}

const binKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\BitBucket`

// binSettings reads what the Recycle Bin's Properties save: turned off for
// this drive, and its size limit (0: Windows' default), per volume first.
func binSettings(root string) (off bool, limit int64) {
	var guid string
	buf := make([]uint16, 80)
	r, _ := windows.UTF16PtrFromString(root)
	if ok, _, _ := procVolumeGUIDs.Call(uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); ok != 0 {
		v := windows.UTF16ToString(buf)
		if a, b := strings.Index(v, "{"), strings.Index(v, "}"); a >= 0 && b > a {
			guid = strings.ToUpper(v[a : b+1])
		}
	}
	val := func(sub, name string) (uint64, bool) {
		k, err := registry.OpenKey(registry.CURRENT_USER, binKey+sub, registry.QUERY_VALUE)
		if err != nil {
			return 0, false
		}
		defer k.Close()
		v, _, err := k.GetIntegerValue(name)
		return v, err == nil
	}
	get := func(name string) (uint64, bool) {
		if guid != "" {
			if v, ok := val(`\Volume\`+guid, name); ok {
				return v, true
			}
		}
		return val("", name)
	}
	nuke, _ := get("NukeOnDelete")
	capMB, _ := get("MaxCapacity")
	return nuke != 0, int64(capMB) << 20
}

// defaultBinLimit is Windows' default size since Vista: 10% of the first 40
// GB of the volume plus 5% of the rest.
func defaultBinLimit(total uint64) int64 {
	const first = 40 << 30
	return int64(float64(min(total, first))*.10 + float64(total-min(total, first))*.05)
}

func (winBin) noBin(path string) string {
	root := filepath.VolumeName(path) + `\`
	if strings.HasPrefix(path, `\\`) || len(root) < 3 {
		return "drive"
	}
	r, _ := windows.UTF16PtrFromString(root)
	if windows.GetDriveType(r) != windows.DRIVE_FIXED {
		return "drive"
	}
	off, limit := binSettings(root)
	if off {
		return "off"
	}
	if limit == 0 {
		total, _ := diskSpace(root)
		limit = defaultBinLimit(total)
	}
	if limit <= 0 || sizeUpTo(path, limit) > limit {
		return "size"
	}
	return ""
}

func (winBin) recycle(path string) error { return shellDelete(path, true) }
func (winBin) remove(path string) error  { return shellDelete(path, false) }

// restore finds the latest item deleted from path in the drive's
// $Recycle.Bin ($I holds the original path, $R the file) and moves it back.
func (winBin) restore(path string) error {
	drive := filepath.VolumeName(path)
	if drive == "" {
		drive = "C:"
	}
	rb := drive + `\$Recycle.Bin`
	type hit struct {
		when   uint64
		r, inf string
	}
	var best *hit
	want := normWin(path)
	sids, _ := os.ReadDir(rb)
	for _, sid := range sids {
		folder := filepath.Join(rb, sid.Name())
		names, err := os.ReadDir(folder)
		if err != nil {
			continue
		}
		for _, n := range names {
			if !strings.HasPrefix(n.Name(), "$I") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(folder, n.Name()))
			if err != nil || len(raw) < 24 {
				continue
			}
			ver := binary.LittleEndian.Uint64(raw[0:8])
			when := binary.LittleEndian.Uint64(raw[16:24])
			var orig string
			if ver == 2 {
				if len(raw) < 28 {
					continue
				}
				ln := int(binary.LittleEndian.Uint32(raw[24:28]))
				if 28+ln*2 > len(raw) {
					continue
				}
				orig = utf16String(raw[28 : 28+ln*2])
			} else {
				end := min(len(raw), 24+520)
				orig = utf16String(raw[24:end])
			}
			if normWin(orig) == want && (best == nil || when > best.when) {
				best = &hit{when, filepath.Join(folder, "$R"+n.Name()[2:]), filepath.Join(folder, n.Name())}
			}
		}
	}
	if best == nil {
		return errNotInBin
	}
	if _, err := os.Lstat(path); err == nil {
		return errTaken
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.Rename(best.r, path); err != nil {
		return errors.New("couldn't restore it from here: open it from the Windows Recycle Bin")
	}
	os.Remove(best.inf)
	return nil
}

func utf16String(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	s := string(utf16.Decode(u))
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	return s
}

// --- What is never deleted (StellarHub's rules) -------------------------------

type safety struct {
	roots    []string // nothing inside them is touched
	pfs      []string // Program Files: the folder itself and its direct folders
	exact    []string // neither them nor a folder holding them
	trees    []string // nothing inside them, except in allowed
	allowed  []string
	progs    []string // inside them: a program folder
	win      []string
	users    []string // the folders holding every user's profile
	profiles []string
}

func known(id *windows.KNOWNFOLDERID) string {
	p, err := windows.KnownFolderPath(id, 0)
	if err != nil {
		return ""
	}
	return p
}

func drives() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out []string
	for i := 0; i < 26; i++ {
		if mask>>i&1 == 1 {
			out = append(out, string(rune('A'+i))+`:\`)
		}
	}
	return out
}

func j(base string, rest ...string) string {
	if base == "" {
		return ""
	}
	return filepath.Join(append([]string{base}, rest...)...)
}

func newSafety(home, dataDir string) *safety {
	F := windows.FOLDERID_ProgramFiles
	pf, pf86 := known(F), known(windows.FOLDERID_ProgramFilesX86)
	cf, cf86 := known(windows.FOLDERID_ProgramFilesCommon), known(windows.FOLDERID_ProgramFilesCommonX86)
	local, roam, pd := known(windows.FOLDERID_LocalAppData), known(windows.FOLDERID_RoamingAppData), known(windows.FOLDERID_ProgramData)
	prof := known(windows.FOLDERID_Profile)
	if prof == "" {
		prof = home
	}
	win := known(windows.FOLDERID_Windows)
	sysd := os.Getenv("SystemDrive")
	if sysd == "" {
		sysd = "C:"
	}
	sysd += `\`
	s := &safety{}
	sr := os.Getenv("SystemRoot")
	if sr == "" {
		sr = `C:\Windows`
	}
	s.roots = []string{sr, `C:\$Recycle.Bin`, `C:\System Volume Information`, j(pd, "Microsoft"), j(pd, "ATLAS"), dataDir}
	if exe, err := os.Executable(); err == nil {
		s.roots = append(s.roots, filepath.Dir(exe))
	}
	s.pfs = []string{pf, pf86, os.Getenv("ProgramW6432")}
	s.exact = []string{sysd, win, pf, pf86, cf, cf86, pd, prof, local, roam, known(windows.FOLDERID_LocalAppDataLow),
		known(windows.FOLDERID_Desktop), known(windows.FOLDERID_Documents), known(windows.FOLDERID_Downloads),
		known(windows.FOLDERID_Music), known(windows.FOLDERID_Pictures), known(windows.FOLDERID_Videos),
		known(windows.FOLDERID_SavedGames), known(windows.FOLDERID_SkyDrive), known(windows.FOLDERID_Public),
		known(windows.FOLDERID_PublicDesktop), known(windows.FOLDERID_StartMenu), known(windows.FOLDERID_CommonStartMenu),
		known(windows.FOLDERID_Programs), known(windows.FOLDERID_CommonPrograms), known(windows.FOLDERID_Startup),
		known(windows.FOLDERID_CommonStartup), os.Getenv("TEMP"), known(windows.FOLDERID_UserProgramFiles),
		j(prof, "AppData"), j(local, "Programs"), j(local, "Temp"), j(prof, ".."), j(local, "Microsoft", "WinGet", "Packages")}
	for _, n := range []string{"Desktop", "Documents", "Downloads", "Music", "Pictures", "Videos", "Saved Games", "Contacts",
		"Favorites", "Links", "Searches", "OneDrive"} {
		s.exact = append(s.exact, j(prof, n))
	}
	s.exact = append(s.exact, j(cf, "VST3"), j(cf, "VST2"), j(cf, "VST"), j(cf, "CLAP"), j(cf, "Avid"), j(cf, "Avid", "Audio"),
		j(cf, "Avid", "Audio", "Plug-Ins"), j(pf, "VSTPlugins"), j(pf, "Steinberg"), j(pf, "Steinberg", "VSTPlugins"),
		j(pf, "Common Files", "Steinberg"), j(pf86, "VSTPlugins"), j(pf86, "Steinberg", "VSTPlugins"), j(cf86, "VST3"))
	for i := 0; i < 26; i++ {
		s.exact = append(s.exact, string(rune('A'+i))+`:\`)
	}
	for _, root := range drives() {
		for _, n := range []string{"Program Files", "Program Files (x86)", `Program Files\Common Files`, "Games", "SteamLibrary",
			"XboxGames", "Epic Games", "Riot Games", "GOG Games", "Program Files (Arm)", "Programs", "Apps", "Software", "Tools"} {
			s.exact = append(s.exact, j(root, n))
		}
	}
	s.trees = []string{win, j(pf, "WindowsApps"), j(pf, "Windows Defender"), j(pf, "Windows Defender Advanced Threat Protection"),
		j(pf, "Windows NT"), j(pf, "Windows Mail"), j(pf, "Windows Media Player"), j(pf, "Windows Photo Viewer"),
		j(pf, "Windows Sidebar"), j(pf, "Windows Security"), j(pf, "Internet Explorer"), j(pf, "ModifiableWindowsApps"),
		j(pf86, "Windows Defender"), j(pf86, "Windows NT"), j(pf86, "Windows Mail"), j(pf86, "Windows Media Player"),
		j(pf86, "Windows Photo Viewer"), j(pf86, "Windows Sidebar"), j(pf86, "Internet Explorer"),
		j(pf, "dotnet"), j(pf86, "dotnet"), j(pf, "Windows Kits"), j(pf86, "Windows Kits"),
		j(cf, "microsoft shared"), j(cf, "System"), j(cf, "Services"), j(cf86, "microsoft shared"), j(cf86, "System"), j(cf86, "Services"),
		j(pd, "Microsoft"), j(pd, "Package Cache"), j(pd, "Packages"),
		j(local, "Microsoft"), j(roam, "Microsoft"), j(local, "Packages"), j(local, "Windows"),
		j(prof, "..", "Default"), j(prof, "..", "All Users"), j(prof, "..", "Default User"),
		j(sysd, "System Volume Information"), j(sysd, "$Recycle.Bin"), j(sysd, "Recovery"), j(sysd, "Boot"),
		j(sysd, "PerfLogs"), j(sysd, "$WinREAgent"), j(sysd, "Config.Msi")}
	for _, root := range drives() {
		for _, n := range []string{"$Recycle.Bin", "System Volume Information", "WindowsApps", "$WinREAgent", "Recovery",
			`Program Files\WindowsApps`, `Program Files\ModifiableWindowsApps`} {
			s.trees = append(s.trees, j(root, n))
		}
	}
	s.allowed = []string{known(windows.FOLDERID_Programs), known(windows.FOLDERID_CommonPrograms), known(windows.FOLDERID_Startup),
		known(windows.FOLDERID_CommonStartup), j(local, "Microsoft", "WinGet", "Packages"),
		j(roam, "Microsoft", "Internet Explorer", "Quick Launch")}
	s.progs = []string{pf, pf86, os.Getenv("ProgramW6432"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")}
	for _, root := range drives() {
		s.progs = append(s.progs, j(root, "Program Files"), j(root, "Program Files (x86)"))
	}
	s.win = []string{win}
	s.profiles = []string{prof}
	if prof != "" {
		s.users = []string{filepath.Dir(prof)}
	}
	for _, list := range []*[]string{&s.roots, &s.pfs, &s.exact, &s.trees, &s.allowed, &s.progs, &s.win, &s.users, &s.profiles} {
		var forms []string
		for _, p := range *list {
			if p != "" {
				forms = append(forms, pathForms(p)...)
			}
		}
		*list = forms
	}
	return s
}

// longName expands short (8.3) names, such as C:\Users\RUNNER~1, also in a
// path whose end no longer exists (a file in the Recycle Bin).
func longName(p string) string {
	if !strings.Contains(p, "~") {
		return p
	}
	var tail []string
	for cur := p; ; {
		if l, ok := getLong(cur); ok {
			return filepath.Join(append([]string{l}, tail...)...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

func getLong(p string) (string, bool) {
	u, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", false
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(u, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return "", false
	}
	return windows.UTF16ToString(buf[:n]), true
}

func normWin(p string) string {
	p = strings.TrimRight(filepath.Clean(longName(p)), ". ")
	if len(p) == 2 && p[1] == ':' {
		p += `\`
	}
	return strings.ToLower(p)
}

// pathForms are p as written and where it really is (a junction, a short
// name, another case).
func pathForms(p string) []string {
	out := []string{normWin(p)}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		out = append(out, normWin(r))
	} else if r, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		out = append(out, normWin(filepath.Join(r, filepath.Base(p))))
	}
	if len(out) == 2 && out[0] == out[1] {
		out = out[:1]
	}
	return out
}

func anyWithin(n string, dirs []string) bool {
	for _, d := range dirs {
		if within(n, d) {
			return true
		}
	}
	return false
}

func (s *safety) why(path string) string {
	for _, n := range pathForms(path) {
		parts := strings.Split(n, `\`)
		if len(parts) >= 2 && (parts[1] == "$recycle.bin" || parts[1] == "system volume information") {
			return neverTouch
		}
		if anyWithin(n, s.roots) {
			return neverTouch
		}
		for _, pf := range s.pfs {
			if n == pf || filepath.Dir(n) == pf {
				return "It's a program folder: uninstall it from Program Remover."
			}
		}
		if core.StorageIsSystemFile(filepath.Base(n)) {
			return "It's a Windows file (virtual memory or hibernation)."
		}
		if rest := strings.TrimPrefix(n, filepath.VolumeName(n)); rest == "" || rest == `\` {
			return "It's the root of a drive."
		}
		for _, p := range s.exact {
			if within(p, n) {
				return "It's one of the main folders of your profile."
			}
		}
		if !anyWithin(n, s.allowed) && anyWithin(n, s.trees) {
			return neverTouch
		}
		if anyWithin(n, s.progs) {
			return "It's a program folder: uninstall it from Program Remover."
		}
		if anyWithin(n, s.win) {
			return neverTouch
		}
		if anyWithin(n, s.users) && !anyWithin(n, s.profiles) {
			return "It belongs to another user."
		}
	}
	return ""
}

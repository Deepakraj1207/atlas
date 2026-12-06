package core

import (
	"context"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Storage Checker: what WinDirStat does (map, folders, file types, largest
// files, duplicates, what changed since the last scan), the way
// StellarHub's engine does it.

// StorageFileMin is the size from which a file is kept by name; each
// folder's smaller files are added up together, so a scan of millions of
// files stays small in memory.
const StorageFileMin = 1 << 20

// StorageTypeInfo describes one file type of the map and the File types tab.
type StorageTypeInfo struct {
	Key, Name string
	// Exts are the extensions StellarHub's legend shows as examples.
	Exts []string
}

// StorageTypes are the file types in StellarHub's order. "free" is the
// drive's free space on the map.
var StorageTypes = []StorageTypeInfo{
	{"game", "Game data", []string{"vpk", "pak", "bin", "bank"}},
	{"exe", "Programs and libraries", []string{"exe", "dll", "sys", "mui", "pyd"}},
	{"video", "Video", []string{"mp4", "mkv", "mov"}},
	{"vm", "Virtual disks", []string{"vdi", "vhdx", "iso"}},
	{"audio", "Audio and samples", []string{"wav", "flac", "mp3", "ncw", "nki"}},
	{"ai", "AI models", []string{"gguf", "safetensors"}},
	{"cache", "Cache and temp files", []string{"tmp", "cache", "db", "dat", "log", "ldb"}},
	{"plugin", "Audio plugins", []string{"vst3", "clap"}},
	{"inst", "Installers", []string{"msi", "cab", "msu"}},
	{"archive", "Archives", []string{"zip", "7z", "rar"}},
	{"image", "Images", []string{"jpg", "png", "psd"}},
	{"doc", "Documents", []string{"pdf", "docx", "xlsx", "md"}},
	{"code", "Code", []string{"py", "js", "ts", "json", "pyc", "manifest"}},
	{"system", "System files", nil},
	{"other", "Other", nil},
	{"free", "Free space", nil},
}

// StorageTypeName is a file type's name ("Other" for an unknown key).
func StorageTypeName(key string) string {
	for _, t := range StorageTypes {
		if t.Key == key {
			return t.Name
		}
	}
	return "Other"
}

var storageExtType = func() map[string]string {
	m := map[string]string{}
	for t, exts := range map[string]string{
		"game":    "vpk pak bin bank pck upk uasset ubulk forge bundle assets resource rpf arc",
		"exe":     "exe dll sys mui pyd ocx drv efi so node",
		"video":   "mp4 mkv mov avi wmv webm m4v flv ts mts",
		"vm":      "vdi vhd vhdx vmdk iso img qcow2 wim esd",
		"audio":   "wav flac mp3 ogg m4a aac aif aiff ncw nki nkx nicnt mid wma opus",
		"ai":      "gguf safetensors ckpt pt pth onnx bin.gguf",
		"cache":   "tmp cache db dat log ldb etl evtx temp jrs chk old bak dmp lock",
		"plugin":  "vst3 clap aax component vst",
		"inst":    "msi cab msu msp msix appx appxbundle msixbundle",
		"archive": "zip 7z rar tar gz xz bz2 zst tgz",
		"image":   "jpg jpeg png psd gif webp bmp tif tiff heic raw cr2 nef svg ico",
		"doc":     "pdf docx doc xlsx xls pptx ppt md txt rtf odt csv epub",
		"code":    "py js ts json pyc manifest html css cpp h c cs java go rs lua xml yml yaml ini cfg toml map jar class",
	} {
		for _, e := range strings.Fields(exts) {
			m[e] = t
		}
	}
	return m
}()

// storageSysNames are Windows' virtual memory and hibernation files.
var storageSysNames = map[string]bool{"pagefile.sys": true, "hiberfil.sys": true, "swapfile.sys": true, "dumpstack.log.tmp": true}

// StorageIsSystemFile is true for pagefile.sys and the like.
func StorageIsSystemFile(name string) bool { return storageSysNames[strings.ToLower(name)] }

// StorageExt is a file's extension as the scan groups it: lower case,
// without the dot; "" for none (".bashrc" has none).
func StorageExt(name string) string {
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		return strings.ToLower(name[i+1:])
	}
	return ""
}

// StorageFileType is the type a file counts as: StellarHub's ftype. A
// file without an extension counts as cache, an unknown one as other.
func StorageFileType(name, ext string) string {
	if StorageIsSystemFile(name) {
		return "system"
	}
	if t, ok := storageExtType[ext]; ok {
		return t
	}
	if ext == "" {
		return "cache"
	}
	return "other"
}

// StorageNode is one folder in a storage scan.
type StorageNode struct {
	Name string
	Path string
	// Size and Files cover this folder and everything in it; Dirs counts
	// the folders inside it, at every level.
	Size, Files, Dirs int64
	// Own is the size of the files directly in this folder.
	Own int64
	// Mod is the newest file's last change, inside it at any level.
	Mod time.Time
	// Cats is the bytes of each file type inside it, at every level.
	Cats map[string]int64
	// Big are the files from StorageFileMin up directly in it, biggest
	// first; Small adds up the others.
	Big   []*StorageFile
	Small StorageSmall
	// Children are its folders, biggest first.
	Children []*StorageNode
	Parent   *StorageNode `json:"-"`
	// Denied is true when this folder couldn't be read.
	Denied bool
}

// StorageSmall adds up a folder's small files.
type StorageSmall struct {
	Size, Count int64
	Cats        map[string]int64
}

// StorageDominant is the file type that takes the most space in it.
func StorageDominant(cats map[string]int64) string {
	best, size := "other", int64(-1)
	for _, t := range StorageTypes { // a fixed order, so ties don't flicker
		if b, ok := cats[t.Key]; ok && b > size {
			best, size = t.Key, b
		}
	}
	return best
}

// StorageFile is one file a scan kept by name.
type StorageFile struct {
	Path, Name string
	Size       int64
	Mod        time.Time
	Ext, Type  string
	// Dir is the folder it is in (nil outside a scan).
	Dir *StorageNode `json:"-"`
}

// StorageTypeTotal is one file type's share of a scan.
type StorageTypeTotal struct {
	Type        string
	Size, Count int64
	// Exts are its largest extensions, at most six; "" is none.
	Exts []StorageExtTotal
}

// StorageExtTotal is one extension's share.
type StorageExtTotal struct {
	Ext  string
	Size int64
}

// StorageScan is the result of looking through a drive or a folder.
type StorageScan struct {
	Target string
	// WholeDrive is true when Target is the root of its drive.
	WholeDrive bool
	Root       *StorageNode
	// Largest are the biggest files, biggest first (at most 200).
	Largest []*StorageFile
	// Types are the file types, biggest first.
	Types   []StorageTypeTotal
	Started time.Time
	Took    time.Duration
	// Skipped counts folders that couldn't be read.
	Skipped int
	// DiskTotal and DiskFree describe the drive the target is on.
	DiskTotal, DiskFree uint64

	forgotten map[string]forgotten
}

// FilesFrom lists the files of at least min bytes the scan kept by name.
func (s *StorageScan) FilesFrom(min int64) []StorageFile {
	var out []StorageFile
	var walk func(n *StorageNode)
	walk = func(n *StorageNode) {
		for _, f := range n.Big {
			if f.Size >= min {
				c := *f
				c.Dir = nil
				out = append(out, c)
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	if s != nil && s.Root != nil {
		walk(s.Root)
	}
	return out
}

// Find is the file kept at path, or nil.
func (s *StorageScan) Find(path string) *StorageFile {
	if s == nil || s.Root == nil {
		return nil
	}
	dir, name := filepath.Dir(path), filepath.Base(path)
	n := s.Root
	if !sameStoragePath(n.Path, dir) {
		rel, err := filepath.Rel(n.Path, dir)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return nil
		}
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			var next *StorageNode
			for _, c := range n.Children {
				if sameStoragePath(c.Name, part) {
					next = c
					break
				}
			}
			if next == nil {
				return nil
			}
			n = next
		}
	}
	for _, f := range n.Big {
		if sameStoragePath(f.Name, name) {
			return f
		}
	}
	return nil
}

func sameStoragePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// Forget takes a file sent to the Recycle Bin out of the scan, so the
// views stop showing it. It is false when the scan doesn't hold it.
func (s *StorageScan) Forget(path string) bool {
	f := s.Find(path)
	if f == nil || f.Dir == nil {
		return false
	}
	d := f.Dir
	for i, x := range d.Big {
		if x == f {
			d.Big = append(d.Big[:i:i], d.Big[i+1:]...)
			break
		}
	}
	d.Own -= f.Size
	for n := d; n != nil; n = n.Parent {
		n.Size -= f.Size
		n.Files--
		if n.Cats != nil {
			n.Cats[f.Type] = max(n.Cats[f.Type]-f.Size, 0)
		}
	}
	for i, x := range s.Largest {
		if x == f {
			s.Largest = append(s.Largest[:i:i], s.Largest[i+1:]...)
			break
		}
	}
	s.addType(f, -1)
	f.Dir = nil
	if s.forgotten == nil {
		s.forgotten = map[string]forgotten{}
	}
	s.forgotten[storageKey(path)] = forgotten{f: f, dir: d}
	return true
}

type forgotten struct {
	f   *StorageFile
	dir *StorageNode
}

func storageKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// PutBack returns a file Forget took out (it was restored from the
// Recycle Bin). It is false when Forget never took it.
func (s *StorageScan) PutBack(path string) bool {
	g, ok := s.forgotten[storageKey(path)]
	if !ok {
		return false
	}
	delete(s.forgotten, storageKey(path))
	f, d := g.f, g.dir
	f.Dir = d
	d.Big = append(d.Big, f)
	sort.SliceStable(d.Big, func(i, j int) bool { return d.Big[i].Size > d.Big[j].Size })
	d.Own += f.Size
	for n := d; n != nil; n = n.Parent {
		n.Size += f.Size
		n.Files++
		if n.Cats == nil {
			n.Cats = map[string]int64{}
		}
		n.Cats[f.Type] += f.Size
	}
	if len(s.Largest) < StorageLargestKept || f.Size > s.Largest[len(s.Largest)-1].Size {
		s.Largest = append(s.Largest, f)
		sort.SliceStable(s.Largest, func(i, j int) bool { return s.Largest[i].Size > s.Largest[j].Size })
	}
	s.addType(f, 1)
	return true
}

func (s *StorageScan) addType(f *StorageFile, sign int64) {
	for i := range s.Types {
		t := &s.Types[i]
		if t.Type != f.Type {
			continue
		}
		t.Size = max(t.Size+sign*f.Size, 0)
		t.Count = max(t.Count+sign, 0)
		for j := range t.Exts {
			if t.Exts[j].Ext == f.Ext {
				t.Exts[j].Size = max(t.Exts[j].Size+sign*f.Size, 0)
			}
		}
		return
	}
}

// StorageLargestKept is how many of the biggest files the Largest tab lists.
const StorageLargestKept = 200

// StoragePlace is somewhere worth scanning: a drive, or the home folder.
type StoragePlace struct {
	Label       string
	Path        string
	Total, Free uint64
	// Drive is true for the root of a drive; System for the drive the
	// system runs from.
	Drive, System bool
}

// StorageProgress is how far a running scan has got.
type StorageProgress struct {
	Files, Folders int64
	Bytes          int64
	Current        string
	// Frac is the share done when it can be told (a whole drive: the bytes
	// read against the space used), else an estimate.
	Frac float64
	// Exact is true when Frac is measured, not estimated.
	Exact bool
	// Rate is files read per second.
	Rate float64
}

// StorageLast is what the last scan of a place found, kept for Compare.
type StorageLast struct {
	Target      string
	When        time.Time
	Size, Files int64
}

// StorageCompare is what changed between the last two scans of a place.
type StorageCompare struct {
	// Prev is when the previous scan ran; zero when this is the first.
	Prev, Now time.Time
	// Delta is the change in space used and DFiles in files.
	Delta, DFiles int64
	// Changes are the folders that changed most, biggest change first.
	Changes []StorageChange
	// NewBig are files over 300 MB that are new since the previous scan.
	NewBig []StorageNewFile
	// History is the space used at each of the last scans, oldest first.
	History []StorageHistoryPoint
}

// StorageChange is one folder's change.
type StorageChange struct {
	Path          string
	Delta, DFiles int64
}

// StorageNewFile is one new large file.
type StorageNewFile struct {
	Path string
	Size int64
	Mod  time.Time
}

// StorageHistoryPoint is one scan's total.
type StorageHistoryPoint struct {
	When time.Time
	Size int64
}

// StorageDupGroup is one file found more than once, by content.
type StorageDupGroup struct {
	Name      string
	Size      int64
	Ext, Type string
	// Copies are oldest first.
	Copies []StorageCopy
}

// StorageCopy is one copy of a duplicated file.
type StorageCopy struct {
	Path, Dir string
	Mod       time.Time
}

// StorageDups is a duplicate search's result.
type StorageDups struct {
	// Groups are the 200 that free the most, most first.
	Groups []StorageDupGroup
	// Wasted is the space all the extra copies take.
	Wasted int64
	// SkippedPrograms counts files left out because programs or games
	// keep identical copies on purpose.
	SkippedPrograms int
	// MinMB is the smallest size searched.
	MinMB int
}

// StorageDupProgress is how far a duplicate search has got.
type StorageDupProgress struct {
	Frac   float64
	Path   string
	Groups int
}

// StorageTrashRequest asks to send files to the Recycle Bin (or delete them
// for good, once the user said so for files that can't go there).
type StorageTrashRequest struct {
	Files     []StorageFile
	Permanent bool
	// Duplicates marks extra copies from the Duplicates tab: the activity
	// log records them together.
	Duplicates bool
}

// StorageTrashResult says what happened to each file.
type StorageTrashResult struct {
	Done  []StorageFile
	Freed int64
	// NoBin are files whose drive has no Recycle Bin, or that are too big
	// for it: nothing was deleted, and only a permanent delete can remove
	// them.
	NoBin     []StorageFile
	Failed    []StorageTrashFailure
	Permanent bool
}

// StorageTrashFailure is one file that stayed, and why.
type StorageTrashFailure struct {
	File StorageFile
	Why  string
}

// StorageService looks at what takes up disk space. Only Trash and Restore
// change anything.
type StorageService interface {
	Places(ctx context.Context) []StoragePlace
	// Scan walks root. progress, if set, is called from another goroutine.
	// Cancelling ctx stops the scan and returns ctx's error; a finished
	// scan is kept for Compare.
	Scan(ctx context.Context, root string, progress func(StorageProgress)) (*StorageScan, error)
	// LastScan is what the last scan of target found, or nil.
	LastScan(ctx context.Context, target string) *StorageLast
	// Compare reads the last two scans of target.
	Compare(ctx context.Context, target string) (StorageCompare, error)
	// Duplicates compares files by content: by size, then the start and
	// end, then everything.
	Duplicates(ctx context.Context, files []StorageFile, minMB int, progress func(StorageDupProgress)) (StorageDups, error)
	// CanDelete says why path must not be deleted, or "".
	CanDelete(path string) string
	// Trash sends files to the Recycle Bin, or deletes them for good when
	// req.Permanent. It records what it did.
	Trash(ctx context.Context, req StorageTrashRequest) StorageTrashResult
	// Restore takes files back out of the Recycle Bin, to where they were.
	Restore(ctx context.Context, paths []string) (int, error)
	// Reveal shows a file or folder in the file manager. It changes nothing.
	Reveal(path string) error
}

// RecycleBinName is what the system calls it.
func RecycleBinName() string {
	if runtime.GOOS == "windows" {
		return "Recycle Bin"
	}
	return "Trash"
}

// StorageBytes is StellarHub's size: whole bytes, else one decimal of
// KB, MB, GB or TB (1024 each).
func StorageBytes(b int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v, i := float64(max(b, 0)), 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return strconv.FormatInt(int64(v), 10) + " B"
	}
	return strconv.FormatFloat(v, 'f', 1, 64) + " " + units[i]
}

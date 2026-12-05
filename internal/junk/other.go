//go:build !windows

package junk

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// unixPlatform is Linux (and other Unix systems): the same categories where
// they exist, in the places freedesktop.org programs keep them. Only files
// that belong to the user are counted or deleted (all of them as root).
type unixPlatform struct {
	home, cache, config, data string
	uid                       int
	procDir                   string
}

func newPlatform() platform {
	home, _ := os.UserHomeDir()
	env := func(k, def string) string {
		if v := os.Getenv(k); filepath.IsAbs(v) {
			return v
		}
		if home == "" {
			return ""
		}
		return filepath.Join(home, def)
	}
	return unixPlatform{home: home, cache: env("XDG_CACHE_HOME", ".cache"), config: env("XDG_CONFIG_HOME", ".config"),
		data: env("XDG_DATA_HOME", filepath.Join(".local", "share")), uid: os.Getuid(), procDir: "/proc"}
}

// esc makes a folder safe inside a glob pattern.
func esc(p string) string {
	r := strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)
	return r.Replace(p)
}

func under(base string, rest ...string) string {
	if base == "" {
		return ""
	}
	return filepath.Join(append([]string{esc(base)}, rest...)...)
}

func chromium(id, label, cache, config, proc string) cat {
	c := cat{id: id, label: label, group: "Browsers", process: proc, def: true,
		desc: "Page, code and GPU cache. Doesn't touch passwords, history or tabs."}
	if cache == "" || config == "" {
		return c
	}
	for _, prof := range []string{"Default", "Profile *", "Guest Profile", "System Profile"} {
		c.globs = append(c.globs, filepath.Join(cache, prof, "Cache"), filepath.Join(cache, prof, "Code Cache"))
		for _, s := range []string{"Cache", "Code Cache", "GPUCache", "DawnCache", "DawnGraphiteCache", "DawnWebGPUCache",
			"GrShaderCache", "ShaderCache", filepath.Join("Service Worker", "CacheStorage"), filepath.Join("Service Worker", "ScriptCache")} {
			c.globs = append(c.globs, filepath.Join(config, prof, s))
		}
	}
	for _, s := range []string{"ShaderCache", "GrShaderCache", "GraphiteDawnCache"} {
		c.globs = append(c.globs, filepath.Join(config, s))
	}
	return c
}

func (p unixPlatform) categories() []cat {
	ca, co, da := p.cache, p.config, p.data
	c := []cat{
		{id: "user_temp", label: "Temporary files", group: "System", temp: true, def: true,
			desc: "Files programs leave in the temporary folder. Folders used recently, by a running program or by another user are kept."},
		{id: "thumbs", label: "Thumbnail cache", group: "System", def: true,
			globs: []string{under(ca, "thumbnails")},
			desc:  "Rebuilt when you open folders."},
		{id: "dumps", label: "Crash reports", group: "System", def: true,
			globs: []string{"/var/crash", "/var/lib/systemd/coredump"},
			desc:  "Memory copies of programs that crashed. Only useful for debugging."},
		chromium("chrome", "Google Chrome", under(ca, "google-chrome"), under(co, "google-chrome"), "chrome"),
		chromium("chromium", "Chromium", under(ca, "chromium"), under(co, "chromium"), "chromium"),
		chromium("edge", "Microsoft Edge", under(ca, "microsoft-edge"), under(co, "microsoft-edge"), "msedge"),
		chromium("brave", "Brave", under(ca, "BraveSoftware", "Brave-Browser"), under(co, "BraveSoftware", "Brave-Browser"), "brave"),
		{id: "opera", label: "Opera", group: "Browsers", process: "opera", def: true, desc: "Page cache.",
			globs: []string{under(ca, "opera", "Cache"), under(ca, "opera-gx", "Cache")}},
		{id: "firefox", label: "Firefox", group: "Browsers", process: "firefox", def: true, desc: "Page and startup cache.",
			globs: []string{under(ca, "mozilla", "firefox", "*", "cache2"), under(ca, "mozilla", "firefox", "*", "startupCache")}},
		{id: "discord", label: "Discord", group: "Apps", process: "discord", def: true, desc: "Images and videos you've already seen.",
			globs: []string{under(co, "discord", "Cache"), under(co, "discord", "Code Cache"), under(co, "discord", "GPUCache")}},
		{id: "spotify", label: "Spotify", group: "Apps", process: "spotify", desc: "Cached songs that aren't downloaded for offline listening.",
			globs: []string{under(ca, "spotify", "Data"), under(ca, "spotify", "Browser", "Cache")}},
		{id: "steam_web", label: "Steam (built-in browser)", group: "Apps", process: "steamwebhelper", def: true, desc: "Store and community cache.",
			globs: []string{under(da, "Steam", "config", "htmlcache"), under(p.home, ".steam", "steam", "config", "htmlcache")}},
		{id: "nvidia", label: "Graphics shader cache", group: "Apps",
			globs: []string{under(ca, "nvidia", "GLCache"), under(ca, "mesa_shader_cache"), under(ca, "mesa_shader_cache_db")},
			desc:  "Games rebuild it; after cleaning, the first session may take longer to load."},
		{id: "recycle", label: "Trash", group: "System", def: true, recycle: true,
			globs: []string{under(da, "Trash", "files"), under(da, "Trash", "info"), under(da, "Trash", "expunged")},
			desc:  "Things you deleted. Once emptied, they can't be recovered."},
	}
	root := os.TempDir()
	if why := p.tempRootProblem(root); why != "" {
		c[0].refused, c[0].desc, c[0].def = why, why, false
	} else {
		c[0].globs = []string{esc(root)}
	}
	return c
}

// tempRootProblem says why a temporary folder must not be emptied.
func (p unixPlatform) tempRootProblem(root string) string {
	if root == "" || !filepath.IsAbs(root) {
		return "Skipped for safety: the temporary folder could not be found"
	}
	root = filepath.Clean(root)
	if root == "/" {
		return "Skipped for safety: the temporary folder is the whole disk (/)"
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || p.link(root, info) {
		return "Skipped for safety: the temporary folder (" + root + ") does not exist or is a link"
	}
	within := func(a, dir string) bool {
		return dir != "" && (a == dir || strings.HasPrefix(a, strings.TrimRight(dir, "/")+"/"))
	}
	if p.home != "" {
		h := filepath.Clean(p.home)
		if within(h, root) {
			return "Skipped for safety: the temporary folder (" + root + ") is, or contains, your home folder"
		}
		for _, d := range []string{"Documents", "Desktop", "Downloads", "Pictures", "Music", "Videos"} {
			if within(root, filepath.Join(h, d)) {
				return "Skipped for safety: the temporary folder (" + root + ") is a personal folder or inside one"
			}
		}
	}
	for _, d := range []string{"/usr", "/etc", "/var", "/boot", "/bin", "/lib", "/opt", "/root", "/home", "/srv"} {
		if within(d, root) || root == d {
			return "Skipped for safety: the temporary folder (" + root + ") is, or contains, a protected folder"
		}
	}
	return ""
}

func (unixPlatform) norm(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}

func (p unixPlatform) admin() bool { return p.uid == 0 }

func (p unixPlatform) owned(info fs.FileInfo) bool {
	if p.uid == 0 {
		return true
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return !ok || int(st.Uid) == p.uid
}

func (unixPlatform) link(_ string, info fs.FileInfo) bool {
	return info.Mode()&fs.ModeSymlink != 0
}

// procs reads /proc: each program's name, program file, working folder,
// the paths in its command line and its open files (those of other users
// can't be read, and don't need to be: their files are never deleted).
func (p unixPlatform) procs() []proc {
	list, err := os.ReadDir(p.procDir)
	if err != nil {
		return nil
	}
	me := strconv.Itoa(os.Getpid())
	var out []proc
	for _, e := range list {
		if _, err := strconv.Atoi(e.Name()); err != nil || e.Name() == me {
			continue
		}
		dir := filepath.Join(p.procDir, e.Name())
		comm, err := os.ReadFile(filepath.Join(dir, "comm"))
		if err != nil {
			continue
		}
		pr := proc{name: strings.ToLower(strings.TrimSpace(string(comm)))}
		for _, l := range []string{"exe", "cwd"} {
			if t, err := os.Readlink(filepath.Join(dir, l)); err == nil {
				pr.paths = append(pr.paths, strings.TrimSuffix(t, " (deleted)"))
			}
		}
		if b, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil {
			args := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
			if len(args) > 0 && args[0] != "" {
				// Chromium-based programs rename themselves; the first argument is the program.
				if base := strings.ToLower(filepath.Base(args[0])); base != "" && base != pr.name {
					out = append(out, proc{name: base})
				}
			}
			pr.paths = append(pr.paths, cmdPaths(args, ":")...)
		}
		if fds, err := os.ReadDir(filepath.Join(dir, "fd")); err == nil {
			for _, fd := range fds {
				if t, err := os.Readlink(filepath.Join(dir, "fd", fd.Name())); err == nil && strings.HasPrefix(t, "/") {
					pr.paths = append(pr.paths, strings.TrimSuffix(t, " (deleted)"))
				}
			}
		}
		out = append(out, pr)
	}
	return out
}

// The Trash is emptied like any other category.
func (unixPlatform) recycleInfo() (int64, int64, bool) { return 0, 0, false }
func (unixPlatform) emptyRecycle() error               { return nil }

# ATLAS — Project State

ATLAS (Application & Tool Lifecycle Analysis System) is a cross-platform terminal
application for understanding and managing installed software. Primary target:
Windows 11. Linux stays compatible.

## Current phase

**ATLAS 0.2.0 is published** (tag v0.2.0 on `main`, 705166f). It adds the engineering
audit fixes and the new interface (D77–D82). Users install it with one command (D83):
`irm …/install.ps1 | iex` on Windows, `curl -fsSL …/install.sh | sh` on Linux; running it
again updates. winget packaging was dropped.

**0.2.1** (tag v0.2.1, draft release) adds Enter on empty screens, a record of
interrupted runs (D84), and the fixes from testing as six kinds of user (D85).

**0.2.2** adds the calmer interface (D86) and AI Tools, which lists and manages MCP
servers, plugins and skills (D87). Release notes are in `packaging/release-notes.md`.

**Since 0.2.2 (unreleased):** a System section on `-` with a live monitor, a storage
explorer, startup programs (D88), drivers, a benchmark and stress test, device tests and
scheduled jobs (`atlas -run`); a Security section on `=` with protection checks, privacy
settings and debloating (D89). Then ATLAS took StellarHub's structure under the GPL
(D90). Its sections are StellarHub's 12 modules, in StellarHub's order, plus AI Tools
and Settings. Each module has StellarHub's tabs, showing only the ones ATLAS can fill
so far. The Smart Analysis, Dependencies and Activity History screens are gone.
Analysis now lives in Program Remover › Batch (D93). Everything ATLAS does is still
recorded; removals, installs and drivers show in their module's History tab. The missing tabs are being ported module by module:
Privacy & Security is complete (D91) with StellarHub's Overview and score, its 20
tracking settings and its Auto-starts audit. Super Optimizer has StellarHub's Services
(with its profiles, backups and undo), Repair and Performance tabs (D92), StellarHub's junk cleaner as Cleanup (D93) and
its Overview with the score and Optimize everything (D94) and the opt-in Registry tab (D95). Super Optimizer is complete.
Live Monitor has StellarHub's nine tabs (D96). Benchmark Testing has StellarHub's eight
tabs and its benchmark engine, scores and stress test (D97). Storage Checker has
StellarHub's six tabs, its scanner, snapshots, duplicate finder and Recycle Bin (D98). Driver Updater has StellarHub's five tabs: Updates from Windows Update with a restore
point, All drivers with rollback, Problems, Backup with the driver store cleanup, and History (D99). Device Tester has StellarHub's seven
tests: Keyboard, Screen, Speakers, Microphone, Camera, Mouse and Controller (D100).
Scheduled Tasks is StellarHub's Autopilot: routines with its 23 triggers, 15 conditions
and 26 actions, its templates, Calendar, Notifications and Log, run while ATLAS is open
or by `atlas -autopilot` from sign-in. Unattended runs only read; what would change the
PC waits for you to confirm (D101). Program Remover has StellarHub's five tabs and its
six-step uninstall: normal, silent or forced, a leftover search, a quarantine you can
restore from, batch uninstalls and watched installs (D102). Program Updater has StellarHub's
seven tabs on Windows: a grouped Overview with an install queue (three winget installs at
once), Programs with ignore and pin, Windows Update with pause and history, Store,
Components, Development (pip, npm) and a Schedule kept as a Scheduled Tasks routine (D103).
App Hangar has StellarHub's catalog of 155 apps, its eight kits with share codes and kit
files, an install queue and the history of the last 60 batches (D104). Home is
StellarHub's: the PC's model and parts (measured once and saved), live figures, what is
running or waiting for you, health, and what is coming up (D105).

- GNU GPL v3.0 licence (D90; was MIT up to 0.2.2); `atlas -version` shows version, commit and build date.
- Release workflow: Windows zips (x64, ARM64), Linux tarballs, `.deb` and `.rpm`
  (`atlas-lifecycle`) and checksums, all checked automatically; a version tag creates a
  draft release for a person to publish.
- One-line installers `install.ps1` and `install.sh` (D83), tested by `install-check` on
  clean Windows (PowerShell 5.1 and 7), Ubuntu, Fedora and Alpine.
- Catalogue check: a manual workflow confirms every Discover package ID still exists.
- AI explanations: off by default; `e` on a finding or an app, after a preview of exactly
  what is sent, asks Claude (official Anthropic Go SDK, `claude-opus-5-5`, billed to the
  user's API account) or a local model in Ollama (free, nothing leaves the computer).
- Go 1.27.4 (Go 1.24 is out of support; the SDK needs 1.25+).

**Windows verification: done, apart from three small checks.** CI on Windows Server 2025
and 2022 runs the tests, the self-test and scripted interface checks in a real Windows
console on every push. On the user's Windows 11 PC: self-test 15/15, all screens, a real
winget install and removal (jq), and the UAC prompt declined and approved (Notepad++).
Fifteen problems found this way are fixed (see TEST_STATUS.md). Still open: Ctrl+C during
a real install, seeing "Install cancelled" live, and the legacy conhost window.

**Engineering audit remediation (2026-11-14): done.** Five issues from a senior review,
fixed one at a time, each with regression tests that fail on the old code:

- **P0 cleanup dependency safety (D77).** The removal gate fails closed: an item is
  refused when any dependency source it came from failed, timed out, was unavailable,
  was stopped, came back empty or doesn't list it. Scoop dependents are now found.
- **P0 Linux routing (D78).** `/etc/os-release` picks the RPM tool: DNF on Fedora/RHEL
  and relatives, Zypper on openSUSE/SLES (new removals, update checks and updates);
  yum-only, non-RPM and unknown systems are refused with the reason. Checked in real
  Fedora, Rocky, openSUSE Tumbleweed and Leap, CentOS 7 and Ubuntu containers (`linux`
  workflow).
- **P0 post-operation verification (D79).** After removals and updates every source is
  read again; only confirmed results leave My Software or Updates. Anything not
  confirmed is kept, and Activity History says what was found.
- **P1 deduplication (D80).** Merging keeps two entries unless they can only be one
  install: no merging across Scoop, dpkg, rpm, Snap or Flatpak; no merging of different
  publishers or package IDs from one source; truncated or unversioned entries only on a
  unique match.
- **P1 AI (D81).** Optional local models through Ollama; billing spelled out with the
  worst-case cost; user, home folder and computer names removed before the preview;
  configurable answer limit (`ai.max_output_tokens`, default 4096).

| Phase | Status |
|-------|--------|
| 1. Go bootstrap and TUI foundation | done |
| 2. Inventory: read-only scanning, SQLite, My Software, Activity History | done |
| 3. Updates: check, review, install through the package managers | done |
| 4. Smart Analysis and Dependencies | done |
| 5. Cleanup: remove software and tidy caches, with a fresh dependency gate | done |
| 6. Discover Apps: curated catalogue, local suggestions, install with preview | done |
| 7. Release packaging, installers, catalogue check, AI explanations | done; v0.2.0 published |

## What exists now

| Area | Status | Notes |
|------|--------|-------|
| Configuration | done | YAML with defaults, per-field validation, atomic save, backup of a malformed original |
| Logging | done | slog JSON lines to a file only |
| Platform paths | done | Config, log and data dirs; build-tagged; `ATLAS_HOME` override |
| TUI shell | done | Modern, quiet look (D82): one-line header with status, computer and mode; borderless sidebar or tab bar with `›` selection; Esc moves focus to the sections (↑ ↓, Enter); `/` searches from anywhere; footer with status dot, real figures and hints; help; scrolling with indicators |
| Simple / Advanced mode, themes | done | Persisted; Advanced adds package IDs, paths, source IDs, technical errors |
| **Command palette** (D107) | done | Ctrl+K or /: StellarHub's modules, sections (while typing) and actions, filtered word by word; a module that is busy or finished elsewhere says so; the mode actions show only while they would change something |
| **Backups and restore** (D110) | done | Settings › Backups: System Protection (on/off, space), restore points newest first (create, even twice a day; delete one, then `r`), and ATLAS's own backups: Super Optimizer's (undo, open, to the Recycle Bin, old ones), driver backups, the quarantine (read only); palette "Create a restore point" |
| **Weekly report** (D109) | done | Once a week from 18:00 on the chosen day, when you are at the PC: space freed, apps and drivers updated, programs removed, problems fixed, scheduled task runs, health, and one tip; the sheet from Home › Recently or the palette; Settings › General switch |
| **Profiles** (D108) | done | Windows: Ctrl+P switches Normal, Gaming (best performance, notifications off, Game Mode, your apps closed) and Quiet (best efficiency, lighter effects); Normal puts back each value you didn't change; Settings › Profiles; RunOnce and the next start undo a profile left on |
| **Settings** (D106) | done | StellarHub's sections: Appearance (mode, three themes, six accent pairs or your own, corners), Home (where ATLAS opens), Profiles (Windows), General (analyze automatically, refresh rate, previews, AI), Tools (Windows), Data (export, import, reset with undo), Shortcuts, Administrator, Updates (check for a new ATLAS), About |
| **Inventory scanners** | done | Windows: registry Uninstall keys, winget, Chocolatey, Scoop. Linux: dpkg, RPM, Snap, Flatpak. All read-only |
| **Merging** | done | One entry only when the sources can report the same copy (Windows entries, winget, Chocolatey) and nothing contradicts it; truncated or unversioned entries only on a unique match; when unsure, two entries (D80) |
| **Apps vs system components** | done | Heuristics per source; apt auto-installed packages and libraries are components; hidden by default |
| **Scan service** | done | Parallel, per-source timeouts, panic-safe, cancellable; complete/partial/failed/nothing/cancelled |
| **SQLite store** | done | Pure-Go driver, versioned migrations, latest list + scan summaries + activity |
| **Scan My System** | done | Preview → confirm → live per-source progress → status line → saved; `x` stops |
| **Program Remover** (D102) | done | StellarHub's five tabs: Programs (filters, sorts, details), the six-step uninstall flow (normal, silent, forced; stall handling; leftover review), Batch, Watched install, Quarantine (restore, 7/14/30 days) and History. Linux removes through the package manager, then searches for leftovers |
| **History tabs** (were Activity History, D90) | done | Everything recorded with its outcome: Program Remover › History removals, App Hangar › History installs, Driver Updater › History drivers; details in Advanced mode. Messages name what failed instead of pointing to a log (D101) |
| **Scheduled Tasks** (D101) | done | Routines, Calendar, Notifications, Log; engine in ATLAS or `atlas -autopilot` (logon task / systemd user service), one at a time; unattended runs prepare changing steps for review |
| **Home** (D105) | done | StellarHub's Home: model, type and facts (drivers, programs, free space); Right now (live figures); Components with cards and actions; To review (running and finished activities, driver and program updates, space to free); Health (antivirus, device errors, restore point); Coming up and Recently |
| **Clear saved list** | done | Settings → preview → confirm; never touches installed software; recorded |
| **Update checks** | done | winget, Chocolatey, Scoop (Windows); APT, DNF or Zypper (by distribution), Snap, Flatpak (Linux). Read-only, parallel, timeouts, cancellable |
| **Program Updater** (D103) | done | Windows: Overview (groups, queue), Programs (ignore, pin, search, sort), Windows (groups, pause, history), Store (automatic updates), Components (runtimes, Defender, BIOS card), Development (pip, npm, tools), Schedule (routine in Scheduled Tasks). Linux: Programs (package managers, terminal handover), Development, Schedule |
| **Installing updates** | done | Preview lists every change, permission prompts, rollback per manager, exact commands (Advanced). Then ATLAS hands the terminal to each package manager |
| **Elevation** | done | sudo on Linux (password asked by sudo), Windows installers may show UAC, Chocolatey and global Scoop blocked with an explanation unless ATLAS runs as administrator |
| **Results** | done | Per-step outcome, exit codes and restart notices recorded; updates leave the list only once the computer shows the new version (D79) |
| **Analysis** (started with `a` in Program Remover › Batch; its screen was removed in D90) | done | Runtimes past or near end of support (Python, Node.js, .NET, Visual C++), same app from two tools, several versions, apps not opened in over a year (Windows, positive evidence only), runtimes nothing needs, updates waiting, stale data. Each finding says why it matters, what you can do, and its source |
| **Dependency records** | done | Direct and indirect dependents from dpkg, RPM, Chocolatey and Scoop records, used by the removal safety gate; the Dependencies screen was removed in D90 |
| **Analysis storage** | done | Schema v3; latest analysis kept as one document; cleared with the software list; marked stale after a newer scan |
| **Removing software** | done | From Program Remover (`u`) or, on Linux, the suggestions in Program Remover › Batch. Every plan re-reads dependency records; blocked items say why |
| **Safety gate** | done | Blocks: anything other installed software needs; anything whose dependency records couldn't be read completely (fails closed, D77); dpkg Essential/required; DNF protected list; tools ATLAS or the OS rely on; runtimes and components whose users can't be determined; software owned by more than one package manager; RPM removals where the distribution's tool isn't DNF or Zypper |
| **Things to tidy** | done | Exact, read-only discovery: APT and DNF caches, packages APT or DNF marks unneeded, old snap revisions, old Scoop versions and downloads; sizes shown |
| **Super Optimizer › Cleanup** (D93) | done | StellarHub's 16 junk categories (Linux equivalents), temporary folders decided per first-level folder (recent, in use, excluded, links kept), open programs and administrator-only categories skipped, live progress, stop between files, recorded |
| **Super Optimizer › Overview** (D94) | done | StellarHub's score and score after optimizing, findings per area, Optimize everything (restore point, junk, startup, Balanced services, best performance power) after a preview with `r`, step-by-step progress, undo of startup, services and power |
| **Super Optimizer › Registry** (D95) | done | Opt-in (Settings, Windows only, off by default): StellarHub's six kinds of broken entry, only surely-missing files, protected entries never offered, checked again and backed up before each delete, `u` restores |
| **Destructive confirmation** | done | Removal and clean-up previews need `r`; Enter alone never confirms a deletion |
| **Run and record** | done | Same terminal handover as updates; removed software leaves Program Remover only when no source lists it any more (D79); analysis marked stale; everything is recorded in the log |
| **AI explanations** | done | Claude (Anthropic API, billed, worst case shown) or Ollama (local, free); identifying names removed before the preview; answer limit configurable; advice only (D81) |
| **App Hangar** (D104) | done | Windows: StellarHub's 155-app Catalog (categories, filters, winget search, for whom, skip installed), Kits (8 ready-made, your own, share codes and kit files compatible with StellarHub), Queue (one at a time, scope fallback, pause, cancel, retry, open installer) and History (60 batches, retry, undo) |
| **App Hangar › Catalog on Linux** (was Discover Apps) | done | 30 curated tools in 7 categories, embedded and validated at build time, dated 2026-11; suggestions only from local data with a reason ("because you have Git"); installed and not-installable tools clearly marked with the reason |
| **Installing** | done | Picks the best available manager (winget, Scoop, Chocolatey; APT, DNF, Flatpak, Snap); blocks Chocolatey without admin, APT without package lists, Flatpak without Flathub; adds a missing Scoop bucket as a visible step; classic snaps explained |
| Windows verification tooling | done | `atlas -selftest` (read-only report), Windows CI, `tools/conharness` (drives ATLAS in a real Windows console) |

## Guarantees still held

- ATLAS changes the system only by installing updates, installing tools the user picked in
  Discover, removing software, clearing caches or junk files, and only after a preview the user confirms.
  Removals and clean-ups need `r`, not Enter.
- Discover makes no network calls to build suggestions; they come from the saved list.
- ATLAS never answers a package manager's prompt, accepts an agreement, or handles a password.
  The package manager asks the user directly in the terminal.
- ATLAS never asks for elevation for itself. It explains when sudo, UAC or PolicyKit may ask.
- No `-y`, purge, force or delete-data flags are ever passed. Users' settings and data are kept.
- No sample data in shipped code; test fixtures live only in `_test.go` files.
- Every scan, check, analysis, clear and update run is recorded.
- Routines that run on their own only read; steps that change the PC wait for a preview.
- Success is never reported from an exit code alone: removals and updates count only
  once the computer confirms them; otherwise the records are kept.
- Nothing is sent to an AI unless the user turned it on and confirmed a preview of the
  exact text; AI answers never run anything.
- Analysis never infers from missing data: no usage record means no claim about usage,
  and no dependency record means "treat it as needed".

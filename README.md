<div align="center">

# ◆ ATLAS

### Application & Tool Lifecycle Analysis System

**See everything installed on your computer, keep it up to date, and clean it up safely,
in plain language, from your terminal.**

[![Release](https://img.shields.io/github/v/release/Deepakraj1207/atlas?label=release&color=7c86d9)](https://github.com/Deepakraj1207/atlas/releases/latest)
[![Windows](https://github.com/Deepakraj1207/atlas/actions/workflows/windows.yml/badge.svg?branch=main)](https://github.com/Deepakraj1207/atlas/actions/workflows/windows.yml)
[![Linux](https://github.com/Deepakraj1207/atlas/actions/workflows/linux.yml/badge.svg?branch=main)](https://github.com/Deepakraj1207/atlas/actions/workflows/linux.yml)
![Platforms](https://img.shields.io/badge/platform-Windows%2011%20%7C%20Linux-informational)
[![License: GPL v3](https://img.shields.io/badge/license-GPL--3.0-blue)](LICENSE)

<img src="docs/images/dashboard.png" alt="ATLAS Home (0.2.0, before the StellarHub port): a 'What would you like to do?' list and the computer at a glance" width="900">

[🚀 Install](#-install) · [🧭 First steps](#-first-steps) · [🧩 Features](#-features) · [⌨️ Keys](#️-keyboard) · [❓ Help](#-troubleshooting)

</div>

---

## ✨ Why ATLAS

- 🗣️ **Plain language.** No jargon: every screen says what something is, why it matters
  and what you can do about it.
- 👀 **A preview before every change.** ATLAS shows exactly what will happen, why, whether
  it's safe and whether it can be undone. Nothing runs until you confirm.
- 🔒 **Nothing happens silently.** Every scan, update and removal is recorded in Activity
  History, and ATLAS never answers a package manager's questions for you.
- ⌨️ **Keyboard-first, fast and light.** One small program, no background service, no
  account. Works in Windows Terminal, PowerShell and any Linux terminal.

> 🪟 **Built for Windows 11 first; Linux is fully supported.** ATLAS understands winget,
> Chocolatey, Scoop and Windows' own list of installed programs, and on Linux apt/dpkg,
> DNF, Zypper, RPM, Snap and Flatpak.

---

## 📑 Contents

- [🚀 Install](#-install) · [🔄 Update](#-update) · [🗑️ Uninstall](#️-uninstall)
- [🧭 First steps](#-first-steps)
- [🧩 Features](#-features)
- [🛡️ Safety promises](#️-safety-promises)
- [⌨️ Keyboard](#️-keyboard)
- [🤖 AI explanations (optional)](#-ai-explanations-optional)
- [⚙️ Settings and files](#️-settings-and-files)
- [❓ Troubleshooting](#-troubleshooting)
- [🛠️ Build from source](#️-build-from-source)

---

## 🚀 Install

One command. No administrator rights, no sudo.

### 🪟 Windows

Open **PowerShell** or **Windows Terminal** and run:

```powershell
irm https://raw.githubusercontent.com/Deepakraj1207/atlas/main/install.ps1 | iex
```

### 🐧 Linux

Open a terminal and run:

```sh
curl -fsSL https://raw.githubusercontent.com/Deepakraj1207/atlas/main/install.sh | sh
```

Then start ATLAS by typing:

```sh
atlas
```

<details>
<summary><b>🔍 What does the installer do?</b></summary>

1. 📡 Finds the latest ATLAS release on GitHub.
2. 💻 Downloads the right file for your computer (x64 or ARM64).
3. ✅ Checks it against the release's `SHA256SUMS` and stops if anything doesn't match.
4. 📁 Installs `atlas` for your user only:
   - **Windows:** `%LOCALAPPDATA%\Programs\ATLAS`, added to your PATH.
   - **Linux:** `~/.local/bin`. If that folder isn't on your PATH, the installer shows
     the one line to add.
5. 🚫 Changes nothing else: no administrator rights, no services, no background updates.

Prefer to read the script first? Open the URL in your browser, or download it and run it
as a file.

</details>

<details>
<summary><b>📦 Other ways to install</b></summary>

Every [release](https://github.com/Deepakraj1207/atlas/releases/latest) has these files:

| System | File | How |
|---|---|---|
| 🪟 Windows | `atlas_<version>_windows_amd64.zip` (or `_arm64`) | Unzip and run `atlas.exe` in Windows Terminal |
| 🐧 Ubuntu / Debian | `atlas-lifecycle_<version>_amd64.deb` | `sudo apt install ./atlas-lifecycle_<version>_amd64.deb` |
| 🐧 Fedora / RHEL | `atlas-lifecycle-<version>-1.x86_64.rpm` | `sudo dnf install ./atlas-lifecycle-<version>-1.x86_64.rpm` |
| 🐧 openSUSE | `atlas-lifecycle-<version>-1.x86_64.rpm` | `sudo zypper install ./atlas-lifecycle-<version>-1.x86_64.rpm` |
| 🐧 Any Linux | `atlas_<version>_linux_amd64.tar.gz` | Unpack and run `./atlas` |

Check downloads with `SHA256SUMS`. The Linux package is called `atlas-lifecycle`
because Fedora already has an unrelated package named `atlas`; the command is still
`atlas`.

</details>

### 🔄 Update

Run the **same install command again**. It replaces ATLAS with the latest release and
keeps your settings and saved data. ATLAS never updates itself in the background.

### 🗑️ Uninstall

🪟 **Windows** (PowerShell):

```powershell
$env:ATLAS_UNINSTALL='1'; irm https://raw.githubusercontent.com/Deepakraj1207/atlas/main/install.ps1 | iex
```

🐧 **Linux:**

```sh
curl -fsSL https://raw.githubusercontent.com/Deepakraj1207/atlas/main/install.sh | ATLAS_UNINSTALL=1 sh
```

This removes the program (and on Windows its PATH entry). Your settings and saved data
are kept; [delete their folders](#️-settings-and-files) too if you want them gone. If you
made routines start with the PC (Scheduled Tasks › Notifications), turn that off there
first, or delete the `ATLAS` folder in Task Scheduler (Windows) or
`~/.config/systemd/user/atlas-*` (Linux).

---

## 🧭 First steps

### 1️⃣ Start ATLAS

Type `atlas`. You land on **Home**: what your PC is (model, parts, drivers, programs,
free space), live figures, what is running or waiting for you, its health and what is
coming up. Use **← → ↑ ↓** to move and **Enter** to open a part's card or the module
that does the job. The modules
are listed on the left; press a module's key to open it, and **← →** to move between its
tabs.

### 2️⃣ Scan your system

On Linux, press **4** for Program Remover and **s** to scan. Like every action, it first shows a **preview** of exactly
what will happen. Press **Enter** to go ahead or **Esc** to cancel. A scan only reads
information and takes a few seconds.

<img src="docs/images/preview.png" alt="The preview shown before a scan: what will happen, why, what will change, whether it is safe and whether it can be undone" width="820">

### 3️⃣ Browse, search and remove programs

Press **4** for **Program Remover**: every installed program in one list. Press **/**
to search (from any screen), **f** to show recent, large, Store or system programs,
**o** to sort, **Enter** for details and **u** to uninstall. Uninstalling follows six
steps:
- **Mode:** Normal, Silent or Forced.
- **Prepare:** the program is closed, and a restore point is made if you chose one.
- **Uninstall.**
- **Leftovers:** ATLAS searches for what the program left behind.
- **Review:** you choose which leftovers to remove.
- **Done.**

Starting needs the **r** key; Enter alone never uninstalls anything. Leftovers go to a
**Quarantine**, where they are kept for 7 to 30 days and can be restored. **Batch**
uninstalls several programs, one after the other. **Watched install** records what an
installer adds, so you can remove it cleanly later. **History** lists everything. On
Linux the package manager removes the program, after ATLAS checks what depends on it,
and Batch suggests what you could remove.

### 4️⃣ Check for updates

Press **5** for **Program Updater** and **c** to check. On Windows it asks winget and
Windows Update and groups what it finds: security, apps, Windows, Store, components and
development tools. Press **U** to update all, or **Space** to pick some and **u** to update
those. Every update is previewed first, then installs in the background from a queue (up
to three at a time); **p** pauses it and **x** cancels. The **Schedule** tab gets the
updates ready on a day and time you choose, and you confirm before they install.

On Linux, **Programs** asks APT, DNF or Zypper, Snap and Flatpak, and updates run in your
terminal through the package manager itself, so you see its real output.

### 5️⃣ Clean up and speed up

Press **8** for **Super Optimizer**:

- **Overview**: `Enter` analyzes the computer (junk files, startup programs, services
  and power mode) and gives a score out of 100, what it would be after optimizing, and
  what was found in each area. `o` shows the plan for **Optimize everything**: a restore
  point first (as administrator), then cleaning the recommended junk, turning off the
  startup programs most people don't need, the Balanced services profile and the best
  performance power mode when plugged in. It runs after a preview (then `r`, because
  files are deleted), step by step, and `u` undoes the startup, services and power
  changes afterwards (deleted files can't be brought back). Without administrator
  rights the restore point and the services are skipped.
- **Cleanup**: StellarHub's junk categories, measured when you open the tab: temporary
  files, Windows temporary files, thumbnails, crash dumps, Windows Update downloads,
  Delivery Optimization, the caches of Chrome, Edge, Brave, Opera, Firefox, Discord,
  Spotify and Steam, shader caches and the Recycle Bin (on Linux: the temporary folder,
  thumbnails, crash reports, browser and app caches, shader caches and the Trash).
  `Space` picks a category, `a` picks the recommended ones, `d` chooses how recent
  (1, 7 or 30 days) a temporary folder must be to be kept, `Enter` shows each folder
  and why it is kept, and `c` cleans after a preview (then `r`), with live progress
  (`x` stops between files). Temporary folders are decided folder by folder: anything
  changed recently, used by a running program, chosen to always keep (`x` in the
  details) or a link is kept whole. A browser or app that is open is skipped.
- **Startup**: the programs that start when you sign in. `Space` turns one off or on,
  the same way Task Manager (Windows) or your desktop's startup settings (Linux) do.
- **Services**: system services most people don't use (telemetry, fax, retail demo,
  remote registry…; on Linux printing, crash reports, modems, network discovery…).
  `p` picks StellarHub's **Balanced** or **Maximum** profile, `Space` switches one
  service, `a` applies after a preview. How each service started is saved first, and `u`
  puts it back exactly. Printing is left alone when printers are installed. Changing
  services needs administrator rights on Windows (sudo on Linux).
- **Registry** (Windows, off unless you turn on **Registry cleaner** in Settings):
  StellarHub's registry cleaner. It lists only entries that point to files that no
  longer exist (uninstallers, app paths, file types, startup entries, shared files and
  right-click menu entries), never one Windows protects. Everything is selected;
  `Space` and `a` (the whole group) change that, and `f` fixes them after a preview
  (then `r`). Each entry is backed up first and checked again just before it is
  deleted; `u` puts the backup back. Entries of the whole computer need administrator
  rights. It is never part of **Optimize everything**.
- **Repair**: the system's own repair tools, run in your terminal with their live
  output: check Windows files (`sfc`), repair the Windows image (`DISM`), check the
  disk, repair Windows Update, reset the network (saves your IP and DNS settings first;
  needs `r`), rebuild icons and fonts, restart File Explorer. On Linux: finish
  interrupted installs, repair the package database, clear the DNS cache, restart the
  network.
- **Performance**: Windows' own settings, read and changed where Windows keeps them:
  power mode plugged in and on battery, power plan, visual effects, Game Mode, GPU
  scheduling and each app's background permission. `Space` moves to the next choice
  after a preview; `o` opens the matching Settings page. On Linux: the power profile
  (power-profiles-daemon).
- **Debloat** (Windows): turn off Start suggestions, tips, lock-screen adverts and other
  promotions, and remove preinstalled apps such as Solitaire, News or sponsored games for
  your account (`Enter`, then `r`). Each can be installed again from the Microsoft Store.

### 6️⃣ Install apps

Press **6** for **App Hangar**, StellarHub's hangar on Windows. **Catalog** has 155
well-known apps in 10 categories: tick the ones you want (`space`, `a` for a whole
category), search the catalog or winget itself (`/`), choose for whom (`s`), then `i`
shows what will be installed and Enter starts it. Apps you already have are marked and
skipped. **Kits** has eight ready-made kits and your own: save a selection (`K`), share
it as a short code (`s`) or a file (`e`), and import either (`i`). **Queue** installs
one app after another (`p` pause, `x` cancel, `t` retry), and **History** keeps the last
60 batches. On Linux, App Hangar keeps its catalog of tools for your package managers.

### 7️⃣ Look after your computer

- **2 Live Monitor**: StellarHub's nine tabs, updated every second. **Overview** has a
  panel for the processor, graphics, memory, network and disk; **Processor** has the
  usage chart, frequency, temperature, busy threads, each core and the programs using
  the most; **Graphics** each adapter's usage, temperature and video memory; **Memory**
  in use, cached and free, the modules in their slots, committed memory and the kernel's
  pools; **Disks** read and write activity, each disk's health and the drives' space;
  **Network** the traffic and your connection (address, gateway, DNS, link speed);
  **Battery** the charge, time left and wear; **Processes** every process, with `/` to
  search, `o` to sort and `e` to end one after a preview; **Health** the devices with
  errors, the session's peak temperatures and the system's errors of the last 7 days.
  Hardware details and the log are read once, when a tab first needs them; `s` reads them
  again.
- **3 Driver Updater**: StellarHub's driver updater. **Updates** asks Windows Update for
  new drivers signed by Microsoft (or fwupd for firmware on Linux), ticks the ones Windows
  would install by itself, flags the risky ones (not connected, older, another kind or
  provider, optional) and installs the ticked ones after a preview and a restore point,
  step by step, then offers to restart in a minute. **All drivers** lists every device by
  class with its age, filters and search, its details, the versions kept on the PC (`b`
  goes back to an older one) and `e` to disable or enable it. **Problems** explains
  devices that aren't working, enables disabled ones and makes Windows forget devices no
  longer connected. **Backup** saves the manufacturer drivers to a folder, reinstalls or
  deletes a backup, and removes old copies left in the driver store. **History** is what
  Windows Update installed. Installing and changing devices need ATLAS run as
  administrator; ATLAS never asks for it itself.
- **7 Storage Checker**: StellarHub's storage checker. Scan a drive or a folder, then
  see it as a map of blocks (the bigger the block, the more space it takes, coloured by
  file type), as a folder tree, split up by file type, as its largest files, as
  duplicate files compared by content, and compared with the previous scan. Scanning
  changes nothing; a file sent to the Recycle Bin (Trash on Linux) is previewed and `u`
  puts it back.
- **0 Benchmark Testing**: StellarHub's benchmark. The full run measures the processor,
  memory and disk in about a minute, gives the PC a score (1,000 is a mid-range PC) and
  explains it: its tier, the part holding it back, and the change since last time. Each
  part has its own tab and test: the processor on one thread and on all of them, with
  what each core delivered; memory bandwidth and latency; the disk's sequential and
  random speed (like CrystalDiskMark) on the drive and file size you choose; the
  internet speed with Cloudflare's speed test, only when you ask. **Stress test** loads
  every thread for 1 to 30 minutes, checks every calculation, draws the temperature and
  clock, spots throttling and stops at 100 °C. **History** keeps every run. The graphics
  card can't be measured in a terminal.
- **- Device Tester**: StellarHub's seven tests. **Keyboard** draws your keyboard in six
  formats and seven layouts (the system's is detected), lights each key you press, counts
  keys held at once and warns about stuck or chattering keys; keys your keyboard lacks can
  be marked. **Screen** fills the terminal with nine patterns for dead pixels and
  uniformity and shows each screen's refresh rate. **Speakers** plays three notes on the
  left, right or both and a 20 Hz to 20 kHz sweep. **Microphone** shows the level and the
  waveform live and plays back five seconds. **Camera** lists the cameras and opens the
  camera app. **Mouse** counts every button, the wheel, double clicks and chatter, with a
  clicks-per-second test. **Controller** shows both sticks, the triggers, stick drift
  against a dead zone, the polling rate and every button, and runs the vibration motors.
  Nothing is recorded or sent anywhere.
- **= Scheduled Tasks**: routines that look after the PC on their own. A routine has
  triggers (a time, days of the week, a date, every few hours, the PC going idle or being
  locked, signing in, an app opening or closing, a download finishing, a drive filling
  up, the processor or memory staying busy, high temperature, low battery, being on
  battery, Wi-Fi, updates found and more), conditions that must hold, and actions
  (cleaning, the Recycle Bin, old downloads, duplicates, drivers, app and Windows
  updates, Defender, a restore point, repairs, a drive scan, power plans, game mode,
  closing or opening apps, a command, waiting, sleep or restart). **Routines** lists them
  with what they do and when they run next; `n` starts one from eight ready-made routines
  or a blank one. **Calendar** shows the week's timed runs. **Notifications** sets the
  system notifications, quiet hours, full screen and battery saver, the weekly report
  and its day, and whether routines start with the PC. **Log** shows each run, step by step, with the week's totals.
  Routines run while ATLAS is open, or in ATLAS's background process (`atlas
  -autopilot`) when it starts with the PC. **When a routine runs on its own, steps that
  only read run, and steps that change the PC are prepared and wait for you**: they show
  at the top of Routines, and run only after you confirm their preview with `r`.
  Once a week (from 18:00 on the day you choose, when you are at the PC) the **weekly
  report** sums up the week: space freed, apps and drivers updated, programs removed,
  problems fixed, scheduled task runs and health, with one tip. It opens from Home ›
  Recently or the palette ("Open the last weekly report"); Settings › General turns it
  off.

### 8️⃣ Check your privacy and security

Press **9** for **Privacy & Security**, in StellarHub's tabs:

- **Overview**: a score out of 100 and everything the other tabs found, most serious
  first. `Enter` opens the tab a finding came from; `p` lists the checks that passed;
  `f` (**Fix what is safe**) turns off, after a preview, the tracking settings that
  share more than they need to.
- **App permissions**: which apps used the camera, microphone or location, and when.
- **Protection**: antivirus, firewall, Windows updates, drive encryption, Secure Boot,
  the security chip, permission prompts and automatic sign-in (on Linux: firewall,
  encryption, Secure Boot and automatic updates), each with what to do. Checking
  changes nothing.
- **Network**: Remote Desktop, old file sharing and SSH, and which programs other
  computers can connect to.
- **Tracking**: StellarHub's 20 Windows privacy settings in five groups (ads and
  promotions; diagnostics and activity; Start, search and Settings; speech, inking and
  typing; location), each shown on or off. `Space` turns one off or back on after a
  preview; ATLAS notes the old value first and puts it back. Two need administrator
  rights and say so; ones your organization manages are shown but not changed. On Linux,
  GNOME's privacy settings.
- **Auto-starts**: what starts by itself outside the usual startup list (scheduled
  tasks, services, unusual Run entries, sign-in hooks and browser extensions; on Linux
  systemd units, cron jobs, autostart entries, `ld.so.preload` and `rc.local`), each
  marked suspicious, worth a look or fine, with the reasons. `Space` turns a scheduled
  task (or your own systemd unit) off or back on after a preview; `v` shows only what is
  worth a look.

### 9️⃣ See your AI tools

Press **.** for **AI Tools**: every MCP server, plugin and skill set up in Claude Code,
Claude Desktop, Cursor, VS Code, Windsurf, Gemini CLI and Codex, in one list. Turn Claude
Code plugins on or off, and remove MCP servers and skills you don't use, each after a
preview. ATLAS keeps a backup of every file it changes and never shows an MCP server's
keys or environment.

> 💡 Press **?** on any screen to see its keys. Press **m** for **Advanced mode** (package
> IDs, paths and the exact commands) and **t** for the light theme.

<sub>Screenshots: ATLAS 0.2.0 at 120×30 on Ubuntu, before the StellarHub layout. On
Windows it shows your Windows version and your Windows apps.</sub>

---

## 🧩 Features

ATLAS is laid out like [StellarHub](https://github.com/estebanarosemena/StellarHub): the
same twelve modules in the same order, each with StellarHub's tabs. ATLAS adds AI Tools and
Settings. A module shows only the tabs ATLAS can fill so far; the rest are on the way.

| Key | Module | Tabs today | What it does |
|---|---|---|---|
| `1` | 🏠 **Home** | | This PC (model, parts, facts), live figures, components with their cards, what to review, health, coming up and recently |
| `2` | 📈 **Live Monitor** | Overview, Processor, Graphics, Memory, Disks, Network, Battery, Processes, Health | Each part of the computer live, every process, and the devices and errors that need a look |
| `3` | 🧩 **Driver Updater** | Updates · All drivers · Problems · Backup · History | New signed drivers from Windows Update installed after a restore point; every driver with its age and older versions; devices that aren't working; driver backups and old copies; what was installed |
| `4` | 📋 **Program Remover** | Programs · Batch · Watched install · Quarantine · History | Uninstalls programs (normal, silent or forced), finds their leftovers and keeps them in a quarantine you can restore from; Linux removes through the package manager after re-checking what depends on it |
| `5` | ⬆️ **Program Updater** | Overview · Programs · Windows · Store · Components · Development · Schedule | Checks winget and Windows Update (Linux: APT, DNF or Zypper, Snap and Flatpak), pip and npm. Installs from a queue, ignores or pins versions, pauses Windows Update, and keeps a schedule in Scheduled Tasks |
| `6` | 🎁 **App Hangar** | Catalog · Kits · Queue · History | 155 apps and 8 kits installed with winget from one queue, share codes and kit files, history of the last 60 batches (Linux: Catalog · History) |
| `7` | 💾 **Storage Checker** | Map · Folders · File types · Largest · Duplicates · Compare | What takes up space: a map of the drive, the folder tree, file types, the largest files, duplicates, and what changed since the previous scan |
| `8` | 🧹 **Super Optimizer** | Overview · Cleanup · Startup · Services · (Registry) · Repair · Performance · Debloat | A score and Optimize everything; junk files (temporary files, caches, crash dumps, Recycle Bin); startup programs; services with StellarHub's profiles; the system's repair tools; power and visual settings; preinstalled apps and adverts |
| `9` | 🛡️ **Privacy & Security** | Overview · App permissions · Protection · Network · Tracking · Auto-starts | A score and everything found; recent camera, microphone and location use; protection checks in plain words; what other computers can reach; the 20 Windows privacy settings; what starts by itself and how suspicious it looks |
| `0` | 🏁 **Benchmark Testing** | Overview · Processor · Graphics · Memory · Disks · Network · Stress test · History | A score for the PC and what it means; each part's test; the internet speed; a stress test with live heat, clock and throttling; every result over time |
| `-` | 🎛️ **Device Tester** | Keyboard · Screen · Speakers · Microphone · Camera · Mouse · Controller | Every key on your layout, dead pixels and the refresh rate, left and right speakers and a sweep, the microphone's level, the camera, every mouse button and clicks per second, game controllers with drift and vibration |
| `=` | 🗓️ **Scheduled Tasks** | Routines · Calendar · Notifications · Log | Routines that check, clean and update on a schedule or when something happens; what changes the PC waits for you |
| `.` | 🧰 **AI Tools** | | The MCP servers, plugins and skills in your AI apps; turn plugins on or off, remove servers and skills, with a backup |
| `,` | ⚙️ **Settings** | Appearance · Home · Profiles · General · Tools · Data · Backups · Shortcuts · Administrator · Updates · About | Mode, theme, colours and corners; where ATLAS opens; what the Gaming and Quiet profiles do; analyzing automatically, refresh rate, previews and AI explanations; Windows' own tools; export, import and reset; restore points, System Protection and ATLAS's own backups in one place; checking for a new ATLAS (Linux: no Profiles or Tools, and Backups lists only ATLAS's backups) |

| | Also | |
|---|---|---|
| 🤖 | **AI explanations** | Optional, off by default: ask an AI to explain an app ([details](#-ai-explanations-optional)) |
| 🎨 | **Comfort** | Simple and Advanced modes, dark and light themes, help on every screen, works from 40×10 up |

---

## 🛡️ Safety promises

- ✅ ATLAS changes your computer **only** when you ask (installing, updating or removing
  software, clearing caches, ending a program, switching a startup program or a privacy
  setting, running a routine) and **only after you confirm a preview** that lists every
  change. Settings it changes can be put back exactly.
- ✅ Removals and clean-ups need the **r** key. Enter alone never deletes anything.
- ✅ Package managers run in your terminal, so **you** answer their prompts (your sudo
  password, a Windows permission dialog). ATLAS never answers for you, and never accepts
  agreements on your behalf.
- ✅ No `-y`, purge, force or delete-data flags, ever. Your settings and data in other
  apps are kept.
- ✅ After a removal or update, ATLAS checks the computer again. Anything it can't
  confirm stays listed.
- ✅ Routines that run on their own never change the PC without you: they only read, and
  prepare the rest for you to review.
- ✅ Every action is recorded. Removals are listed in **Program Remover › History**,
  installs in **App Hangar › History**, drivers in **Driver Updater › History** and
  routines in **Scheduled Tasks › Log**.

---

## ⌨️ Keyboard

| Key | Action |
|---|---|
| `↑` `↓` · `Enter` | Move through the list on screen · choose |
| `Esc` | Back: close what's open, then move to the module list (`↑` `↓`, `Enter` to open) |
| `1`–`9`, `0`, `-`, `=`, `.`, `,` · `Tab` | Jump to a module (see the table above) · next module |
| `←` `→` | Next / previous tab in a module |
| `Ctrl+K` · `/` | The command palette: type to find a module, a section or an action, `↑` `↓` to choose, `Enter` to open or run it (`/` searches the list itself in Program Remover, Processes and the App Hangar catalog) |
| `Ctrl+P` | Profiles (Windows): Normal, Gaming or Quiet, each previewed before it switches |
| `?` | Help for the current screen |
| `m` · `t` | Simple / Advanced mode · dark / light theme (both remembered) |
| `PgUp` `PgDn` | Scroll when a screen doesn't fit |
| `x` | Stop a running scan, check, analysis, benchmark or stress test (nothing is changed) |
| `q` | Quit |

<details>
<summary><b>Keys on each screen</b></summary>

| Screen | Keys |
|---|---|
| 📈 Live Monitor | `↑/↓` scroll a tab · Processes: `/` search, `o` sort by processor, memory or name, `e` end a process (with a preview) · `s` read the hardware details or Health again |
| 🧩 Driver Updater | Updates: `s` search, `x` cancel, `Space` tick, `a` all or none, `Enter` install (with a preview), `b` restart in 1 minute or cancel it · All drivers: `Enter` open or close a class, `v` filter, `f` search, `e` disable or enable, `b` go back to an older version, `o` Device Manager · Problems: `Enter` find a driver, enable or remove, `a` remove all disconnected, `s` check again · Backup: `c` create, `f` folder, `Enter` reinstall, `o` open, `d` delete or remove ticked copies (`r` confirms) · History: `s` sort |
| 📋 Program Remover | `/` search · `Enter` details · `f` filter · `o` sort · `u` uninstall (preview, `r`) · Review: `Space` select, `a` whole group, `r` remove · Done: `u` undo · Batch: `Space`, `a` all, `m` mode, `u` uninstall · Watched install: `n` start, `f` finish · Quarantine: `p` days, `u` restore, `d` delete, `E` empty |
| ⬆️ Program Updater | `c` check · `U` update all · `Space` select · `u` update · `Enter` release notes · Queue: `p` pause, `x` cancel, `t` retry, `i` open installer, `C` clear · Programs: `i` ignore version, `s` stay on version, `f` show · Windows: `w` weeks, `p` pause · Store: `t` automatic updates · Schedule: `Space` on/off, `←/→` change · Linux Programs: `u` update all, `Enter` update selected |
| 🎁 App Hangar | Catalog: `Space` select · `a` whole category · `[` `]` category · `f` filter · `/` search · `s` for whom · `n` skip installed · `i` install · `K` save kit · `C` clear · `u` undo · `c` check again · Kits: `Enter` add · `c` customize · `s` share code · `e` export · `i` import · `d` delete · Queue: `p` pause, `x` cancel, `Enter`/`t` retry, `i` open installer, `Del` remove · History: `Enter` retry or again, `K` kit, `C` clear |
| 💾 Storage Checker | `↑` `↓` choose · `Enter` scan · `x` stop · Map: `Enter` zoom in, `Backspace` up, `c` highlight a type, `f` free space, `v` view in Folders, `s` scan again, `n` another drive · Folders: `Enter` open or close, `c` collapse all · File types: `Enter` highlight on the map · Largest: `d` send to the Recycle Bin, `f` filter · Duplicates: `s` minimum size, `Enter` find or keep this copy, `d` delete the other copies, `a` delete all copies · everywhere: `o` show in file manager, `s` sort, `u` undo |
| 🧹 Super Optimizer | Overview: `Enter` analyze, `o` optimize everything (then `r`), `u` undo · Cleanup: `s` measure, `Space` select, `a` recommended, `n` none, `d` days, `Enter` details (`Space` keep this time, `x` always skip), `c` clean (then `r`), `x` stop · Startup: `Space` turn on or off · Services: `p` profile, `Space` switch, `a` apply, `u` undo, `v` filter · Registry: `Space` select, `a` group, `f` fix (then `r`), `u` restore the backup · Repair: `Enter` run · Performance: `Space` next choice, `o` open in Settings · Debloat: `Space` turn a setting on or undo it, `Enter` remove an app (then `r`) |
| 🛡️ Privacy & Security | `↑` `↓` choose · `s` check again · Overview: `Enter` open its tab, `f` fix what is safe, `p` checks passed · Tracking: `Space` turn a setting off or on · Auto-starts: `Space` turn a task off or on, `v` only worth a look |
| 🏁 Benchmark Testing | `Enter` run the tab's test (full run, disk, network and stress test with a preview) · `x` cancel · Disks: `↑` `↓` drive, `s` file size · Stress test: `↑` `↓` duration · History: `v` chart, `d` delete (then `r`), `c` clear all (then `r`) |
| 🎛️ Device Tester | Keyboard: `Enter` start (it takes every key; hold `Esc` for a second to end), `f` format, `g` language, `w` the system's layout, `k` mark missing keys, `c` reset · Screen: `Enter` full screen, `Space` next pattern, `Esc` exit · Speakers: `[` `]` left and right, `Enter` both, `s` sweep, `↑/↓` volume · Microphone: `Enter` allow, `r` record 5 s, `↑/↓` device, `Esc` turn off, `o` privacy settings · Camera: `Enter` open the camera app · Mouse: `Enter` start, `Esc` end · Controller: `[` `]` dead zone, `v` vibrate, `<` `>` motor strength, `n` next controller, `c` reset |
| 🗓️ Scheduled Tasks | Routines: `n` new, `Enter` edit, `Space` on or off, `r` run now (with a preview), `d` duplicate, `p` pause until tomorrow, `x` delete (then `r`), `b` start with the PC; on something prepared: `Enter` review, `x` forget · Editor: `Enter` change or add, `←/→` change, `[` `]` move, `x` remove, `s` save, `Esc` twice to leave · Calendar: `[` `]` week, `w` this week · Notifications: `Enter` or `←/→` change · Log: `f` filter, `Enter` details, `c` clear (then `r`) |
| ⚙️ Settings | `↑` `↓` choose · `Enter` or `Space` change, turn on or off, or type (`Enter` to keep, `Esc` to cancel) · `←` `→` section · Backups: `Enter` on the card creates a restore point (or turns protection on), `e` change space (`←` `→`), `c` create, `o` System Restore or open a backup's folder, `d` delete (a restore point: then `r`), `u` undo a Super Optimizer backup, `x` delete old ones, `s` refresh |
| 🧰 AI Tools | `←` `→` type · `Space` turn a plugin on or off · `r` remove (with a preview) · `s` read again |
| 👀 A preview | `Enter` go ahead · `r` go ahead with a removal · `Esc` cancel · `m` show technical details |
| ⏳ While updates run | `Ctrl+C` stop; nothing further starts |

</details>

---

## 🤖 AI explanations (optional)

Off by default. When on, press **e** on an app in Program Remover to ask an AI what it is and
whether it matters. You always see **exactly what will be sent** first, and your user
name, home folder and computer name are removed. Answers are advice only: ATLAS never
runs anything they suggest.

| | ☁️ Claude (Anthropic) | 🏠 Ollama (local) |
|---|---|---|
| Where it runs | Anthropic's servers | Your own computer |
| Cost | Billed to **your Anthropic API account** by the token (a Claude.ai subscription doesn't cover it); the preview shows the most one question can cost | Free |
| Needs | `ANTHROPIC_API_KEY`, or `ant auth login` | [Ollama](https://ollama.com) and a model (`ollama pull llama3.2`) |

Turn it on in **Settings** (press **,**), or in the settings file:

```yaml
ai:
  enabled: true
  provider: ollama          # or anthropic (the default)
  model: llama3.2           # for Ollama: a model you've pulled
  # ollama_url: http://localhost:11434
  # max_output_tokens: 4096 # answer length limit, 1024–16000
```

---

## ⚙️ Settings and files

| | 🪟 Windows | 🐧 Linux |
|---|---|---|
| ⚙️ Settings | `%AppData%\atlas\config.yaml` | `~/.config/atlas/config.yaml` |
| 🗄️ Saved data | `%LocalAppData%\atlas\atlas.db` | `~/.local/share/atlas/atlas.db` |
| 📝 Log | `%LocalAppData%\atlas\logs\atlas.log` | `~/.local/state/atlas/logs/atlas.log` |
| 🗓️ Routines, their log and settings | `%LocalAppData%\atlas\routines*.json`, `notify.json` | `~/.local/share/atlas/routines*.json`, `notify.json` |
| ↩️ Backups (services, registry) | `%LocalAppData%\atlas\optimizer\` | `~/.local/share/atlas/optimizer/` |

**Command-line options**

| Option | What it does |
|---|---|
| `atlas -version` | Print the version, commit and build date |
| `atlas -selftest [-report file.md]` | Check ATLAS against this computer and optionally write a report. Read-only; doesn't touch your ATLAS data |
| `atlas -config <path>` | Use a specific settings file |
| `atlas -autopilot` | Run your routines in the background with no window, until you sign out. Scheduled Tasks starts it for you when routines start with the PC |
| `ATLAS_HOME=<folder>` | Keep settings, data and logs in one folder (portable use) |

---

## ❓ Troubleshooting

<details>
<summary><b>"atlas" isn't recognised after installing</b></summary>

Open a **new** terminal window: the installer adds ATLAS to your PATH, and terminals that
were already open don't see the change. On Linux, if the installer said `~/.local/bin`
isn't on your PATH, run the line it showed, then open a new terminal.

</details>

<details>
<summary><b>Updates says winget is waiting for its agreements</b></summary>

winget asks you to accept its source agreements once. Open a terminal, run
`winget list`, answer the question, then check again in ATLAS. ATLAS never accepts
agreements for you.

</details>

<details>
<summary><b>Windows SmartScreen warns about atlas.exe</b></summary>

ATLAS isn't code-signed yet, so SmartScreen may warn about an `atlas.exe` downloaded with
a web browser. Choose **More info → Run anyway** if you trust the download. You can check
the file against `SHA256SUMS` from the release first.

</details>

<details>
<summary><b>Another "atlas" command starts instead</b></summary>

The MongoDB Atlas CLI also installs a command called `atlas`; whichever comes first on
your PATH wins. The installer warns when it sees another one. Run ATLAS by its full path,
or remove the other one.

</details>

<details>
<summary><b>Something looks wrong</b></summary>

Run `atlas -selftest -report atlas-report.md` and open an
[issue](https://github.com/Deepakraj1207/atlas/issues) with the report attached. The
report is read-only and changes nothing. It lists what ATLAS could read on your computer,
including the names of installed software and folder paths that contain your user name,
so read it before sharing and remove anything you'd rather keep private.

</details>

---

## 🛠️ Build from source

ATLAS needs **Go 1.27.4** (the version in `go.mod`).

```sh
git clone https://github.com/Deepakraj1207/atlas.git
cd atlas
go build -o atlas ./cmd/atlas     # Windows: go build -o atlas.exe ./cmd/atlas
./atlas
```

Checks before a change:

```sh
export GOTOOLCHAIN=local
gofmt -l . && go vet ./... && go test ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/atlas
```

📚 More: [`PROJECT_STATE.md`](PROJECT_STATE.md) (status) · [`DECISIONS.md`](DECISIONS.md)
(why things are the way they are) · [`TEST_STATUS.md`](TEST_STATUS.md) (what's tested) ·
[`docs/RELEASING.md`](docs/RELEASING.md) (making a release).

---

<div align="center">

📄 [GNU GPL v3.0](LICENSE) · Copyright © 2026 Deepakraj1207 · Modelled on [StellarHub](https://github.com/estebanarosemena/StellarHub) by Esteban Arosemena (GPL v3.0); parts are adapted from it.

</div>

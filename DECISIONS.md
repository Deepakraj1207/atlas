# ATLAS — Decisions

Short, dated records of choices that shape the code.

## 2026-11-11 — Phase 1

- **D1. Module path** `github.com/deepakraj1207/atlas`; everything under
  `internal/` except `cmd/`. Nothing is importable by third parties yet.
- **D2. Library versions** Bubble Tea v1.3.x, Lip Gloss v1.1.x, yaml.v3. The v2
  Charm line is still pre-release; v1 is stable on Windows. Bubbles is not yet
  imported (no list/input components in Phase 1) and will be added in Phase 2.
- **D3. Explicit themes, not terminal-adaptive colours.** Users choose dark or
  light and the choice is persisted. Adaptive colours would silently override it.
- **D4. Help and action preview replace the content area** instead of
  compositing over it. True z-layering needs ANSI-aware cell compositing; not
  worth it in Phase 1. Header, navigation and footer stay visible so context is
  never lost.
- **D5. Config is never written silently.** Loading never creates or rewrites
  the file. Saving happens only when the user changes a setting and the status
  bar reports success or failure. If the existing file was malformed it is
  backed up to `config.yaml.bak` before being replaced. Writes are atomic
  (temp file + rename).
- **D6. Malformed config degrades to defaults and is surfaced** in the status
  bar on startup and on the Settings screen (raw error only in Advanced mode).
  Unknown values such as `theme: purple` fall back per field with a warning
  rather than failing the whole file.
- **D7. Logging** is JSON lines via slog, appended to `atlas.log`. No rotation
  yet. Nothing is ever written to stdout/stderr while the TUI runs; if the log
  file cannot be opened, a discard logger is used and Settings says so.
- **D8. Paths**: config in `os.UserConfigDir()/atlas`; logs in
  `%LocalAppData%\atlas\logs` on Windows and `$XDG_STATE_HOME` or
  `~/.local/state/atlas/logs` elsewhere. `ATLAS_HOME` overrides both.
- **D9. Action preview is a core type** (`core.ActionPlan`) so every future
  consequential action must state what happens, why, what changes, whether it
  is safe, and whether it is reversible. Technical detail is a separate field
  shown only in Advanced mode.
- **D10. Phase 1 quick actions open the preview and stop.** Each plan is marked
  unavailable, names the phase that delivers it, and says nothing has changed.
  No fake progress, no fake results.
- **D11. No sample inventory data anywhere.** Home figures render as "not yet
  scanned" / "never". Empty states say what the section will do and which phase
  delivers it.
- **D12. Section navigation is global; in-screen movement is local.** Tab,
  Shift+Tab and digits always change section; arrows and Enter go to the
  current screen. Avoids a separate "focus the sidebar" mode.
- **D13. Root-level scrolling with visible indicators.** Screens render at full
  height; the root clips to the terminal and swaps the first/last line for
  "more above/below" markers. PgUp/PgDn scroll. Nothing is cut off silently.
- **D14. Tab bar density tiers** (full names, short names, digits + current
  name) chosen by measured width so all nine shortcuts are always visible.
- **D15. Tests drive the model through `Update` with real key messages** and
  resolve returned commands synchronously, so persistence is asserted against
  the real config file. No snapshot tests of rendered output; only presence of
  key phrases, to avoid churn when styling changes.

## 2026-11-12 — Phase 2

- **D16. SQLite via modernc.org/sqlite v1.46.1.** Pure Go, so Windows builds keep
  `CGO_ENABLED=0`. v1.46.2 and later require Go 1.25; the toolchain here is
  1.24.7, so the version is pinned. Always build with `GOTOOLCHAIN=local` to
  stop `go get` from silently raising the go directive.
- **D17. Only the latest software list is kept.** Each saved scan replaces the
  list; scan summaries and activity are kept. "What changed since last scan"
  can add a second snapshot later without a schema rewrite.
- **D18. Failed, cancelled and "nothing to scan" results never replace the saved
  list.** A partial scan does replace it, and is flagged on Home, in My Software
  and in Activity History.
- **D19. Read files instead of running commands where possible.** dpkg status,
  apt extended_states, Scoop manifests and Chocolatey .nuspec files are read
  directly. That is faster and avoids version differences such as
  `choco list` changing meaning in Chocolatey v2.
- **D20. winget runs with `--disable-interactivity` and never accepts source
  agreements on the user's behalf.** If winget needs attention, the scan reports
  it as a source that couldn't be read.
- **D21. winget table columns come from header positions measured in terminal
  cells.** This handles localized headers and wide characters. Truncated IDs and
  local IDs (ARP\, MSIX\) are dropped because they can't be used later.
- **D22. Merge rule:** same normalized name and compatible version (equal, or
  one unknown, or a truncated prefix). The same program at two versions stays
  two entries. Earlier sources win; the registry is first on Windows.
- **D23. Apps vs system components** is a heuristic: libraries, runtimes,
  redistributables, apt auto-installed packages, required/important priority,
  snap bases, flatpak runtimes. Components are hidden by default and never
  deleted from the data. The heuristic is documented and tested.
- **D24. "Preview read-only actions" (`confirm_actions`)** can skip the preview
  only for actions that change nothing. Anything with `WhatChanges` always asks.
- **D25. Screens may opt into `SelfScrolling` and `InputCapturer`.** Lists manage
  their own cursor; the search box receives `q`, digits and `m` as text.
- **D26. Previews and help scroll** with arrows and PgUp/PgDn and show
  "more above/below" markers. Nothing is clipped silently.
- **D27. Saving a scan uses a non-cancellable context.** Once results are in,
  stopping or quitting can't leave a half-written list. SQLite transactions
  make each save atomic either way.

## 2026-11-12 — Phase 3

- **D28. Updates run in the user's terminal.** ATLAS hands the terminal to each package
  manager with Bubble Tea's exec support. The package manager prints its own output
  and asks its own questions. That is the only faithful way to support sudo
  passwords, Windows UAC, winget licence agreements and apt's own confirmation.
  ATLAS records exit codes and durations, not the output itself.
- **D29. ATLAS never answers for the user.** No `-y`, `--accept-package-agreements`
  or `--accept-source-agreements`. Package managers ask, and the user answers.
- **D30. Elevation is explained, never requested by ATLAS for itself.** On Linux,
  privileged commands are wrapped in `sudo` unless ATLAS already runs as root. On
  Windows, winget installers may show UAC. Chocolatey and global Scoop updates are
  blocked, with a reason and the command, unless ATLAS runs as administrator.
- **D31. Held packages are shown but never updated.** That covers winget pins and
  explicit-target packages, `choco pin`, `scoop hold` and `apt-mark hold`.
- **D32. Checks use each manager's existing metadata.** APT and DNF don't refresh
  their lists during a check because that needs root. Scoop compares with local
  buckets. If APT has never downloaded lists, the check fails with an explanation
  instead of reporting "up to date".
- **D33. `core.SourceError`** lets a source fail with a plain message and a technical
  detail, for example "No package information downloaded yet" with "run sudo apt update".
- **D34. Only the latest update check is kept.** Applied updates are removed from it.
  Failed and cancelled checks don't replace it; a failed check is kept in memory for
  the session so the Updates screen can explain what went wrong.
- **D35. Ctrl+C during updates** reaches the package manager as usual. ATLAS catches
  the signal, lets that command stop, starts nothing further, and records "stopped".
- **D36. Scans and update checks are mutually exclusive.** Only one background task
  runs at a time, and `x` stops it.
- **D37. Rollback is stated honestly per manager.** Snap and Scoop can revert. winget,
  Chocolatey, APT and DNF need a specific older version, if the source still has it.

## 2026-11-12 — Phase 4

- **D38. Analysis is a single, explicit action.** "Analyze My Software" reads the extra
  sources, applies the rules and saves the result. Smart Analysis and Dependencies both
  show the latest result. It has a preview and an Activity History entry like
  everything else, and it requires a saved scan.
- **D39. The analysis result is stored as one JSON document (schema v3).** It's derived
  data, always read and written whole, and its shape will grow. Only the latest is kept,
  and it is removed when the software list is cleared.
- **D40. Built-in support table, dated and sourced.** It covers Python, Node.js, .NET
  and Visual C++, as of 2026-11. Every finding shows its source so users can verify it.
  Month-only dates count as the end of that month. "Ending" means within 183 days.
  The table must be reviewed with each release.
- **D41. Java support isn't judged.** It depends on the vendor (Oracle, Temurin,
  Microsoft, distributions), so a single date would mislead.
- **D42. Distro-packaged runtimes past upstream end-of-life are "worth knowing", not
  "attention".** Distributions often keep patching them. The finding says so and
  points to the distribution's policy.
- **D43. No inference from missing data.**
  - Usage: only Windows UserAssist records with a timestamp count. Absence of a record
    is never "unused". Matching is by install folder, never a drive root.
  - Dependencies: when the source keeps no records (Windows installers), the runtime
    shows "not recorded" and "treat it as needed".
- **D44. Distro package names are compared exactly.** Versions inside names
  (`clang-18`, `python3.12-venv`) mark different packages, not versions of one. Other
  sources use a normalised product key that ignores versions and architecture.
- **D45. Only hard requirements count as dependencies** (dpkg Depends/Pre-Depends,
  RPM requires, Chocolatey dependency, Scoop depends). "Nothing else needs it" says that
  recommendations aren't counted.
- **D46. Database reads inside a cancellable task use an uninterruptible context.**
  Stopping applies to the slow external sources; a cancel at the very start must read
  as "stopped", never as a save error. This was found by the race detector's timing.

## 2026-11-12 — Phase 5

- **D47. Shared terminal handover.** The update job moved to `internal/handover`
  and serves updates and cleanup. Steps carry an action (update, remove, clean), so
  terminal output and summaries use the right verb.
- **D48. Destructive previews need `r`.** For removals and clean-ups, Enter only
  explains how to go ahead. A deliberate, different key stops muscle memory from
  confirming a deletion. Read-only previews still use Enter, and `r` doesn't confirm them.
- **D49. Fresh dependency check for every removal plan.** dpkg, RPM, Chocolatey and
  Scoop records are re-read at plan time, never taken from the saved analysis.
  Dependents that are part of the same plan don't block it.
- **D50. What ATLAS will never remove:**
  - packages the system marks Essential or required, or that DNF protects;
  - tools ATLAS or the OS rely on (sudo, package managers, winget/App Installer,
    kernels, bootloaders, Edge and WebView2, ssh server);
  - runtimes and system components with no dependency records;
  - software known to more than one Windows package manager, since ATLAS can't
    know which one owns it.
  Each block names its reason. Safety reasons are reported before "which tool" reasons.
- **D51. Program-only entries on Windows are removed with `winget uninstall --name
  <exact> --exact`.** That runs the program's own uninstaller, as Windows Settings
  would. Entries with a winget ID use `--id`.
- **D52. No flags that skip questions or delete data.** No `-y`, `--purge`, `--force`,
  `--delete-data` or silent switches. APT, DNF, Flatpak and Chocolatey ask for themselves.
  Settings and app data are kept: Scoop persist, ~/.var/app, APT config files, and
  Snap's 31-day snapshots.
- **D53. Clean-ups list their exact targets first.** APT autoremove targets come from
  `apt-get -s autoremove` (simulation, no root) and DNF's from `repoquery --unneeded`.
  At run time the package manager recomputes and shows its list before asking. That
  is stated in the preview.
- **D54. After removals, the saved list drops removed items, and Smart Analysis is
  marked stale** (latest removal is newer than the analysis).

## 2026-11-12 — Phase 6

- **D55. The catalogue is embedded YAML (`internal/discover/catalog.yaml`), dated and
  validated strictly at load.** A bad entry fails the test suite, not a user's session.
  Only free, widely used tools are listed, and only package IDs believed correct as of
  2026-11. Where unsure (for example GIMP's winget ID after 3.0, or 7-Zip on DNF), the
  package is left out rather than guessed.
- **D56. Every Windows tool must have a winget package**, the default on Windows 11.
  Linux prefers the distribution's own manager, then Flatpak, then Snap.
- **D57. Suggestions are local and explained.** They come only from the saved software
  list: "because you have X", or "useful for almost everyone" for a few essentials.
  Installed tools are never suggested. No network calls are made.
- **D58. Recognising installed tools** uses product keys ("+" becomes "plus", so
  Notepad++ is not Notepad) and package IDs per manager. Version stripping keeps leading
  digits ("7-Zip"); this was also fixed in Smart Analysis.
- **D59. Managers that can't install here are blocked during assessment, not at the
  last step**: Chocolatey without admin, APT without package lists, Flatpak without
  Flathub. That lets the next manager be chosen, and every block is explained.
- **D60. A missing Scoop bucket is added as a visible step in the preview.** Classic
  snaps say they get full system access.
- **D61. "Find New Tools" on Home opens Discover directly**, because opening a screen
  changes nothing. Installing still needs a preview. Install previews use Enter, like
  updates: installing isn't a deletion.
- **D62. Installed tools are remembered for the session** until the next scan adds them
  to My Software, so Discover doesn't offer them again.

## 2026-11-13 — Windows verification

- **D63. `atlas -selftest`** runs every read-only part of ATLAS against the real
  computer and writes a Markdown report. It uses a throwaway database in a temporary
  folder, so the user's ATLAS data is never touched, and it plans but never runs
  removals and installs. It's how ATLAS is verified on machines no one can drive
  interactively.
- **D64. Windows CI on windows-2025 and windows-2022.** Windows-only tests use the real
  registry, console processes and UserAssist. CI installs Scoop so those paths see real
  data, and publishes the tested `atlas.exe`.
- **D65. Programs installed through Chocolatey or winget appear twice on Windows** (the
  manager's record and Windows' own entry). They are joined when the product key matches
  and the versions are numerically equivalent (26.05 = 26.5.0). Different versions are
  not joined, because the evidence is ambiguous, and are reported as "listed twice …
  record may be out of date". Scoop apps are portable and never joined this way.
- **D66. Windows HRESULT exit codes are shown in hex,** and when a tool prints its error
  to stdout (winget does), that message is used. winget's pending source agreements
  (0x8A150046) get a plain explanation and instructions; ATLAS still never accepts them.
- **D67. winget's read of a Windows entry is joined regardless of version.** For
  desktop programs, `winget list` reads Windows' installed-programs entries and shows
  its catalogue's version, so a version mismatch says nothing. The join needs the name to
  belong to exactly one Windows entry and one winget entry, and skips MSIX and Store
  records. Items carry an `Origin` for this; it isn't saved.
- **D68. Scoop metadata is read under both names** (`scoop-manifest.json`, and
  `manifest.json` from older Scoop), and an installed app whose metadata can't be read
  is listed with the version folder's name instead of being skipped.
- **D69. `tools/conharness`** drives ATLAS in a real Windows pseudo-console. It's a
  separate module, so ATLAS doesn't depend on it.

## 2026-11-13 — Phase 7: release and AI explanations

- **D70. MIT licence, version 0.1.0.** Chosen by the user. `atlas -version` prints the
  version, commit and build date; release builds set them with `-ldflags`, other builds
  fall back to the Git details Go records.
- **D71. winget package `Deepakraj1207.ATLAS`, moniker and command `atlas`.** winget
  requires a `Publisher.Name` identifier, so a bare `atlas` (the user's wish) isn't
  possible; the moniker keeps `winget install --moniker atlas` working. A portable zip
  (`InstallerType: zip`, nested portable `atlas.exe`) needs no installer and no admin
  rights. `tools/release` writes the three manifests in the winget-pkgs layout; they
  pass `winget validate` on the user's Windows 11 PC. Submitting them to
  microsoft/winget-pkgs stays a manual step for the user.
- **D72. Linux packages are named `atlas-lifecycle`.** Fedora already ships a package
  called `atlas` (the ATLAS maths library numpy depends on); an .rpm of the same name
  would be treated as its upgrade. The command is still `/usr/bin/atlas`; dpkg and rpm
  refuse to overwrite another package's file. Packages are built with the distributions'
  own `dpkg-deb` and `rpmbuild`, not a third-party packager.
- **D73. Releases are drafts.** A `v*` tag builds, tests and checks every file (the zip
  runs and validates with winget; the .deb and .rpm install, run and remove on Ubuntu and
  Fedora) and creates a draft GitHub release. A person publishes it. `winget-check`
  then installs the published release from its manifests on a clean Windows machine.
- **D74. The catalogue check is manual.** `tools/catalogcheck` looks each Discover
  package ID up with its own package manager (Flathub through its public API) and
  reports found / missing / not checked; ATLAS never does this at runtime.
- **D75. Go 1.27.4.** Go 1.24 is out of support, and the official Anthropic Go SDK
  (v2) needs Go 1.25 or later. `GOTOOLCHAIN=local` still applies once 1.27.4 is
  installed. Other dependencies were not upgraded.
- **D76. AI explanations are off by default and always previewed.** When turned on in
  Settings, `e` on a Smart Analysis finding or an app in My Software opens a preview of
  the exact text that would be sent: names, versions, publisher, package ID and ATLAS's
  own wording, never install paths (which can contain the user's name) or the rest of
  the software list. Sending is listed under "What will change", so the preview appears
  even with read-only previews turned off. It uses the official Anthropic Go SDK,
  `claude-opus-5-5` (overridable as `ai.model`) at low effort, with Anthropic's
  server-side refusal fallback. The key comes from `ANTHROPIC_API_KEY`
  (or an `ant auth login` profile); ATLAS never stores it. Answers are labelled as written
  by AI, `x` stops a question, and every question (answered, failed or stopped) is
  recorded in Activity History with what was sent.

## 2026-11-14 — Engineering audit remediation

- **D77. Removal fails closed when dependency records can't be verified.** `PlanRemoval`
  used to discard each dependency source's status, so a source that failed or timed out
  looked like one that keeps no records, and an ordinary app was allowed through. Now every
  dependency source declares the inventory source it covers (`analysis.DependencySource`),
  its outcome is kept, and an item is refused when any source it came from that keeps
  records was unavailable, failed, timed out, was stopped, came back empty, or doesn't list
  the package. Every such source must agree nothing else needs the item. Items from sources
  that keep no records (Windows' installed-programs list, winget, Snap, Flatpak) keep the
  existing rule: apps allowed, runtimes and components refused. The same work fixed Scoop
  matching: its graph uses bare app names while inventory uses `bucket/app`, so Scoop
  dependents were never seen (`analysis.GraphKey`).
- **D78. RPM packages are changed with the distribution's own tool.** RPM used to be
  mapped straight to DNF for removals, updates, installs and clean-up, so openSUSE got
  `sudo dnf remove …`. `platform.RouteRPM` reads `/etc/os-release` (`ID`, `ID_LIKE`):
  Fedora, RHEL and relatives (Rocky, Alma, CentOS Stream, Amazon Linux) use DNF;
  openSUSE and SLES use Zypper, even when DNF is also installed. It goes by the
  distribution, not by whichever tool is on PATH. It refuses, with the reason shown,
  on yum-only systems, when the native tool is missing, on non-RPM distributions (an
  `rpm` binary on Ubuntu is never used to change packages) and on unrecognised
  systems. Zypper support: removal (`zypper remove`), update checks
  (`zypper --non-interactive --no-refresh list-updates`, read by column name) and
  updates (`zypper update`), never with `-y`/`--non-interactive`/`--clean-deps` on a
  changing command. DNF's protected list and tidiers apply only where DNF is the tool.
  Discover offers RPM installs only through DNF, since the catalogue has no Zypper
  names; openSUSE falls back to Flatpak rather than guessing names. The self-test
  report shows the detected distribution and route.
- **D79. Removals and updates are verified on the computer before they count.**
  `RecordResults` used to trust exit codes: a removal deleted the saved record and an
  update left the updates list as soon as the package manager exited 0. Now inventory
  takes a read-only snapshot of every source afterwards (`inventory.Service.Snapshot`,
  unmerged, not saved). A removal is confirmed only when no source lists the item any
  more (by package ID or name) and every source it came from was read. An update is
  confirmed when its manager's source shows the offered version, or a version different
  from before. Otherwise the saved record or update stays, and the activity becomes
  "…, but not all confirmed" with what was found ("Still installed: listed by …",
  "Not updated: still version …", "Couldn't check: … Their records are kept"). Without a
  verifier nothing is confirmed. The status line reports what was confirmed, not what
  exited 0. winget's "< 3.10.3" ("older than") is now kept by the scanner, because
  stripping it would have let a failed update look like it reached 3.10.3. Discover
  installs are not verified yet; the status already tells the user to scan again.

- **D80. Merging keeps two entries whenever it can't be sure they're one install.** A wrong
  merge hides an install, and removal then follows the surviving entry's source. Rules
  now: (1) only sources that can report the same copy merge: the Windows installer
  sources (Windows entries, winget, Chocolatey) with each other, and any source with
  itself. Scoop apps are portable copies and dpkg, rpm, Snap and Flatpak each install
  their own copy, so they never merge across managers (this was already intended for
  Scoop but the first pass ignored it). (2) Within one source, different package IDs or
  different publishers (ignoring "Inc", "Corporation", punctuation…) are different
  software. Publishers aren't compared across sources: Chocolatey reports authors.
  (3) A weak entry, with a name winget cut short or no version, joins only when exactly
  one entry fits it, whatever the order. The Chocolatey/winget-to-Windows join and
  winget's read of a Windows entry also need a one-to-one fit, so a record matching
  both the x64 and x86 editions stays on its own. (4) When a weak entry from a
  higher-priority source joins, it stays the primary record. The cost is an occasional
  duplicate line, which is visible and harmless; a false merge isn't.

- **D81. AI explanations: local option, explicit billing, minimised data, a cost cap.**
  Still off by default, previewed every time (even with read-only previews turned
  off), recorded in Activity History, and advisory only: the explainer port has no way
  to run anything. Changes:
  (1) **Ollama** as a second provider (`ai.provider: ollama`, `ai.model`,
  `ai.ollama_url`), through Ollama's documented `/api/chat` HTTP API with the standard
  library: no new dependency. It connects straight to the address shown (no proxy, no
  redirects). A loopback address is described as "doesn't leave your computer" and
  free; any other host is named as such, never called local. Ollama is never picked
  automatically and a bad address never falls back to Anthropic.
  (2) **Billing** is spelled out in the preview's "What will change" and in Settings:
  billed to the user's Anthropic API account by the token, not covered by a Claude.ai
  subscription, with the worst case for one question at the default model's published
  price (US$4/US$20 per million tokens, Nov 2026: at most about US$0.09 with the default
  limit). No price is invented for other models.
  (3) **Minimised data.** `ExplainService.Prepare` replaces the home folder with `~`
  and the user and computer names (whole words, 3+ characters, not generic names like
  root) with `[user]` / `[computer]`. It caps each line at 300 characters and the
  question at 2,000. The preview shows the prepared text and that exact text is sent.
  (4) **`ai.max_output_tokens`** (default 4096, allowed 1024–16000) replaces the
  hard-coded 16000. The floor exists because Claude's reasoning counts towards the
  limit and can't be turned off on the default model; the ceiling keeps a request
  without streaming under the SDK's timeout. An answer that hits the limit is kept and
  marked "cut short"; one with no text says how to raise the limit.

## 2026-11-14 — Interface redesign

- **D82. A quieter, modern terminal look, with the same features and keys.** Inspired by
  current AI command-line tools (no copied branding or text). Same Bubble Tea, Bubbles and
  Lip Gloss; no new dependency.
  - **Look.** Dark-first palette with one accent (periwinkle) and status colours used only
    for status. Text weight and dim/bright carry the hierarchy, and boxes are kept for the
    few places that need them. Only symbols already confirmed to render in Windows Terminal
    and conhost are used (`◆ › ● ○ • │ ─`), no emoji, because those are double width.
  - **Shell.** A one-line header (`◆ ATLAS`, version, a status dot with plain words, the
    computer, the mode) over a thin rule. A borderless sidebar with `›` on the current
    section. A footer without a box: `● message` with real figures on the right (apps,
    updates, memory in use), then key hints.
  - **Focus.** Esc is "back": it closes what a screen has open (a search, the details
    view), then moves focus to the section list, where ↑ ↓ move and Enter, → or Esc
    return. Digits, Tab and `/` work everywhere, as before. A screen with nothing to show
    yet does its suggested action on Enter (scan, analyze, check, look for things to tidy),
    always through its preview (0.2.1, after "Smart analysis not working" on Windows). Focus starts on the screen,
    so every existing key keeps its meaning. A screen keeps Esc for itself only while
    `HandlesBack` says it has something open.
  - **Dashboard** (Home, renamed in the interface only). A "What would you like to do?"
    list (scan, check for updates, analyze, find unused apps, clean up, discover,
    search); the first three still preview first. The computer at a glance comes from
    the new read-only `platform.ReadSystemInfo`: Windows name from the registry (build
    22000 and later is Windows 11), memory from `GlobalMemoryStatusEx`, disk from
    `GetDiskFreeSpaceEx`, and on Linux `/etc/os-release`, `/proc/meminfo` and statfs.
    Figures are real or shown as "—" (not known yet), never 0 by default. The health
    words ("Not scanned yet", "Last scan had gaps", "N need attention", "System ready")
    only state what the saved data shows. On wide terminals the actions and the glance
    sit side by side, so the important part fits Windows Terminal's default 120×30.
  - Memory use is read again every 15 seconds; nothing else polls.
  - **Big logo.** ATLAS in its own three-row block letters, drawn only with `█ ▀ ▄`
    (single width in every Windows console font, legacy conhost included), with a
    gradient from the accent colour to the info colour. It sits beside the welcome on wide
    terminals, so it costs no rows at 120×30. It goes above the welcome on narrow but tall
    terminals and is left out on small ones. (A six-row version for large windows was
    tried and removed: the owner preferred the three-row logo at every size.)

## 2026-11-14 — Installing ATLAS

- **D83. One-line installers instead of winget.** The owner chose a single command per
  system over a winget package, which needs Microsoft's review before anyone can use it.
  `install.ps1` (`irm …/install.ps1 | iex`, Windows PowerShell 5.1 and 7) and
  `install.sh` (`curl -fsSL …/install.sh | sh`, POSIX sh, curl or wget) do the same
  thing:
  - **Download.** They fetch the latest release, or `ATLAS_VERSION`, for the processor
    (x64 or ARM64).
  - **Checksum.** They check the download against the release's `SHA256SUMS` and refuse
    on any mismatch, leaving an existing install untouched.
  - **Per-user install.** They install for the current user only, with no sudo or
    administrator rights:
    - Linux: `~/.local/bin`. If that folder isn't on PATH, the installer prints the line
      to add rather than editing shell files.
    - Windows: `%LOCALAPPDATA%\Programs\ATLAS`, added to the user PATH. The PATH is
      read and written unexpanded, our entry is appended, and uninstall removes only that
      entry, so the PATH is restored byte for byte.
  - **Update and uninstall.** Running again updates; on Windows a running `atlas.exe` is
    renamed aside, so it keeps working. `ATLAS_UNINSTALL=1` removes the program and,
    on Windows, its PATH entry. Settings and data are always kept.
  - **No partial runs.** All work happens inside one function or script block, so a
    cut-off download runs nothing. On Windows, an error never closes the user's
    PowerShell window.

  winget support for the user's *other* software (scanning, updates, removal, Discover)
  is unchanged. `tools/release` (winget manifests) and the `winget-check` workflow are
  removed; `install-check` replaces it.

## 2026-11-16 — Testing as different users

- **D84. A run is written to Activity History before it starts.** Found by closing the
  terminal during a real `apt-get` run: ATLAS recorded a run only after the package
  manager returned, so a run cut short left no trace, against "nothing happens
  silently". Now, just before the first command of an update, removal or install,
  ATLAS writes a "Started updating/removing/installing …" entry with the commands
  (`handover.Journal`, called from the job's `OnStart`). When the real outcome is
  recorded, that entry is removed, so a normal run still leaves one entry. If ATLAS is
  closed in between, the entry stays, shown as "Unfinished", and it is the first next
  step on the Dashboard ("scan again to see what is really installed"). Nothing is
  written when every step was refused. The store gained `RemoveActivity`, used only for
  this.

- **D85. The interface follows what a first-time user tries.** From driving the real
  program as six kinds of user (first-time, power user, cautious, small terminal,
  returning with a broken setup, AI-curious):
  - Dashboard next steps are ordered by importance (`screens.NextSteps`): what needs
    attention, then what hasn't been done, then tips. Only the first few are visible
    without scrolling.
  - Enter on a Smart Analysis finding opens the section where you act on it. "Find unused
    applications" selects the unused-apps finding or says honestly "none found" or
    "can't check here, because …", read from the list of checks.
  - Updates sizes its columns so versions are shown in full where there is room, and
    spells out the selected update above the table when it isn't.
  - Between 59 and 104 columns the tab bar uses two rows so every section is named; the
    layout thresholds are checked against the section names by a test.
  - A status message too long for one line takes the hint line as well while it shows.
  - A plan in which every step was refused says "Nothing. ATLAS won't …" instead of
    describing a terminal handover.
  - Counts of zero are left out ("1 needs attention", not "1 worth your attention, 0
    worth knowing"); AI failures say "Tried to send"; "Welcome!" is only for a first run.


## D86. A calmer Dashboard: framed panels, less text

- **Context:** Feedback said the Dashboard had too much text and detail and asked for
  more lines and space, pointing at TUIs with a large shadowed logo and rounded panels
  whose titles sit in the top border.
- **Decision:** The Dashboard is a centred logo and three framed panels: "What would you
  like to do?", "Your computer" and "Next step".
  - The large logo (block letters with a box-drawing shadow) shows when 24 or more
    content rows are visible. The three-row logo shows from 20 rows, and below that
    only the greeting.
  - Removed from the Dashboard: the tagline, the Software overview list and Recent
    activity. Their facts are now in "Your computer" (figures, the computer, when it was
    scanned and whether sources were missing), in Next step, and in Activity History.
  - Next step shows the one most important step, or up to three when there is room.
  - Footer keys read `[key] description`, with the key in the accent colour.
  - `components.Box` draws a titled panel, and `Layout.VisibleHeight` keeps the on-screen
    height while the root renders a screen taller so it can scroll.
- **Every screen follows the same pattern.**
  - The title has a short subtitle beside it and a thin rule under it, replacing the
    intro paragraph that ran two or three lines.
  - Empty and error states are framed panels with the title in the border; errors use
    the danger colour.
  - Section headings inside lists, the help overlay and action previews have a line
    running to the edge.
  - Bullets and the action list style each wrapped line on its own, so a long item no
    longer pads the first line out past its frame.

## D87. AI Tools: MCP servers, plugins and skills

- **Context:** The request was to list the MCP servers, plugins and skills installed on
  the computer and to manage them.
- **Decision:** A tenth section, AI Tools, on key `0`, so every other section keeps its
  number. `internal/aitools` reads each AI app's own settings and never runs the apps.
  - Apps it reads, on Windows and Linux:
    - Claude Code: `~/.claude.json` (user and project servers), installed plugins, and
      skills (user skills, and skills and servers that come with a plugin).
    - Claude Desktop (including the Microsoft Store version), Cursor, VS Code and VS Code
      Insiders, Windsurf.
    - Gemini CLI (servers and extensions) and Codex (servers in `config.toml`, and skills).
  - An MCP server's environment and headers are never read into ATLAS, because they
    often hold keys.
  - Three changes, all previewed first and recorded in Activity History:
    - **Remove an MCP server:** the file is copied to `<file>.atlas-backup-<time>` first.
      Only that one entry changes; the rest of the file keeps its key order. The file is
      read back afterwards to confirm the entry is gone. Removal needs the deliberate `r`
      in the preview.
    - **Turn a Claude Code plugin on or off:** sets `enabledPlugins` in
      `~/.claude/settings.json`, with a backup. Enter confirms this, since it is
      reversible.
    - **Remove a skill:** its folder is moved into ATLAS's data folder under
      `removed-skills`, never deleted.
  - Left alone, each with a note saying how to make the change instead:
    - JSON files with comments, since rewriting them would lose the comments.
    - Codex's TOML.
    - Gemini extensions.
    - What comes with a plugin.
  - With ten sections, a single row of short tab names needs 117 columns, so tab bars
    always use two rows when there is room.

## D88. System: live monitor, storage explorer, startup programs

- **Context:** The request was a terminal version of StellarHub, a Windows desktop "PC
  control centre". ATLAS already covered several of its modules: updates, app installs
  (Discover), cleanup and the software list. It lacked a live monitor, a disk space
  explorer and startup programs. StellarHub is GPL-3.0 and ATLAS is MIT, so only the
  ideas were taken; every line here was written for ATLAS.
- **Decision:** An eleventh section, **System**, on the key `-` (after `0`, so no number
  changes), with three tabs.
  - **Monitor** (`internal/sysmon`) reads the system's own counters, with no new
    dependency.
    - Linux reads `/proc` and `/sys`: processor and per-core load, memory and swap, real
      file systems (not proc, tmpfs or snaps), network without loopback and container
      bridges, the battery (not a mouse's), hwmon temperatures and processes.
    - Windows uses the Win32 calls Task Manager's figures come from:
      `NtQuerySystemInformation`, `GlobalMemoryStatusEx`, fixed and removable drives,
      `GetIfEntry2Ex` for each adapter that is up (not Hyper-V switches),
      `GetSystemPowerStatus`, and the Toolhelp snapshot with `GetProcessTimes` and the
      working set.
    - Rates and percentages come from two readings, so the first reading shows "…"
      rather than a made-up 0%.
    - It reads every second only while the Monitor tab is on screen, and stops when you
      leave.
    - Ending a program is previewed and needs `r`. ATLAS checks the process ID still
      belongs to the same program, refuses itself and system processes, and records the
      result. On Linux it sends SIGTERM, so the program can close properly.
  - **Storage** (`internal/storage`) walks a folder in parallel and adds up the sizes.
    - It never follows links or junctions and stays on one drive, so scanning `/` skips
      `/proc` and network mounts.
    - It keeps only folder totals and the 100 largest files, so memory stays small.
    - `x` stops it and shows what was found so far, marked as incomplete.
    - It only reads. Files are removed in the file manager, which `o` opens.
  - **Startup** (`internal/startup`) changes nothing outside the system's own on/off
    switch, so a change can be undone in the system's own settings too.
    - On Windows it reads the Run keys (yours, everyone's and 32-bit) and both Startup
      folders. To turn an item off it writes the `StartupApproved` value that Task
      Manager uses.
    - Items that start for everyone need administrator rights to change. Without them,
      ATLAS shows the item and says why it can't change it.
    - On Linux it uses the XDG autostart folders. Turning off a system item writes a copy
      into your own folder with `Hidden=true`; the system file is never touched.
    - Every change is previewed, confirmed with Enter (it is reversible), read back and
      recorded.
  - With eleven sections, one row of short tab names needs 127 columns and two rows need
    68. Narrower than that, the tab bar names only the current section. Compact tabs
    drop their left padding when even that is too wide.
- **Not done (yet):** a driver updater, privacy and security checks, benchmarks, device
  tests, scheduled maintenance and debloating. These are Windows-specific and some need
  administrator rights. (Done in D89.)

## D89. The rest of StellarHub: drivers, benchmarks, device tests, schedule, security

- **Context:** After D88 the user asked for every remaining StellarHub module. As before,
  only ideas were taken (StellarHub is GPL-3.0); everything is written for ATLAS and
  follows its rules: every change is previewed, removals need `r`, settings can be put
  back exactly, and everything is recorded in Activity History.
- **Decision:** Four more System tabs, and a twelfth section, **Security**, on `=` (the
  key after `-`). Data for these tabs is read the first time a tab is opened, not at
  start, because on Windows each read starts PowerShell.
  - **Drivers** (`internal/drivers`): `Win32_PnPSignedDriver` for the list and
    `Win32_PnPEntity` for devices with a problem code, explained in plain words
    (code 45, "not connected", is counted, not listed). On Linux, `lspci -k`.
    - Newer drivers come from the Windows Update searcher (`Type='Driver'`), or fwupd and
      ubuntu-drivers on Linux. Asking only reads.
    - **ATLAS never installs a driver.** `i` opens Windows Update's optional updates,
      which shows what changes, handles restarts and can roll back. A third-party driver
      database was rejected: wrong drivers can stop a computer starting.
  - **Benchmark** (`internal/bench`): SHA-256 on one and on every thread, a 64 MB memory
    copy, a sequential write of up to 512 MB with a flush, and 4 KB random writes
    flushed every 16. Each takes about two seconds.
    - Scores are relative to a typical recent laptop (1000), and the overall score is the
      geometric mean, so one fast part doesn't hide a slow one.
    - The drive tests use a temporary file in ATLAS's data folder, deleted straight after,
      and are skipped when the drive has less than four times the file size free.
    - Results are kept in `benchmarks.json` (last 30).
    - The **stress test** keeps every thread busy for up to ten minutes, with live load
      and heat. It is previewed (heat, fan noise, battery) and `x`, the time limit or
      quitting stops it.
  - **Devices** (`internal/devices` plus the screen):
    - Keyboard test: the screen takes every key, including section shortcuts, until Esc.
      It says that terminals can't report modifier keys on their own.
    - Mouse test: the mouse is turned on only for this test (other screens keep normal
      text selection). It counts buttons and the wheel and measures clicks per second.
    - Screen colours: a new root interface, `FullScreener`, lets a screen fill the whole
      terminal.
    - Sound: ATLAS writes a short stereo WAV (left, right or both, faded so it doesn't
      click) and plays it with `Media.SoundPlayer` or pw-play/paplay/aplay.
    - Device list: from Plug and Play on Windows; `/sys` and `/proc/asound` on Linux.
  - **Schedule** (`internal/schedule`, `atlas -run scan|updates|tidy`):
    - Jobs only read and record, using the same services as the interface. Results wait
      in ATLAS and Activity History. Nothing is installed, updated or removed by a
      scheduled job.
    - Windows: a Task Scheduler task in an `ATLAS` folder, for the signed-in user with no
      stored password or administrator rights. It starts ATLAS through PowerShell with a
      hidden window, so at most a window flashes briefly.
    - Linux: a systemd user service and timer with `Persistent=true`, so a missed run
      happens when the computer is back on.
    - How often each job runs is kept in `schedule.json`; a task made outside ATLAS shows
      as "Set up outside ATLAS".
  - **Security** (`internal/security`). Platforms gather facts; shared code turns them
    into checks, so the wording is the same everywhere and is tested on Linux.
    - Windows checks:
      - antivirus (Security Center's `productState`, or Defender);
      - firewall profiles;
      - the newest hotfix;
      - BitLocker (the Shell property, which needs no administrator rights);
      - Secure Boot and firmware type;
      - the TPM;
      - UAC, Remote Desktop and SMB 1;
      - automatic sign-in. ATLAS checks only whether a saved password exists and never
        reads it.
    - Linux checks: ufw or firewalld, a dm-crypt root, Secure Boot, unattended upgrades or
      dnf-automatic, a pending restart and sshd password or root sign-in.
    - Camera, microphone and location history comes from Windows' ConsentStore, the same
      list Settings shows. On Linux it shows what has the camera or microphone open now.
    - Listening ports are read from `netstat -ano`, using only the numbers so it works in
      any Windows language, and from `/proc/net/tcp` on Linux. Risky services open to
      other computers are flagged.
    - **Privacy and ad settings** are per-user registry values (Windows) or GNOME
      settings (Linux), so no administrator rights are needed.
      - The first time a setting is changed, its old value is saved to
        `settings-backup.json`.
      - If the old value can't be saved, nothing is changed.
      - Undo restores the old value exactly, or deletes the value if it didn't exist.
      - Each change is read back. Settings Windows protects (Widgets on newer builds)
        report that honestly.
    - **Debloat** removes listed Store apps for the current user with
      `Remove-AppxPackage`, then checks they are gone. It is previewed, needs `r`, and
      links the Store page to reinstall. Apps Windows marks non-removable, and anything
      that isn't on the list, are never offered. There is no "remove everything" button,
      and nothing that needs administrator rights.
  - With twelve sections, two rows of tab names now split 6/6 and need 70 columns (one
    row needs 139).
- **Verification:** unit tests for every parser and rule; interface tests for each tab;
  Windows CI runs the real checks, a settings round trip and a Task Scheduler round trip
  (CI machines only), plus a read-only ConPTY walk through every new tab.


## D90. StellarHub's structure, under the GPL

- **Context:** The user asked for ATLAS to be StellarHub exactly ("remove our features or
  modify, I want exact StellarHub"). They chose to:
  - switch ATLAS to the GNU GPL v3.0, so StellarHub's code and text may be adapted, with
    credit;
  - keep the ATLAS name;
  - remove the Smart Analysis, Dependencies and Activity History screens. ATLAS still
    records everything; only the screens go.
- **Decision:**
  - **Licence:** GPL-3.0-only, like StellarHub, whose licence has no "or later". The
    README credits StellarHub by Esteban Arosemena. The `.rpm` says `GPL-3.0-only`.
  - **Modules:** the sections are StellarHub's modules, in its order, with its names and
    descriptions:
    - `1` Home
    - `2` Live Monitor
    - `3` Driver Updater
    - `4` Program Remover
    - `5` Program Updater
    - `6` App Hangar
    - `7` Storage Checker
    - `8` Super Optimizer
    - `9` Privacy & Security
    - `0` Benchmark Testing
    - `-` Device Tester
    - `=` Scheduled Tasks

    ATLAS keeps two extra sections:
    - `.` AI Tools
    - `,` Settings
  - **Tabs:** each module draws its title and a row of StellarHub's tab names, and
    `←`/`→` move between them (`screens.Module`). A module shows only the tabs ATLAS can
    already fill, in StellarHub's order. A test checks every tab name and its order
    against StellarHub's list. The tabs today:
    - Live Monitor: Overview
    - Driver Updater: All drivers
    - Program Remover: Programs, History
    - Program Updater: Programs
    - App Hangar: Catalog, History
    - Storage Checker: Folders
    - Super Optimizer: Cleanup, Startup, Debloat
    - Privacy & Security: App permissions, Protection, Network, Tracking. The security
      checks were split into these four.
    - Benchmark Testing: Overview
    - Device Tester: Keyboard, Screen, Speakers, Camera, Mouse
    - Scheduled Tasks: Routines, Log
  - **History:** the recorded activity is shown where StellarHub shows history:
    - Program Remover › History (removals);
    - App Hangar › History (installs);
    - Scheduled Tasks › Log (everything).

    Messages that pointed at Activity History now point at the Log.
  - **Analysis:** analysis is started with `a` in Super Optimizer › Cleanup, where its
    suggestions appear. Home counts what it suggests removing.
  - **Keys:**
    - App Hangar's categories moved from `←`/`→` to `f`/`F`, and Program Remover's
      details open with Enter only, so the arrows switch tabs everywhere.
    - A device test or the schedule chooser still takes every key, the arrows included.
  - **Unavailable screens:** Program Updater and Super Optimizer › Cleanup offer nothing
    when their service is unavailable. Before, Enter opened a preview that couldn't run.
  - **Layout:**
    - The sidebar is 26 wide, so "Privacy & Security" fits.
    - Two rows of short names split 7/7 and need 80 columns. One row needs 153.
- **Next:** the missing tabs, adapted from StellarHub's engine, one module at a time:
  - Privacy & Security Overview, the 20 tracking settings and Auto-starts;
  - Super Optimizer's Overview, Services, Repair and Performance;
  - Program Remover's Batch and Quarantine;
  - Program Updater's other sources;
  - Storage Checker's Map, File types and Duplicates;
  - Live Monitor's per-component tabs;
  - Benchmark Testing's per-component tabs;
  - Device Tester's Microphone and Controller;
  - Scheduled Tasks' Calendar and Notifications.

## D91. Privacy & Security, complete

- **Context:** Second module of "do all modules" (D90). StellarHub's Privacy & Security
  has six tabs. ATLAS had four, and the Protection tab also held two summary checks.
- **Decision:** port the rest from StellarHub's `engine/privacy.py` and
  `ui/js/modules/privacy.js` (GPL-3.0, credited):
  - **Overview:** StellarHub's findings and score:
    - every problem is a finding with a severity and a weight;
    - the score is 100 minus the weights, never below 5;
    - the headline bands are the same (90 well protected, 75 good, 55 needs attention).

    Weights follow StellarHub (no antivirus 30, UAC off 20, firewall off 15, months
    without updates 15, the tracking settings up to 12, suspicious auto-starts up to 20,
    and so on). Checks ATLAS has and StellarHub hasn't get a weight in the same spirit.
    The "Open to the network" and "Camera, microphone and location" summary checks left
    Protection; their findings are on the Overview. "Fix what is safe" fixes only the
    tracking settings: they need no restart and are per-setting reversible. Firewall,
    UAC and SmartScreen stay advice, because ATLAS doesn't change system protection
    without administrator rights.
  - **Tracking:** StellarHub's 20 settings, ids, groups, registry values, weights and
    which are recommended off (all but Location). The state is read StellarHub's way:
    the first value that exists decides, otherwise Windows' default. Turning one back on
    restores the noted value, or writes Windows' "on" value when ATLAS never turned it
    off. The two HKLM settings need administrator rights and say so instead of failing.
    A policy value marks a setting as managed by the organization. The Windows update
    check now uses StellarHub's thresholds (35 and 60 days).
  - **Auto-starts:** StellarHub's audit:
    - what it reads: scheduled tasks (Windows' own only when a launcher runs a file
      from elsewhere), automatic services that aren't Microsoft's, Run/RunOnce/policy
      entries for the computer and every signed-in user (ordinary ones only when
      something is odd), Winlogon/AppInit/IFEO/SilentProcessExit hooks, and Chromium
      and Firefox extensions;
    - how it judges them: `assess`, launcher parsing and `ext_risk` are ported rule
      for rule. Signatures and publishers come from one PowerShell run over a list file.

    On Linux the same rules look at systemd units not installed by a package, cron,
    odd autostart entries, `/etc/ld.so.preload` and `/etc/rc.local`. Only scheduled
    tasks (and your own systemd units) can be turned off here, after a preview, and it
    is recorded. Everything else says where to change it. StellarHub's "Mark as safe"
    trust list isn't ported yet.
- **Not reproduced:** StellarHub's radar picture and the live "in use now" poll. The
  terminal shows a 20-cell gauge and refreshes when you press `s`.

## D92. Super Optimizer: Services, Repair and Performance

- **Context:** StellarHub's Super Optimizer has eight tabs: Overview, Cleanup, Startup,
  Services, Registry, Repair, Performance and Debloat. ATLAS had Cleanup, Startup and
  Debloat.
- **Decision:** port Services, Repair and Performance from StellarHub's
  `engine/optimizer.py` and `ui/js/modules/optimizer.js` (GPL-3.0, credited), in a new
  `internal/optimizer` package:
  - **Services:** StellarHub's 14 entries, texts, warnings and Balanced/Maximum
    targets.
    - Before anything changes, how each service starts (delayed start included) and
      whether it runs is saved to the data folder; without that backup nothing is
      changed. `u` puts the newest change back.
    - Printing is never touched by a profile when printers are installed, or when
      ATLAS can't tell.
    - The changes run in the terminal through `sc.exe`, so they are visible, recorded
      and need administrator rights. ATLAS doesn't elevate itself: it says to start it
      as administrator.
    - On Linux the same idea uses systemd: Manual is `systemctl disable` (starts only
      on demand), Disabled is `systemctl mask`, run through sudo. The list is the
      services desktops start that many people don't need. A system not running
      systemd says so.
  - **Repair:** StellarHub's seven repairs, with their texts, durations and commands,
    run through ATLAS's terminal handover, so `sfc`, `DISM` and `chkdsk` show their own
    live progress. As in StellarHub:
    - the network reset saves every adapter's IP and DNS settings (`netsh interface ip
      dump`) and doesn't run if it can't;
    - it needs a second, deliberate key (`r`).

    The Windows Update repair always starts the services again and keeps only the
    newest renamed cache. On Linux the counterparts are offered only where their tool
    exists: `dpkg --configure -a`, `rpm --rebuilddb`, `resolvectl flush-caches` and
    restarting NetworkManager.
  - **Performance:** the system's own settings, read and changed where it keeps them:
    - power mode plugged in and on battery (the Windows 11 overlay, set through
      `PowerSetActiveOverlayScheme` for the current source, or its registry value as
      administrator for the other);
    - power plan, visual effects (also applied at once), Game Mode, GPU scheduling
      (administrator; after a restart);
    - each Start-menu app's background permission.

    Every change is previewed and recorded. On Linux: the power-profiles-daemon
    profile.
- **Interface:** a terminal has no segmented buttons, so each setting is a row showing
  its choices, and `Space` moves to the next one after a preview. Lists that keep the
  chosen row on screen now say "↑ N more above" and "↓ N more below" instead of cutting
  off silently.
- **Still to come in Super Optimizer:** the Overview with its score and "Optimize
  everything", and the opt-in Registry tab. StellarHub's cleanup categories came in D93.
- **Not reproduced:** the live progress bar and elapsed clock under a repair. The
  tool's own output in the terminal shows its progress instead.

## D93. Super Optimizer › Cleanup is StellarHub's junk cleaner

- **Context:** ATLAS's Cleanup tab held its own features: removal suggestions from the
  software analysis and package-manager leftovers (APT, DNF, Snap, Scoop). StellarHub's
  Cleanup is a junk-file cleaner.
- **Decision:** port StellarHub's cleaner (`engine/removal/cleaner.py`,
  `engine/optimizer.py`, the Cleanup tab of `ui/js/modules/optimizer.js`; GPL-3.0) as
  `internal/junk`, and move ATLAS's suggestions and leftovers screen to Program
  Remover's **Batch** tab. Removing several programs at once belongs there.
  - **Categories:** StellarHub's 16, in its groups, with its texts and defaults:
    - Windows: user and Windows temporary files, the thumbnail cache, crash dumps,
      Windows Update downloads, Delivery Optimization and the Recycle Bin;
    - Browsers: Chrome, Edge, Brave, Opera and Firefox;
    - Apps: Discord, Spotify, Steam's built-in browser and shader caches.

    Linux gets the same idea where freedesktop.org programs keep these things: the
    temporary folder, thumbnails, crash reports, browser and app caches, shader caches
    and the Trash. Only files that belong to the user are counted or deleted.
  - **Rules, as in StellarHub:**
    - only the contents of the listed places are deleted, never the places themselves;
    - links and junctions are never followed;
    - a category whose program is open is skipped;
    - administrator-only categories are skipped without administrator rights;
    - files that can't be deleted are skipped once and counted.

    Temporary folders are decided per first-level entry. One is kept whole if it is
    recent (1, 7 or 30 days, the user's choice), used by a running program, excluded,
    or a link, and it is never emptied file by file. Loose files follow the same rules
    one by one. A temporary folder that is a drive, the user's folder, a personal
    folder or a system folder is refused.
  - **Programs in use:**
    - On Windows, each program's file and the paths in its command line, read with
      the least access Windows offers.
    - On Linux, `/proc` gives each program's file, working folder, command-line paths
      and open files.
  - **Interface:** groups and checkboxes become a list with `[x]`. The segmented day
    picker becomes `d`. The details show each first-level folder with its reason, with
    `Space` (keep this time) and `x` (always skip, or stop skipping). Cleaning is
    previewed and needs `r`: files are deleted for good. The live numbers are
    StellarHub's: files deleted of total, freed of total, files per second, skipped,
    time left and the current folder. `x` stops between files.
- **Not reproduced:**
  - On Windows, a program's working folder and its open files are not read. StellarHub
    reads the first from the program's memory and the second from a snapshot of the
    system's handle table. Both need more access than ATLAS asks for, and security
    software can take them for an attack. The recency rule, the command lines, and
    skipping files that can't be deleted cover most of what they protect.
  - The "Program leftovers" sample category in StellarHub's interface has no engine
    behind it there either.

## D94. Super Optimizer › Overview is StellarHub's Overview and Optimize everything

- **Context:** StellarHub opens Super Optimizer on an Overview: one score, what each
  area found, and an **Optimize everything** button that runs the recommended changes
  in one go and can undo them.
- **Decision:** port it (`ui/js/modules/optimizer.js`, its Overview and plan; GPL-3.0)
  as the first tab, `screens.Overview`, driven from `internal/tui/overview.go`.
  - **Analysis:** only when asked (`Enter`), as StellarHub's `autoAnalyze` is off by
    default. It measures junk, startup programs, services and the power mode through
    the same services the other tabs use, so every tab shows the fresh results too.
  - **Score:** StellarHub's formula. 100, minus up to 25 for junk (0.8 a GB), up to 15
    for startup programs (4 for each one most people don't need, from StellarHub's
    list of launchers, chat and cloud-storage apps; 3 for each script host or shell
    worth a look), and up to 10 for services the Balanced profile would change (2
    each), kept between 25 and 99. The score after optimizing counts the selected
    junk, the recommended startup programs and services as done.
  - **Plan:** StellarHub's steps in its order: a restore point (only as administrator,
    and only where Windows offers them), clean the recommended junk, turn off the
    recommended startup programs, the Balanced services profile (administrator), and
    the best performance power mode when plugged in. The preview lists them; because
    files are deleted it needs `r`. Without administrator rights the steps that need it
    are shown as skipped, never elevated.
  - **Run and undo:** each step shows its state as it runs and the result says what
    was freed. `u` turns the startup programs back on, puts the services back from
    their backup and restores the previous power mode. Deleted files can't be brought
    back, and the undo says so. Everything is recorded, as each tab records it.
- **Not reproduced:**
  - The ring graphic around the score is a bar.
  - StellarHub remembers the last analysis between sessions. ATLAS starts with "Not
    analyzed yet", as its other measurements are taken fresh.
  - The footer's weekly scheduled clean-up card and its boot time and free-space
    figures. Scheduled jobs in ATLAS only read and record (D89), so a
    scheduled clean-up isn't offered.

## D95. Super Optimizer › Registry is StellarHub's opt-in registry cleaner

- **Context:** StellarHub has a registry cleaner behind a setting that is off by
  default ("Microsoft doesn't usually recommend registry cleaners"). While it is off,
  nothing about it shows or runs, and it is never part of Optimize everything.
- **Decision:** port it (`engine/optimizer.py` registry section, `engine/removal/registry.py`,
  the Registry tab of `ui/js/modules/optimizer.js`; GPL-3.0) as `internal/regclean`,
  Windows only, with its setting in Settings (`optimizer.registry_cleaner` in the
  settings file, off by default; the row appears only on Windows).
  - **What is offered:** StellarHub's six kinds of broken entry, in its order:
    uninstallers whose program and folder are gone, app paths, the user's file types and
    program classes, Run entries, shared files, and right-click menu handlers whose DLL
    is gone. A path counts as missing only when it surely is: relative and network
    paths, drives that aren't a ready local fixed drive, and files that can't be looked
    at are left alone. A 32-bit program's System32, Program Files and %ProgramFiles%
    are read both ways. Windows' own app paths and anything owned by TrustedInstaller,
    or that refuses the access the fix needs, are never offered.
  - **Fix:** each entry is checked again just before it is changed (the program may be
    back), then backed up (a value as its exact bytes and type, a key as a `reg export`
    file) before it is deleted. If a backup can't be written, nothing else is touched.
    A key whose deletion fails is imported back whole. The fix is previewed and needs
    `r`, because entries are deleted; `u` puts the backup back (Enter). Entries of the
    whole computer (HKLM) and the user's policies need administrator rights, and ATLAS
    says to start it as administrator.
  - **Overview:** while the cleaner is on, the analysis also checks the registry and
    shows a Registry area. It doesn't count in the score and is never in the plan.
  - **Tabs that come and go:** a module's tab can now be hidden; Super Optimizer's
    Registry tab is hidden while the setting is off.
- **Not reproduced:**
  - Settings › Backups and restore, where StellarHub lists every backup to put back
    later. In ATLAS, `u` restores the last fix of the session; older backups stay in
    `optimizer\registry\` and can be imported with `reg import`.
  - StellarHub turns the setting on for someone who already used the cleaner (a
    backup exists). ATLAS never had one, so there's nothing to carry over.

## D96. Live Monitor has StellarHub's nine tabs

- **Context:** StellarHub's Live Monitor has Overview, Processor, Graphics, Memory,
  Disks, Network, Battery, Processes and Health. ATLAS had one tab with every gauge and
  the busiest programs.
- **Decision:** port the tabs (`ui/js/modules/monitor.js`; GPL-3.0) as Live Monitor's
  tabs, with the same panels where a terminal can show them.
  - **New readings,** every second while a tab is open: disk read and write rates
    (Windows performance counters, Linux `/proc/diskstats`), each graphics adapter's
    usage and video memory (Windows: DXGI and the GPU Engine counters, Task Manager's
    figure; Linux: `/sys/class/drm`, with its temperature), and memory's cache, commit
    and the kernel's pools. Charts keep the last two minutes.
  - **Read once, when a tab needs it** (`internal/hwinfo`, read-only): the disks and
    their health verdict, the memory modules and slots, the battery's design and full
    capacity and cycles, and the network adapters with their addresses, gateway, DNS
    and link speed. Health reads the errors and critical events of the last 7 days
    (Windows' System log, or the journal on Linux), grouped and counted, and the devices
    from the Driver Updater's list. `s` reads again.
  - **Processes** is the full list: `/` searches, `o` sorts by processor, memory or
    name, `e` ends one after the same preview as before (`r` confirms).
  - **Overview** became StellarHub's: one panel per part. The busiest programs moved to
    Processes.
- **Not reproduced:**
  - The processor's temperature on Windows (StellarHub reads it from the ACPI zone or a
    running hardware monitor) and its power draw, the GPU's temperature, power, clock
    and fan on Windows, and the processes using the GPU: these need vendor libraries or
    a kernel driver.
  - SMART details (wear, hours, temperature) and TRIM: only the system's verdict is
    shown.
  - Network latency, the DNS switcher (Cloudflare/Google, with undo), the public IP and
    Wi-Fi signal and band.
  - The battery's 24-hour history from Windows' battery report; the chart is this
    session.
  - Processes grouped by program, and the GPU, disk and network columns.
  - Memory modules on Linux need root (`dmidecode`); ATLAS says so instead.

## D97. Benchmark Testing is StellarHub's benchmark

- **Context:** StellarHub's Benchmark has Overview, Processor, Graphics, Memory, Disks,
  Network, Stress test and History, with its own engine (`engine/benchmark.py`) and
  scores. ATLAS had one tab: five two-second tests with its own reference and a stress
  test without checks. It supersedes the Benchmark part of D89.
- **Decision:** port the engine (`internal/bench`) and the tabs (`ui/js/modules/benchmark.js`;
  both GPL-3.0).
  - **Processor:** SHA-256, BLAKE2b and zlib compression and decompression, first on one
    thread (1.25 s each), then on every logical processor, each thread pinned to its
    processor (2 s each), with EcoQoS turned off on Windows. The cores come from
    `GetLogicalProcessorInformationEx` (Linux: sysfs), so hybrid processors show P and E
    cores, and the tab shows what each core delivered against one thread alone.
  - **Memory:** copy, read (compare, two bytes a byte) and write over 256 MB buffers
    (128 MB with less than 3 GB free) on up to 8 threads, the best of 8 passes; latency
    is a random walk over 64 MB minus the same walk in 16 KB, the median of 12 rounds.
  - **Disk:** CrystalDiskMark's SEQ1M Q8T1, SEQ1M Q1T1, RND4K Q32T1 and RND4K Q1T1, each
    read then written for 3 s on a 256 MB, 1 GB or 4 GB file filled first, without the
    system's cache (Windows `FILE_FLAG_NO_BUFFERING | WRITE_THROUGH`; Linux `O_DIRECT |
    O_DSYNC`). Each request in flight has its own handle. The drive needs the file's size
    plus 1 GB free. On Windows the file is in `%TEMP%` or `X:\ATLAS benchmark`, opened
    delete-on-close; on Linux it's unlinked at once and reopened through `/proc`, so a
    crash leaves nothing, and the drives offered are the home and temporary folders
    (not tmpfs).
  - **Network,** only after a preview naming it: speed.cloudflare.com, 12 TCP connections
    for latency and jitter (or small requests where only a proxy reaches the internet),
    then 4 streams down and up for 7 s each, after a 1 s ramp-up, at most 600 MB each way.
  - **Stress test:** every thread hashes and checks the result, with a zlib round trip
    every 8 loops; a wrong result is a calculation error. The temperature and clock come
    from the live monitor (sampled while a stress test runs, whatever the tab), it stops
    at 100 °C, and StellarHub's throttling check flags a clock 10% below its start level.
    On Windows the clock is now the rated clock times the `% Processor Performance`
    counter, as Task Manager shows it.
  - **Scores:** StellarHub's references (1,000 = its 2023 mid-range desktop) and formulas:
    geometric means against the reference, the processor 35% single-thread and 65%
    multi-thread, memory 80% bandwidth and 20% latency, the disk weighted to the random
    reads programs make, and the overall score from processor 30%, disk 25% and memory
    15%. Tiers, the bottleneck rule (a part below 72% of the overall), the comparison with
    the previous run and the network and stress verdicts are StellarHub's sentences.
  - **History:** `benchmarks.json` as `{"v":1,"runs":[…]}`, up to 300 runs. ATLAS's
    earlier history (a list, with incomparable scores) is kept aside as
    `benchmarks-before-0.3.json`, a damaged file as `.bad`. Deleting a run or clearing
    the history is previewed and needs `r`.
  - One test at a time. The processor and memory tests change nothing and start at once;
    the full run, disk, network and stress tests are previewed. A cancelled test saves
    nothing; a stopped stress test keeps its summary. Every run is in the activity log.
- **Not reproduced:**
  - **Graphics:** StellarHub renders two WebGL scenes (a raymarched nebula and an
    asteroid field) and scores the frame rate. A terminal can't draw them, so the tab
    explains it and the overall score shares the graphics card's 30% among the others
    (StellarHub does the same when a part is missing). Its stress test's graphics load,
    and the gaming verdicts, go with it.
  - The overall score is therefore not comparable with a StellarHub score that includes
    graphics. Go's zlib, SHA-256 and BLAKE2b are not CPython's C libraries, so the
    processor's figures differ from StellarHub's on the same PC.
  - The score ring and its animation, the live charts' smoothing, the sample data shown
    outside the app, and Undo after deleting a result (ATLAS previews it instead).
  - The processor's temperature on Windows comes only from what the live monitor reads
    (D96); without it the stress test says it can't watch the limit.

## D98. Storage Checker is StellarHub's storage checker

- **Context:** StellarHub's Storage has Map, Folders, File types, Largest, Duplicates and
  Compare over one scan (`engine/storage.py`, `ui/js/modules/storage.js`). ATLAS had a
  folder list and the largest files. It supersedes the storage part of D89.
- **Decision:** port the engine (`internal/storage`) and the tabs (GPL-3.0).
  - **Scan:** a parallel walk that only reads. Files under 1 MiB are summed per folder as
    "smaller items"; the 400 largest files are kept (200 shown); every folder and file
    is counted under StellarHub's file types and extensions. Cloud-only files
    (OneDrive placeholders) aren't read. A cancelled scan keeps the scan the views had.
  - **Snapshot:** after each scan, `storage/<name>-<hash>.json` (format v2): the folders
    from 50 MB (or 0.05% of the total) down to 7 levels, the files from 300 MB, and the
    sizes of the last 24 scans. **Compare** shows the change since the previous scan,
    folders that changed by 64 MB or more without repeating a parent that explains
    them (StellarHub's 80% rule), up to 14 changes and 12 new large files.
  - **Map:** squarified blocks drawn with coloured cells, one level nested, StellarHub's
    colours per type, free space for a whole drive, zoom in and out, a highlighted type,
    and the side panel with the drive and the selected item.
  - **Duplicates:** by size, then a BLAKE2b hash of the first and last 64 KiB, then of
    the whole file, from 1, 10 or 100 MB. System, program and game folders are left out,
    up to 300 groups (200 kept), with 1 worker on a spinning disk, 6 on an SSD. The
    oldest copy is kept unless you choose another.
  - **Deleting:** files only, never folders, never in a folder ATLAS never touches
    (StellarHub's Windows rules; on Linux the system's folders, `/opt`, other users and
    your home's own folders). Previewed, sent to the Recycle Bin (`SHFileOperation` with
    undo; StellarHub's checks for a drive without one, a bin turned off or too small),
    checked afterwards and recorded. `u` puts files back (Windows reads the bin's `$I`
    files). A file the bin can't take gets a second, permanent-delete preview that needs
    `r`.
- **Not reproduced:**
  - The NTFS master file table read StellarHub uses as administrator (and its "Read them
    as administrator" button): ATLAS never elevates, so it always walks the folders,
    which is slower on a full drive and can't read folders only administrators can.
  - Real file icons, the map's animations, the hover tooltip and mouse zoom.
  - StellarHub's Undo toast after a delete is a preview behind `u`.
  - On Linux the freedesktop Trash is used only for files on the home folder's drive;
    elsewhere the permanent-delete preview is shown.

## D99. Driver Updater is StellarHub's driver updater

- **Context:** StellarHub's Drivers has Updates, All drivers, Problems, Backup and History
  (`engine/drivers.py`, `engine/driver_backup.py`, `ui/js/modules/drivers.js`). ATLAS had
  one read-only list and only opened Windows' own optional updates. It supersedes the
  driver part of D89.
- **Decision:** port the engine (`internal/drivers`) and the tabs (GPL-3.0).
  - **Inventory:** SetupAPI device properties (falling back to PowerShell), with
    StellarHub's classes and order, Windows' built-in drivers (Microsoft, dated
    21 June 2006) shown as "Included with Windows" rather than old, and each device's
    status. Linux reads `lspci -k`.
  - **Updates:** StellarHub's Windows Update search (`ClientApplicationID` "ATLAS"),
    matched to the devices by hardware ID; each offer is classified as StellarHub does
    (not connected, older, another kind, another provider, optional) and only the ones
    Windows would install by itself are ticked. The last search is saved. Installing is
    previewed; a restore point is created first (StellarHub's checks for System
    Protection, the shadow copy service, the policy and the 24-hour limit, with its
    reasons when none is made), then each driver downloads and installs with live
    steps, and the result is recorded. `b` restarts in a minute after a preview, and
    cancels it. On Linux, fwupd firmware updates.
  - **All drivers:** classes that open and close, StellarHub's five filters and a text
    search, the age colours, the details, the versions in the driver store (`pnputil
    /enum-devices /drivers`), going back to an older manufacturer package (`oem*.inf`
    only) after a restore point, and disabling or enabling a device.
  - **Problems:** devices with an error code explained in plain words (code 45 is a
    device simply not connected), disabled devices, and devices no longer connected,
    newest first, which Windows can forget one by one or all at once.
  - **Backup:** `pnputil /export-driver` to a new dated folder (a cancelled backup leaves
    nothing), reinstall with `/add-driver /subdirs /install`, delete to the Recycle Bin.
    Old copies are packages a newer version replaced and no device uses, checked again
    before `pnputil /delete-driver`; removing them is destructive (`r`).
  - **History:** Windows Update's driver history, by month or sorted.
  - Installing, rolling back, changing devices, reinstalling a backup and removing old
    copies need ATLAS run as administrator; otherwise the key says so and nothing opens.
- **Not reproduced:**
  - StellarHub's "Restart as administrator" button: ATLAS never elevates itself.
  - The sample data, the search radar, rings and animations.
  - The automatic refresh when a device is plugged in or removed (`s` reads again).
  - The folder picker dialog is a text field (`f`).
  - On Linux only fwupd firmware updates and the device list work: Linux has no disabled
    or remembered devices, driver backups, driver store or rollback in Windows' sense.

## D100. Device Tester is StellarHub's device tester

- **Context:** StellarHub's Device Tester has Keyboard, Screen, Speakers, Microphone,
  Camera, Mouse and Controller (`ui/js/modules/tester.js`), all in the browser. ATLAS had
  five small tests on System's old Devices tab (`internal/devices`), which this retires.
- **Decision:** port the tabs (GPL-3.0) with a service for what a terminal can't do
  (`internal/tester`). Every test only reads; nothing on the PC changes and nothing is
  recorded or sent. The choices (format, layout, missing keys, best clicks per second,
  dead zone) are kept in `tester.json`, as StellarHub keeps its settings.
  - **Keyboard:** StellarHub's six formats and seven layouts, drawn in text, with the
    system's layout detected (Windows' keyboard layout, Linux's XKB setting) and a layout
    picked by hand remembered only while the system keeps the one it replaced. While the
    test runs it takes every key; a terminal sends repeats but no key-ups, so holding Esc
    for a second ends it, keys held at once count from the repeats, a key repeating for
    over 5 s is "held", and two presses within 30 ms of a lone press, twice, are chatter.
    On Windows the modifiers, lock keys, Print Screen, Pause and Menu are read with
    `GetAsyncKeyState` (only those keys, never text keys) so they light too.
  - **Screen:** the nine patterns full screen, which ones were seen, and each screen's
    mode and refresh rate as the system has it set (`EnumDisplaySettings`, `xrandr`).
  - **Speakers:** StellarHub's three notes (C5, E5, G5) on the left, right or both and
    its 12-second exponential sweep with the live frequency, built as WAV and played with
    `PlaySound` or PipeWire, PulseAudio or ALSA. Leaving the tab stops the sound.
  - **Microphone:** the level, peak and decibels with a waveform (waveIn; `parec`,
    `pw-record` or `arecord`), the device list, and five seconds recorded and played back.
    Windows' privacy setting for desktop apps is recognised and its page opens with `o`.
    Leaving the tab turns the microphone off.
  - **Camera:** the cameras and their status, and the system's camera app.
  - **Mouse:** every button the terminal reports (side buttons included), the wheel,
    double clicks, StellarHub's 60 ms chatter warning and its 5-second clicks-per-second
    test with the best score.
  - **Controller:** XInput on Windows and the joystick devices on Linux (Xbox
    controllers get the standard layout, others their raw buttons): the sticks and
    triggers live, StellarHub's checklist of 16 buttons and 8 stick directions, drift
    measured when a stick rests for 1.2 s against an adjustable dead zone, the polling
    rate, the battery, and vibration with two motor strengths (Windows).
- **Not reproduced:**
  - The live camera image, its resolution, frame rate, mirroring and snapshots: a
    terminal can't show video, so the camera app opens instead.
  - Keys a terminal can't tell apart or doesn't send: the numeric keypad (it types the
    same as the top row), Fn, and on Linux the modifiers and lock keys. They are dimmed
    and left out of the count. Key rollover is counted from repeats, not key-ups.
  - The mouse's polling rate and pointer trail, and the refresh-rate measurement and
    motion clarity test: a terminal doesn't report pointer movement or frames finely
    enough.
  - PlayStation and Switch controllers on Windows (XInput only), and vibration on Linux.
  - The animations and the suggestion to switch to a format with a numeric keypad.

## D101. Scheduled Tasks is StellarHub's Autopilot

- **Context:** StellarHub's Scheduled Tasks (`ui/js/modules/autopilot.js`,
  `engine/autopilot.py`) runs routines: triggers, conditions and actions, with a
  calendar, notification settings and a log, and a background process that starts with
  the PC. ATLAS had three read-only jobs on Task Scheduler or systemd timers.
- **Decision:** port it (GPL-3.0). The catalogue is StellarHub's: 23 triggers, 15
  conditions, 26 actions, its 8 templates, its sentences and its problems check
  (`internal/routines`, pure logic). The engine (`internal/autopilot`) ticks every 10 s,
  catches up timed runs missed in the last 12 hours, runs one routine at a time by
  priority, waits while something is in full screen when asked to, retries a failed
  unattended run the next day, keeps 100 log entries, and mutes system notifications
  while a routine asks it to. It runs in ATLAS while it is open, or in `atlas -autopilot`
  (a logon task `ATLAS\routines` on Windows, a systemd user service on Linux); a
  heartbeat file makes sure only one runs.
  - **Prepare, then ask** (your choice): a routine that runs on its own runs the steps
    that only read (checking drivers or updates, duplicates, a drive scan, Windows Update
    "only check", waiting). Steps that change the PC are saved as "waiting for you" and
    notified; they run only after you confirm their preview, with `r`. Running a routine
    yourself shows the same preview first. ATLAS never elevates itself: steps that need
    administrator rights are skipped with that reason unless ATLAS already has them, and
    on Linux steps that would ask for a password are skipped when nobody can answer.
  - Actions use ATLAS's own services (Super Optimizer's cleanup and repairs, Driver
    Updater, Storage Checker, Program Updater, Live Monitor) so they are recorded there
    as well.
- **Not reproduced:**
  - The "when the PC shuts down" trigger: a program can't reliably run while Windows or
    Linux shuts down.
  - The desktop widget and the tray icon; the background process has no window.
  - Moving old downloads to quarantine, and the quarantine action, until Program
    Remover's Quarantine exists. Old downloads go to the Recycle Bin, files only.
  - Windows Update "download only": the update agent's download step needs
    administrator rights in a way ATLAS can't ask for unattended; "only check" and
    "install" are there.
  - Commands "as administrator": commands run with your rights, and are skipped when
    ATLAS itself runs as administrator.
  - The weekly summary notification, until the weekly report exists; its setting is kept.
  - On Linux: full screen detection, Defender, Windows Update, the Store, restore points,
    SFC, restarting Explorer, game mode and driver backups.
- **Also:** the Activity History screen is gone (your choice, D90), so messages no
  longer send you to "Scheduled Tasks › Log" for details: they name what failed, or send
  you to the module's own History tab. Everything is still recorded.

## D102. Program Remover is StellarHub's uninstaller

- **Context:** StellarHub's Program Remover (`ui/js/modules/uninstaller.js`,
  `engine/removal/`) uninstalls a program in six steps and then searches for what it
  left behind. It also has batch uninstalls, a watched install, a quarantine and a
  history. ATLAS removed software through package managers only.
- **Decision:** port it (GPL-3.0) as `internal/remover` (engine) and five tabs:
  Programs, Batch, Watched install, Quarantine and History.
  - **Programs:** every installed program. `/` searches. `f` shows all, recent, large,
    Store apps or system components, and `o` sorts by name, size, date or version.
    Enter shows details: the installer type, silent support, the uninstall command and
    the program's open processes. `u` uninstalls. Essential Windows components can't
    be uninstalled at all. Protected components (runtimes, drivers) are never forced and
    get a shallower leftover search.
  - **Uninstall flow:** StellarHub's six steps: Mode, Prepare, Uninstall, Leftovers,
    Review and Done.
    - Mode is **Normal** (the uninstaller's windows), **Silent** (the default where the
      installer supports it) or **Forced** (skips a missing or broken uninstaller; needs
      administrator rights and is never offered for protected components).
    - Search depth is Safe, Moderate or Advanced. A restore point is made first, as set
      in the settings.
    - Starting shows a preview that only `r` confirms. Prepare closes the program.
    - An uninstaller that shows no activity for two minutes asks what to do: `w` shows
      its window, `t` retries it with its windows, `x` stops waiting and leaves it open.
    - Review groups the leftovers by type. High-confidence items are selected. Your
      data and protected entries are not, and protected entries can't be selected.
      Leftovers go to the quarantine after a preview that Enter confirms, because it can
      be undone. Done offers `u` to undo.
  - **Batch:** a checklist of programs (protected ones are left out). Each is uninstalled
    silently when possible, one after the other, with a queue view. All their leftovers
    are then reviewed together.
  - **Watched install:** takes a snapshot, lets you install something, then records the
    files and keys it added. Those can be reviewed and removed like leftovers.
  - **Quarantine:** sessions are kept 7, 14 or 30 days (`p`). Enter shows a session's
    items. `u` restores everything or the selected items and never overwrites. `d`
    deletes a session and `E` empties the quarantine; both need `r`.
  - **History:** StellarHub's "At a glance" figures and its event list. `c` clears it,
    with `r`. Every event is also recorded in ATLAS's activity log.
  - **Linux:** programs come from the package managers.
    - "Package manager" mode hands the removal to the package manager through the
      existing safety gate and terminal handover. ATLAS then searches for leftovers.
    - "Leftovers only" mode is Forced.
    - Batch keeps ATLAS's package-manager suggestions and leftovers (D93), because the
      Windows uninstallers it drives don't exist there.
- **Not reproduced:**
  - Program icons.
  - Hunter mode, which needs you to drag a target onto a window.
  - CSV export and file dialogs.
  - "Search online" and "Open location".
  - Animations.

## D103. Program Updater is StellarHub's updater

- **Context:** StellarHub's Program Updater (`ui/js/modules/updater.js`,
  `engine/updater.py`) groups what can be updated on the PC (security, apps, Windows,
  Store, components, development) and installs it from one queue. ATLAS listed package
  manager updates and handed the terminal to each manager.
- **Decision:** port it (GPL-3.0) as `internal/updater` (engine) and seven tabs on
  Windows: Overview, Programs, Windows, Store, Components, Development and Schedule.
  - **Checks only read.** `c` asks winget and Windows Update's search. Results are kept,
    so the next start shows them with their age until you check again. Like StellarHub,
    opening a tab doesn't check on its own.
  - **Overview:** the pending count, the groups in StellarHub's order with "Best installed
    first" on security, and the install queue. `U` updates all, `g` updates the focused
    group, `a` selects a group. Optional updates (Windows previews, apps whose installed
    version winget can't read) are listed but never in "Update all" or the count.
  - **Queue:** every install is previewed first (Enter confirms: updates are what the user
    asked for, and ATLAS can't undo them). Up to three winget updates install at once;
    Windows Update, Defender, pip, npm and an installer opened for you run alone. `p`
    pauses (what is installing finishes), `x` cancels (queued ones are cancelled, a
    download stops, an install finishes and then counts as cancelled), `t` retries, `i`
    opens a failed winget update's own installer, `C` clears. Updates that need
    administrator rights wait as "Needs administrator rights"; ATLAS never elevates
    itself. When the queue ends, apps (and pip/npm) are checked again.
  - **Programs:** winget's apps. `f` shows Pending, Selected, or Ignored and pinned; `o`
    sorts; `/` searches. `i` ignores a version, `s` keeps the app on its version (winget
    pin), Enter on a hidden one shows it again. Apps winget doesn't know are listed below
    with their website.
  - **Windows:** Security, Quality and servicing, and Optional groups; the restart state;
    pause 1-5 weeks (`w`, then `p`, after a preview; needs administrator rights); the
    history (`o` orders it).
  - **Store:** the Store's automatic updates (`t` turns them on or off, after a preview),
    pending Store apps and those up to date.
  - **Components:** runtimes (.NET, Visual C++, Java, WebView2), Defender's signatures or
    the antivirus that replaces it, and the BIOS card (never installed by ATLAS).
  - **Development:** Python with its outdated pip packages, Node.js with winget's update
    and global npm packages, Git and the other tools. Packages are ticked; `u` previews
    `python -m pip install -U …` or `npm install -g …@latest`.
  - **Schedule:** StellarHub's settings (frequency, day, time window, what is included,
    conditions, apps never touched) and the next run. ATLAS keeps them as one routine,
    "Update automatically", in Scheduled Tasks, so the same engine runs and logs it. As
    with every routine, unattended runs get the updates ready and nothing installs until
    you confirm it (D101); StellarHub only saved the setting.
  - **Linux:** Programs stays the package-manager list (APT, DNF or Zypper, Snap,
    Flatpak) with its terminal handover; Development and Schedule are added.
  - Every install, pause and Store change is recorded in ATLAS's activity log.
- **Keys:** ←/→ and `h`/`l` switch a module's tabs, and digits open sections, so the
  Schedule tab takes ←/→ only while a value is focused, and the pause length is `w`.
- **Not reproduced:**
  - Reading an MSI log to name the program holding a file, and "close it and retry".
  - "Restart only if you're not using the PC": ATLAS never restarts the PC on its own.
  - App icons and animations.

## D104. App Hangar is StellarHub's hangar

- **Context:** StellarHub's App Hangar (`ui/js/modules/hangar.js`, `engine/hangar.py`)
  is a catalog of well-known apps you tick and install in one go with winget, plus kits,
  a queue and a history. ATLAS had Discover Apps: 30 suggested tools with a reason each.
- **Decision:** port it (GPL-3.0) as `internal/hangar` (engine) and four tabs on Windows:
  Catalog, Kits, Queue and History. Linux keeps the previous catalog (winget is
  Windows-only).
  - **Catalog:** StellarHub's 155 apps in its 10 categories and order, with its
    descriptions. `[` and `]` change the category, `f` shows All, Not installed or
    Selected, `space` ticks an app, `a` a whole category, `C` clears, `u` undoes. What is
    installed is read from `winget list` (kept for 10 minutes; `c` checks again) and
    marked. `/` searches the catalog and, after a pause or Enter, winget itself; those
    results are listed under "More on winget". `s` chooses for whom (Default, Just me,
    Everyone; never for Store apps) and `n` whether installed apps are skipped. The
    selection and options are kept between runs.
  - **Install:** `i` previews the list; Enter confirms (an install is undone in Program
    Remover). Apps install one after another with StellarHub's winget command (silent,
    agreements accepted, `--no-upgrade` when skipping). If an app refuses the chosen
    scope it is retried without it and a note says so; "already installed" and "no newer
    version" count as skipped.
  - **Kits:** StellarHub's eight ready-made kits, with what is installed; `enter` adds a
    kit to the selection, `c` customizes it first. `K` saves the selection as your kit;
    your kits have `s` (share code), `e` (export a file to Downloads, never overwriting)
    and `d` (delete, `u` undoes). `i` imports a share code or a kit file's path. Codes
    (`HG1.…`) and files (`stellarhub-hangar-kit`) are StellarHub's, so kits move both ways.
  - **Queue:** progress with download sizes, `p` pauses (the current app finishes), `x`
    cancels, Enter retries a failed app, `t` retries all failed, `i` opens a failed app's
    own installer, `del` removes a waiting app, `C` clears, `K` saves the list as a kit.
    A failure says what winget's code means. When the queue ends, installed apps are
    read again.
  - **History:** the last 60 batches with each app's result; Enter retries the failed
    ones or installs the batch again (with a preview), `K` saves it as a kit, `C` clears
    it (`u` undoes).
  - Every install is recorded in ATLAS's activity log. ATLAS never elevates itself: apps
    that need administrator rights say so when they fail.
- **Not reproduced:**
  - App icons and animations.
  - Closing the program that holds a file and retrying.
  - The button that opens winget's log, and the clipboard copy button (the share code is
    shown to select and copy).
  - File dialogs: kits are exported to Downloads and imported from a typed path.

## D105. Home is StellarHub's Home

- **Context:** StellarHub's Home (`ui/js/modules/home.js`, `engine/pcinfo.py`) shows
  what this PC is and how it is doing: the model and its parts, live figures, what
  is waiting to be done, its health and what is coming up. ATLAS's Home was a "What
  would you like to do?" list with counts from the package-manager scan.
- **Decision:** port it (GPL-3.0). `internal/pcinfo` is StellarHub's `pcinfo.py`: one
  read-only PowerShell run on Windows (CIM classes, the registry's video memory,
  monitor sizes from EDID), and `/sys`, `/proc` and `lspci` on Linux. Its rules are kept:
  placeholder names fall back to the board, the chassis map and handheld rules decide
  the type, integrated and virtual graphics are told apart, and parts come in
  StellarHub's order (graphics, processor, memory, storage, displays, battery,
  network, audio, system). The result is saved and shown at once on the next start,
  then measured again 20 seconds later if it is older than 30 minutes (Home checks
  every 10 minutes while open).
  - **Header:** the model, "{type}, model {code}. {Windows edition}." and how many
    drivers, programs and GB free on the system drive.
  - **Right now · live:** processor, graphics, GPU temperature, video memory, memory,
    system drive, network and battery, with bars, from Live Monitor's readings.
  - **Components:** a tile per part with its short name and a live line; Enter opens
    its card (the details StellarHub shows) and the card's actions open the module
    that does the job (for example Graphics: "Check for a new driver", "View in Live
    Monitor").
  - **To review:** activities running in any module (with progress) and the ones that
    finished while you were elsewhere, then driver updates, program updates and space
    that can be freed, each with when it was checked. The figures are saved whenever
    Driver Updater, Program Updater or the cleanup scan finish, as StellarHub's
    `setPending` does; Enter opens the module.
  - **Health:** good, needs a look, or no antivirus, from Windows Security Center and
    devices with problems; temperatures, uptime, antivirus and the last restore point.
  - **Coming up / Recently** (`v`): the next Scheduled Tasks routines, or the activity
    log.
  - Home only reads; every change happens in a module with its own preview.
  - On Linux, the package-manager scan moves to Program Remover (`s`).
- **Not reproduced:**
  - The 3D model of the PC, the Mosaic illustrations, tile tilt, animations and
    count-up figures.
  - The desktop widget button.
  - The "health over time" chart: Enter on Health opens Live Monitor › Health.
  - On Linux the health card says it is only checked on Windows.


## D106. Settings are StellarHub's settings

- **Context:** StellarHub's Settings (`ui/js/shell.js`, `ui/js/core.js`) are one page
  with sections: Appearance, Home, General, Tools, Data, Shortcuts,
  Administrator, Updates and About. ATLAS's Settings were one list of switches.
- **Decision:** port the sections as tabs (GPL-3.0). `↑` `↓` choose, `Enter` or
  `Space` change a row (cycle its choices, turn it on or off, or start typing), and
  `←` `→` change tabs.
  - **Appearance:**
    - Mode: Match the terminal, Light or Dark.
    - Theme: StellarHub's three, each with a light and a dark version: Deep space
      and Star chart, Dusk and Dawn, Eclipse and Zenith. Their background, raised and
      line tokens are StellarHub's.
    - Colors: the six accent pairs and your own pair (two hex fields). The accent is
      adjusted for the background with StellarHub's `tone` (OKLCH lightness and
      chroma), so a chosen colour stays readable in both modes.
    - Corners: Very round, Round or Square (panel borders).
  - **Home:** where ATLAS opens: Home, Live Monitor or where you left off.
  - **General:**
    - Analyze automatically when opening a module: off by default, as in
      StellarHub. Cleanup and Privacy & Security then wait for `s`.
    - Registry cleaner (Windows).
    - Confirm anything that cannot be undone: always, and can't be turned off.
    - Live data refresh rate: Fast 0.5 s, Normal 1 s, Saver 2 s.
    - Detail, keyboard hints, preview read-only actions and AI explanations.
    - Clearing the saved software list from the last scan.
  - **Tools:** StellarHub's 21 shortcuts (Device Manager, Disk Management,
    Event Viewer and so on), opened with `start`. Hidden on Linux.
  - **Data:**
    - Export to Downloads (`atlas-settings-<date>.yaml`, never over an existing
      file).
    - Import from a path; errors are shown and nothing changes.
    - Open the data folder.
    - Reset to defaults after a preview. Scheduled tasks, history and kits are kept,
      and Undo brings the old settings back until ATLAS closes.
  - **Shortcuts:** the keys.
  - **Administrator:** whether ATLAS is running as administrator. ATLAS never asks to
    be elevated, so this says how to start it elevated yourself.
  - **Updates:**
    - Check now and Check for updates automatically (every 6 hours). These read the
      latest ATLAS release on GitHub; a development build is never behind.
    - Skip this version. Installing stays with winget or the installer.
  - **About:** version, author, the StellarHub credit, the licence, what ATLAS is
    built with and this PC.
  - Old settings files keep working: `theme: light|dark` becomes the mode.
- **Not reproduced:**
  - Language: ATLAS is English only.
  - Background images, animation, sound, the desktop widget, density, interface size
    and solid panels: a terminal draws text, not a window.
  - Home's quick actions (removed with D105).
  - Start with Windows and the tray: ATLAS is a terminal app.
  - Controller navigation and the latency ping.
  - The CPU temperature driver offer.
  - "Always run as administrator" and its hints: ATLAS never elevates itself.
  - Installing features automatically.
  - Turning "Confirm anything that cannot be undone" off: ATLAS always asks for `r`.
  - Downloading and installing updates from inside the app.

## D107. The command palette is StellarHub's

- **Context:** StellarHub's palette (`ui/js/shell.js`, Ctrl+K or the search button)
  finds a module, one of its sections or an action and opens or runs it. ATLAS's `/`
  only searched Program Remover's list.
- **Decision:** port it (GPL-3.0). `Ctrl+K` or `/` opens it; `/` still searches the
  list itself where a screen has one (Program Remover › Programs, Live Monitor ›
  Processes, App Hangar › Catalog).
  - **Rows:** the modules, then StellarHub's actions: its built-in list followed by
    each module's, in the dock's order. Sections (each module's tabs, shown as
    "Module › Tab") join while you type.
  - **Filter:** every typed word must appear, in any order, ignoring case and
    accents. At most 40 rows. With nothing found: "Nothing matches "…". Try
    "drivers", "disk" or "clean"."
  - **Keys:** `↑` `↓` (wrapping) choose, `Enter` opens a module or tab or runs an
    action, `Esc` closes.
  - A module that is busy shows its progress on its row; one that finished while you
    were elsewhere shows "Finished" or "Needs a look".
  - "Switch to light mode", "Switch to dark mode" and "Match the light or dark
    background of the terminal" show only while they would change something, and
    are saved as Settings' Mode row saves them.
  - An action whose tab ATLAS doesn't show is left out (for example "Fix broken
    registry entries" while the registry cleaner is off). Actions about Windows
    itself are only offered on Windows. On Linux "What is taking up drive C:"
    becomes "What is taking up the drive", and "See Windows warnings and errors"
    becomes "See the system's warnings and errors".
  - Every action opens the tab that does the job, so its preview still comes first.
- **Not reproduced:**
  - The actions for features ATLAS doesn't have: "Change the interface size", "Change
    the animation intensity", "Change the sound volume", "Open or close the
    always-on-top widget", "Change the DNS server", "Scan for threats with Microsoft
    Defender" and hunter mode ("Which program is this window").
  - The palette's icons, spring highlight, sounds and the dock peek.
  - "Create a restore point" and "See … backups" come with that feature. The three
    profile switches came with Profiles (D108), "Open the last weekly report" with
    the weekly report (D109).

## D108. Profiles are StellarHub's Normal, Gaming and Quiet

- **Context:** StellarHub 3.0 adds profiles (`engine/profiles.py`,
  `ui/js/profiles.js`): one switch gets the PC ready for a game or saves battery,
  and going back to Normal puts everything as it was.
- **Decision:** port the engine and its controls (GPL-3.0), Windows only.
  - **Engine** (`internal/profiles`): the same steps in the same order. Gaming sets
    the power mode to Best performance, turns Windows notifications off, makes sure
    Game Mode is on and closes the apps you chose; Quiet sets Best power efficiency
    and the lighter effects. Each value it changes is written down first
    (`profiles/active.json`, written atomically), and going back to Normal puts a
    value back only if it is still what the profile set: a change you made
    meanwhile is kept. Switching from Gaming to Quiet goes through Normal.
  - **Power mode:** the overlay of the source the PC runs on; the other source's is
    changed when you plug in or unplug (checked every 10 s while ATLAS runs). On a
    plan other than Balanced, Windows has no power mode to set, so the step says
    "Your power plan decides the power mode."
  - **Apps:** only your own (same user, not under the Windows folder), never ATLAS,
    the terminal, your antivirus or the app in full screen. They are asked to close
    with WM_CLOSE, as if you closed them; one that still shows a window after 5 s
    (it may be asking to save) is left open and named in the result. They open
    again on Normal when "Open them again afterwards" is on, never as administrator.
  - **Safety net:** a RunOnce entry (`atlas -restore-profile`) undoes a profile left
    on if ATLAS doesn't close normally; the next start of ATLAS does the same and
    says "ATLAS returned to the Normal profile when it last closed."
  - **Chooser:** `Ctrl+P` (StellarHub's top-bar button) lists Normal, Gaming and
    Quiet with their lines, marks the one that is on, shows each step while it
    switches and "On battery, best performance drains it faster." under Gaming,
    and ends with "Change what profiles do", which opens Settings › Profiles. The
    header shows the profile that is on. The palette has StellarHub's three actions,
    each only while it would change something.
  - **Settings › Profiles** (after Home): StellarHub's two cards. Gaming: Power mode,
    Turn off Windows notifications, Game Mode, Calm ATLAS. Quiet: Power mode,
    Lighter effects, Turn off Windows notifications, Calm ATLAS. Then "Close these
    apps" with "Add an app" (the running apps you may add, largest first; `r` looks
    again, `a` types a file name) and "Open them again afterwards".
  - **Calm ATLAS** holds scheduled tasks and the animations while the profile is on;
    **Lighter effects** reads the live figures every 2 seconds at most and stops the
    animations.
  - The result is StellarHub's toast as the status line, for example "Gaming profile
    on · 2 apps closed", a warning when an app didn't close or a step failed.
  - Quitting ATLAS goes back to Normal, as StellarHub does when it exits.
- **Changed from StellarHub:** every switch is previewed first, with what will
  change and which apps will close (StellarHub asks only when apps would close).
  Enter confirms it: everything is put back by Normal.
- **Not reproduced:** the tray menu and tray panel, the sounds, the button's icons
  and animations, the "Undo" button on the toast (Ctrl+P is the way back), the file
  picker of "Add another app…" (you type the file name), and the pause of App
  Hangar's and Program Updater's downloads by Calm (they run only when you start
  them).

## D109. The weekly report is StellarHub's

- **Context:** StellarHub 3.0 (`engine/weekly.py`, `ui/js/weekly.js`) writes, once a
  week, a short summary of what it did and how the PC's health is trending, with one
  useful tip. It replaces Scheduled Tasks' weekly notification, which ATLAS kept as
  a switch with nothing behind it.
- **Decision:** port it (GPL-3.0), engine in `internal/weekly`.
  - **When:** on the day chosen in Scheduled Tasks › Notifications (Sunday by
    default), from 18:00 local time, at the first check (every 10 s on the
    Scheduled Tasks loop, in the background process or in ATLAS) where you used the
    PC in the last 10 minutes, outside quiet hours, with nothing in full screen and
    no profile with Calm ATLAS on. A PC that was off catches up for 3 days; after
    that the week is skipped. One report per ISO week ("2026-W48"); a week never
    starts before the end of the last one. The first waits 5 days.
  - **What:** only existing histories. The activity history now stores what an entry
    counts (StellarHub's `x`; database v4): space freed by Cleanup, Storage Checker's
    deletions and Duplicates, programs and drivers updated, programs uninstalled,
    registry entries fixed and repairs that worked. Scheduled Tasks' log adds its runs,
    space freed and updates; a routine's own work is counted there only, never twice.
    Then Health over time, Home's counts of programs to update and junk, the restore
    points and the routines.
  - **Lines:** "Freed 4.2 GB of space.", "Updated 6 apps and 1 driver.", "Removed 2
    programs.", "Fixed 3 problems.", "Scheduled tasks ran 5 times.", or "A quiet week:
    nothing needed your attention."; "Health: steady." or "Health: one thing to look
    at."
  - **Tip:** the first that applies, never last week's: Health over time's alert, programs
    to update, at least 2 GB to clean, no restore point in 30 days, slower startup,
    no routines. Its button opens the module. A week with nothing to say and only
    standing advice makes no report.
  - **Where:** ATLAS's window says "Your week with ATLAS is ready" when a report arrives
    while it is open; the background process sends a system notification ("4.2 GB
    freed, 6 apps updated, health steady."). Home › Recently gets "Weekly report
    ready", which opens the sheet "Your week"; the palette has "Open the last weekly
    report". In the sheet `Enter` is the tip's button, `d` "Don't send weekly
    reports", `Esc` closes it.
  - **Switch:** Settings › General › Weekly report, the same switch as Scheduled Tasks ›
    Notifications › Weekly report, whose day picker sets the day.
- **Changed from StellarHub:** restore points are listed by Windows only to
  administrators; StellarHub reads them in process with WMI, ATLAS asks PowerShell
  (once a week, administrator mode only). Points ATLAS created count in any mode.
- **Not reproduced:** the toast's View button (the status line says where the report
  is), "Undo" after turning reports off (Settings › General turns them on again), the
  sample week, and dates in other languages.

## D110. Backups and restore is StellarHub's

- **Context:** StellarHub 3.0 (`engine/backups.py`, `ui/js/backups.js`) has a Settings
  section that shows Windows' restore points and System Protection next to its own
  backups, so a user finds every way back in one place. ATLAS had the pieces
  (restore points before drivers, uninstalls and Super Optimizer; driver backups;
  the quarantine) but no place that showed them together.
- **Decision:** port it (GPL-3.0), engine in `internal/backups`, tab Settings › Backups
  after Data (StellarHub's order), shown when ATLAS has a data folder.
  - **System Protection card:** "System Protection is on for C:" with the restore
    point count, the newest and the space used of the maximum; off: "System
    Protection is off for C:" and the space control (2–30 %, 10 % by default; `e` then
    `←` `→`), `Enter` turns it on after a preview (`Enable-ComputerRestore`, `vssadmin
    resize shadowstorage`); on: `Enter` or `c` asks for a name and creates a restore
    point after a preview, `e` changes the space. Normal mode: "Restore points need
    administrator mode" and `Enter` goes to Settings › Administrator (ATLAS never
    elevates itself). A policy or a disabled Volume Shadow Copy service is said as
    StellarHub says it; `Enter` opens Services. Other fixed drives show whether they
    are protected. `o` opens System Restore.
  - **Creating:** the shared helper of the Driver Updater and Program Remover, which
    lifts Windows' one-a-day limit for that one creation and checks a new point
    appeared, after StellarHub's prechecks (administrator, policy, services,
    protection). Unnamed: "ATLAS, manual restore point". It shows the time so far
    ("Creating the restore point (0:42). This can take a few minutes.").
  - **Deleting a restore point:** only that one: the shadow copy Windows made for it
    when exactly one matches (same system volume, within 2 minutes, close to no other
    point), else the System Restore API by its sequence number; if the list changed
    since it was read, nothing is deleted. Destructive: `r` confirms, `Enter` doesn't.
  - **ATLAS backups:** Super Optimizer's services and registry copies (`u` puts one back
    through Super Optimizer's own undo, now by id; `o` shows it; `d` sends it to the
    Recycle Bin), the driver backups, and the Program Remover quarantine, read only
    (`Enter` goes to Program Remover › Quarantine). A group with backups older than 30
    days offers `x` "Delete old ones". Three per group, then "Show n more". Moving to
    the Recycle Bin is reversible, so `Enter` confirms it.
  - **Settings backup:** `Enter` exports the settings; `i` goes to Settings › Data.
  - Every creation, change and deletion is recorded in the activity history.
  - Palette: "Create a restore point" (Windows) and "See ATLAS backups". The weekly
    report's restore point tip now opens this tab.
- **Changed from StellarHub:** ATLAS keeps all its backups in one data folder, so there
  is no separate per-user Super Optimizer folder. The registry override that lifts
  the one-a-day limit is put back by the same PowerShell call (`finally`) instead of
  a marker file. Linux has no restore points: the card says so and only ATLAS's
  backups are listed.
- **Not reproduced:** the moving orbit, the administrator relaunch that reopens the
  section and presses the same button again (ATLAS never relaunches itself), and the
  sample data.

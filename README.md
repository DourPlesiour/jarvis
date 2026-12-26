# Jarvis — PC Control Center

A personal Windows 11 control centre for keeping files tidy, the PC lean and creative tools organised, plus phone-to-PC transfer, voice-over recording with no app on the phone, and personal and business finance with invoicing. Everything runs locally. Nothing is uploaded to the internet (Finance only looks up exchange rates).

![Jarvis icon](assets/jarvis-64.png)

## Modules

| | Module | What it does |
|---|---|---|
| 1 | File Organizer | Sorts folders by rules, category, date or extension. Shows a preview first, can run on a schedule, and every run can be undone |
| 2 | Bulk Renamer | Find/replace (incl. regex), numbering, dates, case, prefix/suffix and extensions, with an exact before/after preview and undo |
| 3 | PC Inventory | Installed apps and their history (installs, uninstalls, version changes) with evidence, plus leftover folders |
| 4 | Cleanup Center | Temp files, caches, SHA-256 duplicates, empty folders, old downloads, large and old files, leftovers, Recycle Bin. Items go to the Recycle Bin or an undoable quarantine only |
| 5 | Creative Plugin Manager | After Effects, Premiere Pro, Photoshop, DaVinci Resolve, OFX, VST/CLAP, CEP/UXP: versions, duplicates, search, CSV export. Read-only |
| 6 | Wireless Transfer | Scan a QR code with the phone's camera to move files and folders both ways over Wi-Fi. HTTPS, PIN, confirmation on the PC, resumable and verified |
| 7 | Mobile Voice Recorder | Records voice-overs in the phone's browser as true WAV (16/24-bit) or WebM/Opus, then saves them straight to your PC. Converts to WAV on the PC |
| 8 | Windows Safety Guard | 4 protection levels and a Permanent Safety Lock, so Windows and program files can't be damaged by mistake |
| 9 | Storage Analyzer | Drive usage and history, folder sizes, largest files, file types |
| 10 | Startup Manager | See and switch startup apps on or off, with warnings for important ones. Services are never touched |
| 11 | Quick Launcher | Favourite apps, folders and projects, plus Ctrl+K search |
| 12 | Backup & Restore | Back up Jarvis's data or chosen folders, verify by SHA-256, restore without overwriting |
| 13 | Dashboard | Everything at a glance |
| 14 | **Finance** (new in 1.1.0) | Personal and business ledgers in BDT, USD and AUD: accounts and wallets, income, expenses, transfers, PDF invoices and payments, bills, recurring items, budgets, 11 reports (PDF/Excel/CSV), live exchange rates with frozen historical rates, optional PIN, verified backups. See [docs/FINANCE.md](docs/FINANCE.md) |

## Install

1. Run **`Jarvis_Setup.exe`**.
2. If Windows shows "Windows protected your PC", click **More info**, then **Run anyway**. Jarvis isn't code-signed.
3. Choose the install folder and the options (desktop shortcut, start with Windows).
4. Click **Install**.

Requirements: Windows 10 (1809+) or Windows 11, 64-bit, and Microsoft Edge WebView2 Runtime. WebView2 is built into Windows 11; the installer tells you if it's missing.

Uninstalling removes the program but keeps your data (`%LOCALAPPDATA%\Jarvis`) and your backups.

## Update

Already have Jarvis? Run **`Jarvis-Update-1.1.0.exe`**. It updates the installed copy in place: it closes Jarvis, saves a copy of everything it replaces, upgrades the database, checks the result, rolls back if anything fails, and starts the new version. See [docs/UPDATING.md](docs/UPDATING.md).

**Check it once on your PC.** Open Command Prompt and run:

```
"%LOCALAPPDATA%\Programs\Jarvis\Jarvis.exe" --selftest
```

Each line shows PASS, FAIL or INFO.

## Documentation

| File | Contents |
|---|---|
| [docs/USER_GUIDE.md](docs/USER_GUIDE.md) | How to use every module, including pairing your phone |
| [docs/FINANCE.md](docs/FINANCE.md) | Finance: accounts, invoices, currencies, reports, backups, accounting basis |
| [docs/UPDATING.md](docs/UPDATING.md) | Applying updates, rollback and recovery, building an update |
| [docs/KNOWN_LIMITATIONS.md](docs/KNOWN_LIMITATIONS.md) | What Jarvis can't do, and why |
| [DEVELOPMENT_STATUS.md](DEVELOPMENT_STATUS.md) | Completed features, test results, what's still to test |
| [docs/DATABASE.md](docs/DATABASE.md) | Database schema, migrations, backup and recovery |
| [docs/BUILD.md](docs/BUILD.md) | Building the exe and installer from source |
| [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) | Open-source licences |

## Technology

- **Go 1.24** produces a single self-contained `Jarvis.exe` (about 14 MB, no runtime needed). It calls native Windows APIs directly: Known Folders, the registry, SHFileOperation (Recycle Bin), MoveFileEx, COM file dialogs, Shell_NotifyIcon and the event log.
- **Microsoft Edge WebView2** hosts the interface, built with Preact + htm (vendored, no build step).
- **SQLite** stores the data (WebAssembly build, so there are no DLLs), with WAL mode, migrations, integrity checks and automatic snapshots.
- **Inno Setup 6** builds the installer (first install and recovery); **Jarvis-Update.exe** applies updates.
- Finance PDFs use **go-pdf/fpdf** with embedded **Noto Sans** fonts (৳ included), and Excel files are written directly (no Office needed).

The brief preferred C#/.NET/WPF. The build environment couldn't download .NET packages, so a WPF app couldn't be compiled or tested, and the brief says not to ship untested work. Go + WebView2 gives the same result: a native, self-contained Windows app.

## Project layout

```
cmd/jarvis/            entry point, window host, tray, self-test, Windows resources
internal/safety/       Windows Safety Guard (path classifier + policy)
internal/fsops/        journaled file executor: move/rename/recycle/quarantine + undo
internal/store/        SQLite, migrations, operation journal
internal/winx/         Windows API wrappers (with dev fallbacks for other OSes)
internal/organizer/    File Organizer        internal/renamer/   Bulk Renamer
internal/inventory/    PC Inventory          internal/cleanup/   Cleanup Center
internal/plugins/      Plugin Manager        internal/storage/   Storage Analyzer
internal/startup/      Startup Manager       internal/launcher/  Quick Launcher
internal/backup/       Backup & Restore      internal/transfer/  Wireless Transfer + phone web app
internal/finance/      Finance & Accounting (ledger, invoices, PDFs, reports, backups)
internal/updater/      in-place updater core (journal, verify, swap, rollback)
cmd/jarvis-update/     Jarvis-Update.exe        cmd/build-update/  builds the update package
internal/api/          local HTTP API + desktop web interface
internal/app/          wiring, background tasks, database recovery
installer/jarvis.iss   Inno Setup script
build.ps1 / build.sh   build scripts (Windows / Linux-macOS)
```

## Privacy and security

- The interface talks to Jarvis over `127.0.0.1` only, using a random port and a secret token that changes every launch.
- Wireless Transfer runs only while you have a session open. It listens on your private network address only and needs the QR token, the 6-digit PIN and your confirmation on the PC. Sessions expire automatically.
- Received files are never opened or run automatically, and are marked as coming from another device.
- No telemetry and no cloud services. Finance fetches exchange rates (no personal data is sent) and works fully offline with the last saved rates.

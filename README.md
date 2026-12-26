# Jarvis — PC Control Center

One calm place on Windows for your money, your work, your files and your PC. Everything stays on your computer: no account, no cloud, no tracking.

![Dashboard, light](docs/images/dashboard-light.jpg)

<details><summary>Dark version</summary>

![Dashboard, dark](docs/images/dashboard-dark.jpg)

</details>

## What's inside

| Section | What it does |
|---|---|
| **Dashboard** | Cash, income, spending, PC health and what is worth doing now |
| **Finance** | Personal and business money in BDT, USD and AUD: invoices with PDF, bills, budgets, recurring items, cash forecast, reports. Share or split any entry between the two sides, and Jarvis keeps track of who owes whom |
| **Work** | Projects, tasks and a timer that turns hours into invoices |
| **Library** | Prompts, `SKILL.md` files, snippets, notes and links, with search, tags and one-click copy. Prompts can have `{{blanks}}` |
| **Files** | Organise, bulk rename, change extensions, clean up, and see what fills your drives. Preview first, undo after |
| **This PC** | Live monitor, installed apps, startup programs, creative plug-ins |
| **Tools** | Eye breaks and small reminders, phone transfer by QR code with a voice recorder, quick launcher |
| **Safety** | Backups, history with undo, and a guard that keeps Windows files safe |

Press **Ctrl + K** anywhere to find something or add it in a sentence.

## Install

1. Run **`Jarvis_Setup.exe`**.
2. If Windows shows "Windows protected your PC", click **More info**, then **Run anyway**. Jarvis isn't code-signed.
3. Choose the install folder and the options (desktop shortcut, start with Windows).
4. Click **Install**.

Requirements: Windows 10 (1809+) or Windows 11, 64-bit, and Microsoft Edge WebView2 Runtime. WebView2 is built into Windows 11; the installer tells you if it's missing.

Uninstalling removes the program but keeps your data (`%LOCALAPPDATA%\Jarvis`) and your backups.

## Update

Already have Jarvis? Run **`Jarvis-Update-5.0.0.exe`**. It updates the installed copy in place: it closes Jarvis, saves a copy of everything it replaces, upgrades the database, checks the result, rolls back if anything fails, and starts the new version. See [docs/UPDATING.md](docs/UPDATING.md).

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
| [CHANGELOG.md](CHANGELOG.md) | What changed in each version |
| [PRIVACY.md](PRIVACY.md), [SECURITY.md](SECURITY.md) | What stays on your PC, and how it is protected |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Working on Jarvis yourself |
| [docs/DATABASE.md](docs/DATABASE.md) | Database schema, migrations, backup and recovery |
| [docs/BUILD.md](docs/BUILD.md) | Building the exe and installer from source |
| [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) | Open-source licences |

## Technology

- **Go 1.24** produces a single self-contained `Jarvis.exe` (no runtime needed). It calls native Windows APIs directly: Known Folders, the registry, SHFileOperation (Recycle Bin), MoveFileEx, COM file dialogs, Shell_NotifyIcon and the event log.
- **Microsoft Edge WebView2** hosts the interface, built with Preact + htm (vendored, no build step).
- **SQLite** stores the data (WebAssembly build, so there are no DLLs), with WAL mode, migrations, integrity checks and automatic snapshots.
- **Inno Setup 6** builds the installer (first install and recovery); **Jarvis-Update.exe** applies updates.
- Finance PDFs use **go-pdf/fpdf** with embedded **Noto Sans** fonts (৳ included), and Excel files are written directly (no Office needed).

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
internal/library/      Library               internal/wellbeing/ eye breaks and reminders
internal/work/         projects, tasks, timer internal/insights/  forecast and hints
internal/assistant/    typed commands (Ctrl+K)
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

## Licence

[MIT](LICENSE). Fonts, icons and libraries keep their own licences: see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

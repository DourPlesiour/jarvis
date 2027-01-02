# Jarvis — PC Control Center

One calm place on Windows and Mac for your money, your work, your files and your computer. Everything stays on your computer: no account, no cloud, no tracking.

![Dashboard, light](docs/images/dashboard-light.jpg)

<details><summary>Dark version</summary>

![Dashboard, dark](docs/images/dashboard-dark.jpg)

</details>

## What's inside

| Section | What it does |
|---|---|
| **Dashboard** | Cash, income, spending, PC health and what is worth doing now |
| **Finance** | Personal and business money in BDT, USD and AUD: invoices with PDF, bills, budgets, recurring items, cash forecast, reports. Share or split any entry between the two sides, and Jarvis keeps track of who owes whom. Optional Pro tools add profit layers, ROI, a book check, loans and economics |
| **Work** | Projects, tasks and a timer that turns hours into invoices |
| **Library** | Prompts, `SKILL.md` files, snippets, notes and links, with search, tags and one-click copy. Prompts can have `{{blanks}}` |
| **Files** | Organise, bulk rename, change extensions, clean up, and see what fills your drives. Preview first, undo after |
| **This PC** | Live monitor, installed apps, startup programs, creative plug-ins (the last two on Windows only) |
| **Control** | Volume, balance and equalizer for every speaker and headphone, Bluetooth, USB and other devices, wallpaper (also Wallpaper Engine), tray programs, and shutdown, restart or wake on a schedule (Windows only) |
| **Tools** | Eye breaks and small reminders, phone transfer by QR code with a voice recorder, quick launcher |
| **Safety** | Backups, history with undo, and a guard that keeps system files safe |

Press **Ctrl + K** anywhere to find something or add it in a sentence.

## Install or update

**[Download the latest version](https://github.com/DourPlesiour/jarvis/releases/latest)** for Windows or Mac. Free and open source (MIT).

### Windows

1. Run **`Jarvis-6.0.0-Windows-Setup.exe`**.
2. If Windows shows "Windows protected your PC", click **More info**, then **Run anyway**. Jarvis isn't code-signed.
3. Click **Fast install**, or **Choose for myself** to pick the folder and options.
4. When it says it's done, click **Open Jarvis**.

If Jarvis is already installed, the same file updates it and keeps your data. It saves a copy first and puts the old version back if anything fails. See [docs/UPDATING.md](docs/UPDATING.md).

Needs Windows 10 (1809+) or Windows 11, 64-bit, with Microsoft Edge WebView2 (built into Windows 11).

### Mac

1. Unzip **`Jarvis-6.0.0-Mac.zip`** and drag **Jarvis** into **Applications**.
2. Open it. The first time, macOS says it can't check the app. Click **Done**, then open **System Settings › Privacy & Security**, scroll down and click **Open Anyway**.

Jarvis opens in its own window if you have Chrome, Edge or Brave, and in Safari otherwise. It keeps running in the background; open it again to bring the window back, or use **Settings › Quit Jarvis** to stop it. To update, quit Jarvis and replace the app.

Needs macOS 12 or newer. The Mac version is new: it is built and checked automatically, but has had little use on real Macs. Please report what you find.

### Your data

Removing the program keeps your data (`%LOCALAPPDATA%\Jarvis` on Windows, `~/Library/Application Support/Jarvis` on a Mac) and your backups.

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
| [docs/BUILD.md](docs/BUILD.md) | Building the Windows setup and the Mac app |
| [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) | Open-source licences |

## Technology

- **Go 1.24** produces a single self-contained program (no runtime needed). On Windows it calls native Windows APIs directly: Known Folders, the registry, SHFileOperation (Recycle Bin), MoveFileEx, COM file dialogs, Shell_NotifyIcon and the event log. On a Mac it uses the tools that come with macOS.
- **Microsoft Edge WebView2** hosts the interface on Windows, built with Preact + htm (vendored, no build step).
- **SQLite** stores the data (WebAssembly build, so there are no DLLs), with WAL mode, migrations, integrity checks and automatic snapshots.
- The setup window is part of this project; inside it, **Inno Setup 6** does the first install and Jarvis's own updater does the rest. The Mac app is packed and signed (ad hoc) in Go, so no Mac is needed to build it.
- Finance PDFs use **go-pdf/fpdf** with embedded **Noto Sans** fonts (৳ included), and Excel files are written directly (no Office needed).

## Project layout

```
cmd/jarvis/            entry point, window host, tray, self-test, Windows resources
internal/safety/       Safety Guard (path classifier + policy)
internal/fsops/        journaled file executor: move/rename/recycle/quarantine + undo
internal/store/        SQLite, migrations, operation journal
internal/winx/         Windows, Mac and Linux (development) system functions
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
cmd/jarvis-setup/      the setup window       cmd/build-update/  builds the update package
cmd/build-mac/         builds and signs Jarvis.app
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

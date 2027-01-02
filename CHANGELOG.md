# Changelog

## 6.0.0 — 2 January 2027

Installs over any earlier version and keeps your data. The new **Control** section is Windows only.

### New
- **Sound**: volume, mute, left and right balance, and on or off for every speaker, headphone and microphone; the default device; the volume of each app; and a ten-band equalizer with bass, treble and presets. The equalizer needs the free program Equalizer APO.
- **Devices**: Bluetooth on or off, USB and other connected devices on or off, safe removal of USB drives, screen brightness, and what is on your motherboard. Keyboards, mice and parts Windows needs are protected.
- **Wallpaper**: pick from your Wallpaper Engine library, the pictures that come with Windows, or your own file, per monitor for Wallpaper Engine. *Put back my old wallpaper* restores what you had.
- **Tray**: the programs beside the clock. Keep an icon on the taskbar, open a program or close it.
- **Power**: shut down, restart, sleep, hibernate, lock, screen off, sign out and BIOS settings, now, after a timer, or on a schedule. A countdown lets you cancel or wait 30 minutes. A schedule can also wake the computer from sleep.

### Fixed
- File dialogs and other Windows calls could, rarely, fail at random.

## 5.0.0 — 27 December 2026

Installs over any earlier version and keeps your data. The database is copied before the upgrade.

### New
- **Jarvis for Mac** (macOS 12 or newer, Apple and Intel chips). The same app with its own Safety Guard rules for macOS. Startup programs, creative plug-ins and full-screen breaks are Windows only.
- **One setup window.** `Jarvis-5.0.0-Windows-Setup.exe` installs or updates: pick *Fast install* or choose the folder and options, watch the progress, open Jarvis. No console window.
- **Pro tools in Finance**, off until you turn them on: profit layers (CM1, CM2, CM3), break-even, ROI and ad return, NPV and IRR, a check of your records, loan plans, price elasticity, inflation and growth.
- **Share money between Personal and Business.** Pay from any account in either ledger, split an entry by percentage or amount, move entries in bulk, and see who owes whom. *Settle up* records the payment back without counting it as income or an expense.
- **Library** for prompts, `SKILL.md` files, snippets, notes and links: search, tags, pinning, import, export as zip, and `{{blanks}}` that Jarvis asks for when you copy.
- **Breaks.** Every 20 minutes the screen is covered for 30 seconds, then comes back by itself. Length, timing and style (cover, lock Windows, or only a reminder) are up to you. It waits for calls and full-screen apps, and stepping away counts as a break. Optional water, stretch and wind-down reminders.
- **Extension changer** with a preview, a warning when formats differ, and undo.
- **Work**: projects, tasks and a timer that becomes an invoice.
- **Dashboard** with headline figures, a 12-month chart, a spending pie, PC health and suggestions.
- **Cash forecast** and spending hints in Finance. Typed commands in Ctrl + K.
- **Notifications** bell and soft sounds, both adjustable.

### Changed
- Seventeen menu entries became nine, with tabs inside each section. Old links and search still work.
- New look in light and dark, built from three colours: one dark, one light and one blue. Headings use Ubuntu, text uses Inter; both ship with the app.
- Smooth movement: buttons press in, tabs slide, numbers count up, finished actions turn into a tick, sections rise into place. *Settings, Look and sound* turns it off, and Jarvis follows your system's reduced-motion setting.
- Clean `go.mod`: libraries are the unmodified official releases.

## 1.2.0 to 1.4.0
Released without separate notes in this repository. They added card and gateway fees on invoices, Payoneer withdrawals, P2P exchange with rate comparison, custom exchange rates and cleanup across all drives. 5.0.0 keeps all of it.

## 1.1.0 — 22 November 2026

### New
- **Finance & Accounting** (sidebar › Finance): personal and business ledgers in BDT, USD and AUD; accounts and wallets; income, expenses, transfers; invoices with PDF, payments and revisions; customers and vendors; bills; recurring items; budgets; 11 reports with PDF/Excel/CSV export; live exchange rates with frozen historical rates; optional PIN; verified finance backups and restore; audit history. See [docs/FINANCE.md](docs/FINANCE.md).
- **Updater** `Jarvis-Update-<version>.exe`: in-place updates with backup, verification, database migration check, automatic rollback and interrupted-update recovery. See [docs/UPDATING.md](docs/UPDATING.md).
- `Jarvis.exe --update-check` (used by the updater).

### Changed (existing files; small, targeted edits)

| File | Change |
|---|---|
| `internal/store/migrations.go` | Migration 2 appended (Finance tables). Migration 1 untouched |
| `internal/store/store.go` | Copy of the database before any schema upgrade; `ErrMigration`; `LatestSchema()` |
| `internal/app/app.go` | Creates the Finance service, runs its background tick on its own goroutine, treats a failed upgrade as an error (not as damage), one-time "updated" notice |
| `internal/api/api.go` | Registers the Finance routes; adds Finance hits to Ctrl+K search (only while unlocked) |
| `cmd/jarvis/main.go`, `cmd/jarvis/host_windows.go` | `--update-check` flag; listens for the updater's quit signal |
| `internal/config/config.go` | Version 1.1.0 |
| `internal/api/web/js/app.js` | Finance sidebar entry; finance icons in the Ctrl+K palette |
| `internal/api/web/js/core.js` | API errors carry the server's response data (used for the duplicate confirmation) |
| `internal/api/web/styles.css` | Finance styles appended; toasts no longer block clicks on dialog buttons |
| `internal/api/web/icons.svg` | 37 Lucide icons added |
| `build/resources/jarvis.rc`, `cmd/jarvis/rsrc_windows_amd64.syso` | Version resource 1.1.0 |
| `build.sh`, `build.ps1` | Default version 1.1.0; also build the update package and `Jarvis-Update-<version>.exe` |
| `installer/jarvis.iss` | Version 1.1.0; ships FINANCE.md and UPDATING.md; removes updater leftovers on uninstall |
| `go.mod`, `go.sum`, `vendor/modules.txt` | New dependency go-pdf/fpdf v0.9.0 |
| `README.md`, `THIRD_PARTY_NOTICES.md`, `docs/*.md`, `DEVELOPMENT_STATUS.md` | Documentation |

### New files
`internal/finance/` (service, fonts, tests), `internal/api/finance.go` (+ test), `internal/api/web/js/pages/finance.js` and `pages/finance/*`, `internal/updater/` (+ tests), `cmd/jarvis-update/`, `cmd/build-update/`, `cmd/jarvis/updatecheck.go`, `internal/store/migrate_test.go`, `docs/FINANCE.md`, `docs/UPDATING.md`, `CHANGELOG.md`, `.gitignore`.

### New dependencies
- `github.com/go-pdf/fpdf` v0.9.0 (MIT): PDF generation. Only its root package is vendored, and it uses only the Go standard library.
- Noto Sans and Noto Sans Bengali fonts (SIL OFL 1.1): embedded subsets for PDFs.

No other dependencies were added. Excel files are written by Jarvis itself, PIN hashing uses Go's standard `crypto/pbkdf2`, and the interface keeps using the vendored Preact/htm with no build step.

## 1.0.0 — 16 November 2026
First release (13 modules, Safety Guard, installer).

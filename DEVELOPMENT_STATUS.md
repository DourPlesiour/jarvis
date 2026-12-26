# Development status — Jarvis 1.1.0

Last updated: 22 November 2026

Jarvis 1.1.0 adds the **Finance & Accounting** module and an **in-place updater** to the existing 1.0.0 application. All 13 original modules, the Safety Guard, the database layer and the installer are unchanged apart from the small hooks listed in [CHANGELOG.md](CHANGELOG.md). This file is the honest scorecard: what is done, how it was tested, and what still needs a real Windows 11 PC.

## Summary

| Area | Status |
|---|---|
| All 13 original modules | Unchanged; their 31 original tests still pass; every page loads with no JavaScript errors |
| Finance module (14th) | Complete; tested by Go tests, API tests and 20 end-to-end browser steps |
| Database upgrade 1 → 2 | Tested with a real 1.0.0 database (data kept, copy made before upgrade, failed upgrade leaves data untouched) |
| Updater (`Jarvis-Update-1.1.0.exe`) | Core tested on Linux with real 1.0.0 and 1.1.0 builds, including rollback and recovery after interruption. Windows-specific parts compile; **not yet run on Windows** |
| Windows builds | `Jarvis.exe` 1.1.0 and `Jarvis-Update-1.1.0.exe` cross-compiled and verified (PE x64, embedded checksums) |
| Installer `Jarvis_Setup.exe` 1.1.0 | Script updated; **not compiled here** (no Inno Setup or Wine in this build environment). Run `build.ps1` on Windows |
| Physical Windows 11 PC / Android phone | **Not yet tested** (as in 1.0.0) |

## Finance — completed features

- [x] Personal and Business ledgers kept separate; a read-only Consolidated view for the dashboard, lists and reports
- [x] BDT, USD, AUD amounts stored as integer minor units (never floating point)
- [x] Live exchange rates (open.er-api.com, plus two fallbacks), cached, auto-refresh, manual refresh, manual override, offline-safe
- [x] **Frozen historical rates:** every entry stores its rates and converted values; rate changes, overrides and reporting-currency changes never alter history (tested)
- [x] Realised exchange differences (transfers, invoice payments) shown separately from unrealised valuation
- [x] Dashboard: 6 headline figures, each compared with the previous period, with the calculation method on hover and click-through; 12-month trend; category breakdown; balances; upcoming; overdue invoices; budget alerts; date presets and custom range; a note whenever cached rates are used
- [x] Invoices: auto-numbering (configurable, never reused), lines with qty/price/discount, invoice discount, optional tax, live totals, statuses (Draft/Sent/Partially paid/Paid/Overdue/Cancelled), partial and multiple payments, overpayment refused, double-submit safe, revision history for issued invoices, duplicate, search and filters, offline PDF with logo and ৳ support, Open/Print, Download
- [x] Income and expenses with categories (customisable), contacts, payment method, project, notes, receipts (image/PDF, checked by content)
- [x] Duplicate detection (identical entry, or manual income matching an open invoice)
- [x] Accounts and wallets with opening balances; balances always recomputed; transfers (same or cross-currency, fees as expenses, between ledgers) never counted as income or expense
- [x] Customers and vendors with invoice history and billed/paid/outstanding totals
- [x] Bills (payables) with partial payments
- [x] Recurring items (daily/weekly/monthly/yearly/every N days; reminder or automatic); each date recorded at most once, even after downtime; deleted occurrences never come back
- [x] Budgets (monthly or custom) with warning and over-budget states
- [x] 11 reports with date and currency filters; export to PDF, Excel (.xlsx) and CSV; transaction export
- [x] Finance search, plus Finance results in Ctrl+K (hidden while locked)
- [x] Optional Finance PIN (PBKDF2), idle auto-lock, throttling, one-time recovery code, enforced on the server
- [x] Soft delete with Trash and restore, typed confirmation for permanent deletes, audit history of every change
- [x] Finance backups: scheduled and manual, SHA-256 manifest, written as .partial and renamed after verification, all-or-nothing restore with a safety backup first, finance-only database export

## Updater — completed features

- [x] Separate `Jarvis-Update-<version>.exe` with the program files embedded; versioned manifest with SHA-256 per file
- [x] Finds the installation (Inno Setup registry entries, per-user and all-users, default folders, or `--target`)
- [x] Compatibility: minimum version, no downgrade, "already installed" (idempotent), `--repair`
- [x] Closes Jarvis normally (new quit signal, plus the tray menu's Exit command for 1.0.0); never force-closes
- [x] Backs up the replaced program files and the database; journaled steps; staged and verified files; rename-based swap
- [x] Validates with `Jarvis.exe --update-check` (migration with a pre-upgrade copy, integrity check, version and schema compared)
- [x] Automatic rollback on failure; recovery of an interrupted update on the next run
- [x] Administrator prompt only for all-users installs; Jarvis restarted afterwards; one-time "updated" notice; log file per update

## Pending (needs your hardware)

- [ ] Run `Jarvis-Update-1.1.0.exe` on your Windows 11 PC over the installed 1.0.0 (both with Jarvis open and closed)
- [ ] First run of Finance in the WebView2 window: PDF Open/Print with your PDF viewer, file downloads, logo upload
- [ ] All-users install: confirm the administrator prompt and the Apps & Features version update
- [ ] Compile `Jarvis_Setup.exe` 1.1.0 with `build.ps1` (Inno Setup) as the recovery installer
- [ ] Items still pending from 1.0.0: `--selftest` on Windows 11, Android pairing, the firewall prompt and the per-user installer mode

## Known bugs

- **None open.** Problems found during testing were fixed and re-tested (list below).
- Known limitations (not bugs) are listed in [docs/KNOWN_LIMITATIONS.md](docs/KNOWN_LIMITATIONS.md). The main one: Bangla text isn't shaped correctly in PDF invoices.

### Fixed during 1.1.0 testing

| Issue | Fix |
|---|---|
| Writes inside a database transaction read settings through a second query and deadlocked (the database has one connection) | Finance settings are cached in memory |
| Finance restore held the only database connection while writing its audit entry | The restore connection is released first |
| An opening balance counted before its own date (balance on a past date, cash-flow report) | It counts from its opening date only |
| Recurring items used the real clock for their creation date | They use the service clock (correct in tests and time-zone safe) |
| Deleting an auto-recorded recurring entry would have re-created it on the next run | The date is marked "skipped" |
| Choosing an invoice in Ctrl+K while already on the Invoices tab didn't open it | Deep links react to every link change |
| The dashboard comparison said "same days last month" but compared with the previous N days | The label states exactly what is compared |
| Toast messages covered the Save button of dialogs | Clicks pass through toasts |
| "Refresh rates" on the dashboard banner called a helper that didn't exist | Added |
| Icons in Finance empty-state buttons were oversized | Scoped style fix |

## Test results

### Automated tests: `go test ./...` — 50 tests, all passing (22 Nov 2026)

| Package | Tests | What they cover |
|---|---|---|
| finance (new) | 11 | Money parsing/rounding; invoice totals, numbering, draft → sent → partial → paid, PDF, payment idempotency, overpayment and wrong-currency refusal, invoice-payment duplicate warning, delete/restore payment, revisions, cancel rules; transfers with fees across currencies and ledgers, balances, personal/business separation, consolidated totals, frozen rates under new and manual rates, edits keep rates, realised exchange difference; offline entries and later rate fixing; rate providers with fallback and cache; recurring month-end handling and no duplicates; budgets; all 11 reports × 3 ledgers × CSV/XLSX/PDF; dashboard KPIs; search; backup → change → restore, damaged-backup detection, interrupted-backup cleanup, finance-only export; PIN lock; settings validation |
| store (new tests) | 2 | Upgrade from a real 1.0.0 database (data kept, pre-upgrade copy, idempotent); failed migration leaves the database unchanged |
| api (new test) | 1 | Finance endpoints, 409 duplicate confirmation, 400 validation, PDF and export downloads, Ctrl+K finance hits, PIN lock returns 423 and hides search results, original endpoints still respond |
| updater (new) | 5 | Successful update with Jarvis open (data kept, docs replaced, other files untouched, backup, journal, relaunch, idempotent re-run); failed validation rolls back files and database; downgrade / too-old / missing install / `--target`; Jarvis won't close → nothing changes; damaged package → nothing changes; interrupted update repaired on next run |
| original packages | 31 | Unchanged and all passing |

### End-to-end in headless Chrome (Jarvis `--serve`, fake Windows profile, live exchange rates)

Pass 1 (15 steps): live rates → 3 accounts in 2 ledgers → personal and business expenses → duplicate refused until confirmed → invoice with 2 lines, line discount and 5% VAT (live total 863.10) → mark sent → partial payment 400 → PDF download → final payment into a BDT account (cross-currency) → paid → USD→BDT transfer with fee, balances reconcile (842.01 USD / 114,000 BDT) → business, personal and consolidated dashboards → transaction Excel export → all 11 reports, P&L to Excel/PDF/CSV → business profile → verified backup → PIN set, lock, wrong PIN refused, unlock → Ctrl+K opens the invoice. **No JavaScript errors** (the only logged 400 is the deliberate wrong PIN).

Pass 2 (5 steps): bill with partial payment → recurring reminder recorded and budget warning → issued invoice revised (reason required, history kept) → transfer deleted as a unit (2 legs + fee) and restored → restore from backup with typed confirmation.

Regression: every original page opened in the same browser session — no JavaScript errors.

Generated files were checked: invoice PDFs rendered to images (logo, ৳, PAID/DRAFT stamps, page numbers), Excel files opened with openpyxl (real numbers and formats), CSV with BOM for Excel.

### Real upgrade on Linux (actual binaries)

1.0.0 built from the original source → user data created (launcher item, settings) → `jarvis-update --target … --yes` → result: 1.1.0 installed, schema v2, launcher item and settings intact, pre-upgrade database copy and program backup present, Finance working, one-time "updated" notice shown. The old 1.0.0 program still opens the upgraded database.

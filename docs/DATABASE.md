# Jarvis database

Jarvis keeps everything it knows in a single SQLite database, `%LOCALAPPDATA%\Jarvis\jarvis.db`. The schema lives in `internal/store/migrations.go`. All access goes through `internal/store`.

## Engine and settings

| Item | Value |
|---|---|
| Driver | `github.com/ncruces/go-sqlite3` (SQLite compiled to WebAssembly, so no C compiler or DLL is needed) |
| Journal mode | WAL (`jarvis.db-wal` and `jarvis.db-shm` sit beside the database) |
| Pragmas | `busy_timeout=8000`, `foreign_keys=ON`, `synchronous=NORMAL` |
| Connections | 1 (writes are serialised; `DB.Tx` also holds a mutex) |
| Timestamps | UTC text, `2006-01-02T15:04:05.000Z` (sortable as strings) |
| JSON columns | `settings.value`, `operations.details`, `organizer_rules.conditions`, `plugin_scans.locations/hosts`, `backups.sources` |

## Migrations

- Each migration is a SQL string in the `migrations` array. Migration *n* is element *n−1*.
- Applied versions are recorded in `schema_migrations(version, applied_at)`.
- On start-up, each migration newer than the recorded version runs inside its own transaction, together with its `schema_migrations` row. A failed migration therefore leaves the database unchanged.
- **Rule:** never edit a released migration. Append a new one instead (`ALTER TABLE … ADD COLUMN …`, new tables, new indexes) so existing databases upgrade without data loss.
- The current schema version is **6** (2: Finance; 3–4: fees, transfers and rates; 5: Work; 6: sharing, Library and breaks). It is shown under **Settings › Database**.
- **Copy before every upgrade (1.1.0+).** When an existing database is about to move to a newer version, a consistent copy is saved first as `DatabaseBackups\pre-upgrade-v<from>-to-v<to>-<time>.db`. If the copy can't be made, the upgrade doesn't start.
- **A failed upgrade is never treated as damage.** A migration failure (`store.ErrMigration`) stops Jarvis with an explanation. The healthy database is left in place, not set aside or replaced with a snapshot.
- `Jarvis.exe --update-check [--data DIR]` opens the database (which applies migrations), runs the integrity check and prints the result as JSON. The updater uses it to validate an update.

## Safety and recovery

- **Integrity check on every start.** If `PRAGMA integrity_check` fails or the file won't open, Jarvis moves the damaged files aside as `jarvis.db.damaged-YYYYMMDD-HHMMSS`. It then restores the newest healthy snapshot from `DatabaseBackups\`, and tells you in a notice. The damaged copy is never deleted.
- **Internal snapshots.** `DatabaseBackups\jarvis-YYYYMMDD-HHMMSS.db` is written once a day using `VACUUM INTO`, which gives a consistent copy while the app runs. The newest 7 are kept.
- **User backups.** **Backup & Restore › Back up Jarvis** writes a `VACUUM INTO` copy plus `settings.json` and a SHA-256 manifest to the folder you choose (default `Documents\Jarvis Backups`). Automatic app backups run every 7 days by default, keeping 8.
- **Write-ahead operation journal.** Every file operation is written to `operations` and `operation_items` *before* any file is touched (see below). After a crash, `RecoverInterrupted()` marks leftover `running` operations as `interrupted`. Items already done stay undoable.

## Tables

### settings
Key–value store with JSON values.

| Column | Type | Notes |
|---|---|---|
| key | TEXT PK | `app.settings` holds the full settings object; `cleanup.lastSummary` holds the last cleanup scan summary |
| value | TEXT | JSON |
| updated_at | TEXT | |

### operations
One row per journaled job (organise, rename, cleanup, quarantine, restore, undo…).

| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| kind | TEXT | `organize`, `rename`, `cleanup`, `undo` |
| title | TEXT | Shown in History |
| status | TEXT | `running`, `completed`, `partial`, `failed`, `interrupted`, `undone`, `partially_undone` |
| created_at / finished_at | TEXT | |
| total, succeeded, failed, skipped | INTEGER | Item counters |
| bytes | INTEGER | Bytes moved |
| undoable | INTEGER (0/1) | |
| undone_at | TEXT | Set when undone |
| undo_of | INTEGER | For undo operations: the operation they reversed |
| source | TEXT | `manual` or `scheduled` |
| details | TEXT (JSON) | Mode, folder, options |

Index: `ix_operations_kind(kind, id)`. Finished operations older than `historyRetainDays` (default 365) are purged.

### operation_items
Individual actions inside an operation, in execution order.

| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| operation_id | INTEGER FK → operations (cascade delete) | |
| seq | INTEGER | Order. Undo runs in reverse |
| action | TEXT | `move`, `rename`, `recycle`, `quarantine`, `rmdir` |
| src / dst | TEXT | Full paths. `dst` is updated to the real final name |
| size | INTEGER | |
| status | TEXT | `planned`, `done`, `failed`, `skipped`, `undone`, `undo_failed`, `undo_skipped` |
| error | TEXT | Plain-English reason |
| updated_at | TEXT | |

Index: `ix_items_op(operation_id, seq)`.

### organizer_rules
| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| name | TEXT | |
| enabled | INTEGER | |
| priority | INTEGER | Lower runs first (default 100) |
| conditions | TEXT (JSON) | `extensions`, `categories`, `nameContains`, `nameRegex`, `olderThanDays`, `largerThanMB`, `smallerThanMB` |
| destination | TEXT | Folder template, e.g. `{Documents}\Invoices\{year}` |
| created_at / updated_at | TEXT | |

### organizer_schedules
| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| folder | TEXT | Must be a personal (Level 3) folder |
| interval_minutes | INTEGER | Default 1440 |
| enabled | INTEGER | |
| last_run_at, last_operation_id, last_result | | |
| created_at | TEXT | |

### apps
Every installed app Jarvis has seen (registry uninstall keys and Microsoft Store packages).

| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| app_key | TEXT UNIQUE | Stable identity (registry hive + key, or Store package family) |
| name, version, publisher | TEXT | |
| install_location, install_date, uninstall_string, display_icon | TEXT | From the registry |
| estimated_size_kb | INTEGER | |
| source | TEXT | `HKLM`, `HKLM (32-bit)`, `HKCU` or `Microsoft Store` |
| first_seen / last_seen | TEXT | |
| status | TEXT | `installed` or `removed` |
| removed_detected_at | TEXT | |
| baseline | INTEGER | 1 if present at the first scan |

### app_events
Install/uninstall/version-change history with evidence.

| Column | Type | Notes |
|---|---|---|
| id | INTEGER PK | |
| app_id | INTEGER FK → apps (set null) | |
| app_name | TEXT | Kept even if the app row goes |
| event | TEXT | `installed`, `uninstalled`, `version_changed`, `reappeared` |
| occurred_at | TEXT | When it happened, if known (e.g. MSI event time) |
| detected_at | TEXT | When Jarvis noticed |
| confidence | TEXT | `confirmed` (observed between scans or read from the Windows Installer log) |
| evidence | TEXT | Why Jarvis believes it |
| old_value / new_value | TEXT | Versions |
| source / source_ref | TEXT | `Installed apps list`, or `Windows Installer log` + event record ID |

Indexes: unique `ux_app_events_ref(source, source_ref)` (stops duplicate event-log imports), `ix_app_events_time(detected_at)`.

### inventory_snapshots
One row per inventory scan: `taken_at`, `app_count`, `added`, `removed`, `changed`, `baseline`.

### plugin_locations
User-added plug-in folders: `path` (unique), `host`, `enabled`, `created_at`.

### plugin_scans
`started_at`, `finished_at`, `locations` (JSON), `total`, `duplicates`, `hosts` (JSON). The newest 20 scans are kept.

### plugins
One row per plug-in found in a scan.

| Column | Type | Notes |
|---|---|---|
| scan_id | INTEGER FK → plugin_scans (cascade) | |
| name, host, kind, format, version, vendor | TEXT | `kind` comes from the folder or file type (e.g. `extension` for CEP/UXP panels); `format` e.g. `VST3`, `OFX`, `CEP` |
| path, location | TEXT | |
| size | INTEGER | |
| modified_at | TEXT | |
| status | TEXT | `detected` or `unreadable` |
| dup_group | TEXT | Same plug-in in more than one place |
| built_in | INTEGER | Shipped by the host app's vendor |

### storage_history
Drive usage over time (one snapshot per drive every 24 hours by default): `taken_at`, `drive`, `label`, `total`, `free`. Index `ix_storage_history(drive, taken_at)`.

### transfer_sessions
| Column | Notes |
|---|---|
| id TEXT PK | Random session ID |
| created_at, expires_at, ended_at | |
| client_ip, user_agent | The paired phone |
| status | `waiting`, `active`, `ended` |
| end_reason | Plain-English reason, e.g. "The session expired after a period of inactivity" |

### transfers
One row per file sent or received: `session_id`, `direction` (`to_pc` or `to_phone`), `kind` (`file` or `recording`), `file_name`, `rel_path`, `size`, `sha256`, `status` (`done`, `interrupted`, `partial (resumed download)`), `error`, `dest_path`, `started_at`, `finished_at`, `client_ip`. Index `ix_transfers_time(started_at)`.

### recordings
Voice recordings received from the phone: `transfer_id`, `file_name`, `path`, `format` (`wav`, `webm`, `m4a`…), `size`, `duration_ms`, `sample_rate`, `source`, `created_at`, `converted_path` (set after Convert to WAV).

### launcher_items
`kind` (`app`, `folder`, `file`, `project`, `url`), `name`, `target`, `args`, `open_with`, `group_name`, `pinned`, `sort_order`, `launch_count`, `last_launched_at`, `created_at`.

### backups
`created_at`, `kind` (`app` or `files`), `path`, `size`, `file_count`, `status` (`created`, `verified`, `verify failed`), `verified_at`, `verify_result`, `sources` (JSON), `notes` (`Automatic` for automatic app backups).

### Finance tables (migration 2)

All amounts are integers in minor units (paisa/cents). Rates are decimal strings. Dates are `YYYY-MM-DD`.

| Table | Contents |
|---|---|
| `fin_accounts` | Wallets and accounts: `env` (personal/business), name (unique per ledger), type, `currency`, opening balance and date, the rates at creation, `archived` |
| `fin_categories` | Income/expense categories per ledger (`builtin` = seeded defaults) |
| `fin_contacts` | Customers and vendors |
| `fin_transactions` | The ledger. `kind` income/expense/transfer, `flow` in/out, `amount_minor` + `currency` (original), `account_amount_minor` (in the account's currency), **frozen rates** `fx_usd_bdt`/`fx_usd_aud` + `fx_source`/`fx_as_of`, **frozen conversions** `amt_bdt`/`amt_usd`/`amt_aud`, links to category, contact, invoice, bill, recurring item, transfer, `client_ref` (unique idempotency key), `deleted_at` (Trash) |
| `fin_transfers` | Transfer header (amounts sent/received, rate, fee); legs and fee are rows in `fin_transactions` |
| `fin_invoices`, `fin_invoice_lines` | Invoices (status draft/sent/cancelled; paid/overdue are derived from payments and dates), totals, rates at issue, revision number |
| `fin_invoice_revisions` | JSON copy of an issued invoice before each change, with the reason |
| `fin_bills` | Payables; payments are expense rows with `bill_id` |
| `fin_recurring`, `fin_recurring_occ` | Recurring items and the dates handled (`UNIQUE(recurring_id, due_date)` guarantees each date is recorded at most once) |
| `fin_budgets` | Monthly or custom-period limits per category |
| `fin_rates` | Downloaded exchange rates (history) |
| `fin_attachments` | Receipts/PDFs (files in `Finance\Attachments`) |
| `fin_audit` | Every financial change (action, summary, before/after JSON) |
| `fin_counters` | Invoice number sequence (numbers are never reused) |
| `fin_backups` | Finance backup records |

Finance settings are stored in `settings` under the key `finance.settings`. The PIN is stored only as a PBKDF2-SHA256 hash.

### protected_paths
Your custom Safety Guard rules: `path` (unique), `level` (1–3; custom rules can only make a path *stricter*), `note`, `created_at`.

### scan_exclusions
Folders that scanners skip entirely: `path` (unique), `note`, `created_at`.

## Files beside the database

| Path under `%LOCALAPPDATA%\Jarvis` | Purpose |
|---|---|
| `jarvis.db`, `-wal`, `-shm` | The database |
| `DatabaseBackups\` | Daily internal snapshots (7 kept) |
| `Quarantine\op-000123\` | Quarantined files, by operation |
| `Certificates\` | Wireless Transfer CA and server certificate (the CA key never leaves this folder and is excluded from backups) |
| `Logs\jarvis-YYYY-MM-DD.log` | Logs (14 days kept) |
| `WebView2\` | WebView2 browser profile |
| `Temp\` | Scratch space |
| `DatabaseBackups\pre-upgrade-*.db` | Copy made before each schema upgrade (not pruned automatically) |
| `Finance\Attachments\` | Finance receipts and documents |
| `Updates\` | Update journal, `last-update.json` and copies of replaced program files and the database (last 3 updates kept) |

Uninstalling Jarvis leaves this folder untouched, so reinstalling or upgrading keeps all your data.

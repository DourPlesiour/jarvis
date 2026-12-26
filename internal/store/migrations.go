package store

// migrations are applied in order; never edit a released migration — append a
// new one instead so existing databases upgrade without data loss.
var migrations = []string{
	// 1 — initial schema
	`
CREATE TABLE settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE operations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	status TEXT NOT NULL,
	created_at TEXT NOT NULL,
	finished_at TEXT,
	total INTEGER NOT NULL DEFAULT 0,
	succeeded INTEGER NOT NULL DEFAULT 0,
	failed INTEGER NOT NULL DEFAULT 0,
	skipped INTEGER NOT NULL DEFAULT 0,
	bytes INTEGER NOT NULL DEFAULT 0,
	undoable INTEGER NOT NULL DEFAULT 0,
	undone_at TEXT,
	undo_of INTEGER,
	source TEXT NOT NULL DEFAULT 'manual',
	details TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX ix_operations_kind ON operations(kind, id);

CREATE TABLE operation_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	operation_id INTEGER NOT NULL REFERENCES operations(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL,
	action TEXT NOT NULL,
	src TEXT NOT NULL,
	dst TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
CREATE INDEX ix_items_op ON operation_items(operation_id, seq);

CREATE TABLE organizer_rules (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	priority INTEGER NOT NULL DEFAULT 100,
	conditions TEXT NOT NULL DEFAULT '{}',
	destination TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE organizer_schedules (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	folder TEXT NOT NULL,
	interval_minutes INTEGER NOT NULL DEFAULT 1440,
	enabled INTEGER NOT NULL DEFAULT 1,
	last_run_at TEXT,
	last_operation_id INTEGER,
	last_result TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE apps (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	app_key TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	version TEXT NOT NULL DEFAULT '',
	publisher TEXT NOT NULL DEFAULT '',
	install_location TEXT NOT NULL DEFAULT '',
	install_date TEXT NOT NULL DEFAULT '',
	uninstall_string TEXT NOT NULL DEFAULT '',
	display_icon TEXT NOT NULL DEFAULT '',
	estimated_size_kb INTEGER NOT NULL DEFAULT 0,
	source TEXT NOT NULL DEFAULT '',
	first_seen TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'installed',
	removed_detected_at TEXT,
	baseline INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE app_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	app_id INTEGER REFERENCES apps(id) ON DELETE SET NULL,
	app_name TEXT NOT NULL,
	event TEXT NOT NULL,
	occurred_at TEXT NOT NULL DEFAULT '',
	detected_at TEXT NOT NULL,
	confidence TEXT NOT NULL,
	evidence TEXT NOT NULL DEFAULT '',
	old_value TEXT NOT NULL DEFAULT '',
	new_value TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT '',
	source_ref TEXT
);
CREATE UNIQUE INDEX ux_app_events_ref ON app_events(source, source_ref) WHERE source_ref IS NOT NULL;
CREATE INDEX ix_app_events_time ON app_events(detected_at);

CREATE TABLE inventory_snapshots (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	taken_at TEXT NOT NULL,
	app_count INTEGER NOT NULL,
	added INTEGER NOT NULL,
	removed INTEGER NOT NULL,
	changed INTEGER NOT NULL,
	baseline INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE plugin_locations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	path TEXT NOT NULL UNIQUE,
	host TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL
);

CREATE TABLE plugin_scans (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	started_at TEXT NOT NULL,
	finished_at TEXT,
	locations TEXT NOT NULL DEFAULT '[]',
	total INTEGER NOT NULL DEFAULT 0,
	duplicates INTEGER NOT NULL DEFAULT 0,
	hosts TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE plugins (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	scan_id INTEGER NOT NULL REFERENCES plugin_scans(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	host TEXT NOT NULL,
	kind TEXT NOT NULL,
	format TEXT NOT NULL DEFAULT '',
	version TEXT NOT NULL DEFAULT '',
	vendor TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL,
	location TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL DEFAULT 0,
	modified_at TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'detected',
	dup_group TEXT NOT NULL DEFAULT '',
	built_in INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX ix_plugins_scan ON plugins(scan_id);

CREATE TABLE storage_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	taken_at TEXT NOT NULL,
	drive TEXT NOT NULL,
	label TEXT NOT NULL DEFAULT '',
	total INTEGER NOT NULL,
	free INTEGER NOT NULL
);
CREATE INDEX ix_storage_history ON storage_history(drive, taken_at);

CREATE TABLE transfer_sessions (
	id TEXT PRIMARY KEY,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	ended_at TEXT,
	client_ip TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	end_reason TEXT NOT NULL DEFAULT ''
);

CREATE TABLE transfers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL,
	direction TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'file',
	file_name TEXT NOT NULL,
	rel_path TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL DEFAULT 0,
	sha256 TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	dest_path TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	finished_at TEXT,
	client_ip TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ix_transfers_time ON transfers(started_at);

CREATE TABLE recordings (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	transfer_id INTEGER,
	file_name TEXT NOT NULL,
	path TEXT NOT NULL,
	format TEXT NOT NULL,
	size INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	sample_rate INTEGER NOT NULL DEFAULT 0,
	source TEXT NOT NULL DEFAULT 'browser',
	created_at TEXT NOT NULL,
	converted_path TEXT NOT NULL DEFAULT ''
);

CREATE TABLE launcher_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL,
	name TEXT NOT NULL,
	target TEXT NOT NULL,
	args TEXT NOT NULL DEFAULT '',
	open_with TEXT NOT NULL DEFAULT '',
	group_name TEXT NOT NULL DEFAULT '',
	pinned INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 0,
	launch_count INTEGER NOT NULL DEFAULT 0,
	last_launched_at TEXT,
	created_at TEXT NOT NULL
);

CREATE TABLE backups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at TEXT NOT NULL,
	kind TEXT NOT NULL,
	path TEXT NOT NULL,
	size INTEGER NOT NULL DEFAULT 0,
	file_count INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	verified_at TEXT,
	verify_result TEXT NOT NULL DEFAULT '',
	sources TEXT NOT NULL DEFAULT '[]',
	notes TEXT NOT NULL DEFAULT ''
);

CREATE TABLE protected_paths (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	path TEXT NOT NULL UNIQUE,
	level INTEGER NOT NULL,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE scan_exclusions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	path TEXT NOT NULL UNIQUE,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
`,
	// 2 — Finance & Accounting module (1.1.0). New tables only; nothing existing changes.
	`
CREATE TABLE fin_accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	env TEXT NOT NULL CHECK(env IN ('personal','business')),
	name TEXT NOT NULL,
	type TEXT NOT NULL DEFAULT 'bank',
	currency TEXT NOT NULL CHECK(currency IN ('BDT','USD','AUD')),
	opening_minor INTEGER NOT NULL DEFAULT 0,
	opening_date TEXT NOT NULL,
	fx_usd_bdt TEXT NOT NULL DEFAULT '',
	fx_usd_aud TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	archived INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_fin_accounts_name ON fin_accounts(env, name COLLATE NOCASE);

CREATE TABLE fin_categories (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	env TEXT NOT NULL CHECK(env IN ('personal','business')),
	kind TEXT NOT NULL CHECK(kind IN ('income','expense')),
	name TEXT NOT NULL,
	builtin INTEGER NOT NULL DEFAULT 0,
	archived INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_fin_categories ON fin_categories(env, kind, name COLLATE NOCASE);

CREATE TABLE fin_contacts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	env TEXT NOT NULL CHECK(env IN ('personal','business')),
	kind TEXT NOT NULL CHECK(kind IN ('customer','vendor')),
	name TEXT NOT NULL,
	company TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	phone TEXT NOT NULL DEFAULT '',
	address TEXT NOT NULL DEFAULT '',
	currency TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	archived INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX ix_fin_contacts ON fin_contacts(env, kind, name);

CREATE TABLE fin_invoices (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	number TEXT NOT NULL,
	status TEXT NOT NULL CHECK(status IN ('draft','sent','cancelled')),
	customer_id INTEGER REFERENCES fin_contacts(id) ON DELETE SET NULL,
	customer_name TEXT NOT NULL,
	customer_company TEXT NOT NULL DEFAULT '',
	customer_address TEXT NOT NULL DEFAULT '',
	customer_email TEXT NOT NULL DEFAULT '',
	customer_phone TEXT NOT NULL DEFAULT '',
	business_name TEXT NOT NULL DEFAULT '',
	business_details TEXT NOT NULL DEFAULT '',
	issue_date TEXT NOT NULL,
	due_date TEXT NOT NULL,
	currency TEXT NOT NULL CHECK(currency IN ('BDT','USD','AUD')),
	discount_type TEXT NOT NULL DEFAULT 'none',
	discount_value INTEGER NOT NULL DEFAULT 0,
	tax_label TEXT NOT NULL DEFAULT '',
	tax_rate_bp INTEGER NOT NULL DEFAULT 0,
	notes TEXT NOT NULL DEFAULT '',
	terms TEXT NOT NULL DEFAULT '',
	payment_instructions TEXT NOT NULL DEFAULT '',
	subtotal_minor INTEGER NOT NULL DEFAULT 0,
	line_discount_minor INTEGER NOT NULL DEFAULT 0,
	discount_minor INTEGER NOT NULL DEFAULT 0,
	tax_minor INTEGER NOT NULL DEFAULT 0,
	total_minor INTEGER NOT NULL DEFAULT 0,
	deposit_account_id INTEGER REFERENCES fin_accounts(id) ON DELETE SET NULL,
	income_category_id INTEGER REFERENCES fin_categories(id) ON DELETE SET NULL,
	fx_usd_bdt TEXT NOT NULL DEFAULT '',
	fx_usd_aud TEXT NOT NULL DEFAULT '',
	fx_source TEXT NOT NULL DEFAULT '',
	revision INTEGER NOT NULL DEFAULT 0,
	sent_at TEXT,
	cancelled_at TEXT,
	cancel_reason TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_fin_invoices_number ON fin_invoices(number COLLATE NOCASE);
CREATE INDEX ix_fin_invoices_customer ON fin_invoices(customer_id);
CREATE INDEX ix_fin_invoices_due ON fin_invoices(status, due_date);

CREATE TABLE fin_invoice_lines (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	invoice_id INTEGER NOT NULL REFERENCES fin_invoices(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL,
	description TEXT NOT NULL,
	qty_milli INTEGER NOT NULL,
	unit_minor INTEGER NOT NULL,
	discount_bp INTEGER NOT NULL DEFAULT 0,
	total_minor INTEGER NOT NULL
);
CREATE INDEX ix_fin_invoice_lines ON fin_invoice_lines(invoice_id, seq);

CREATE TABLE fin_invoice_revisions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	invoice_id INTEGER NOT NULL REFERENCES fin_invoices(id) ON DELETE CASCADE,
	revision INTEGER NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	snapshot TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE fin_bills (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	env TEXT NOT NULL CHECK(env IN ('personal','business')),
	vendor_id INTEGER REFERENCES fin_contacts(id) ON DELETE SET NULL,
	vendor_name TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	reference TEXT NOT NULL DEFAULT '',
	category_id INTEGER REFERENCES fin_categories(id) ON DELETE SET NULL,
	issue_date TEXT NOT NULL,
	due_date TEXT NOT NULL,
	amount_minor INTEGER NOT NULL,
	currency TEXT NOT NULL CHECK(currency IN ('BDT','USD','AUD')),
	fx_usd_bdt TEXT NOT NULL DEFAULT '',
	fx_usd_aud TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'open' CHECK(status IN ('open','cancelled')),
	deleted_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX ix_fin_bills ON fin_bills(env, status, due_date);

CREATE TABLE fin_transfers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	date TEXT NOT NULL,
	from_account_id INTEGER NOT NULL REFERENCES fin_accounts(id),
	to_account_id INTEGER NOT NULL REFERENCES fin_accounts(id),
	from_minor INTEGER NOT NULL,
	to_minor INTEGER NOT NULL,
	rate TEXT NOT NULL DEFAULT '',
	fee_minor INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	client_ref TEXT,
	deleted_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_fin_transfers_ref ON fin_transfers(client_ref) WHERE client_ref IS NOT NULL;

CREATE TABLE fin_recurring (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	env TEXT NOT NULL CHECK(env IN ('personal','business')),
	kind TEXT NOT NULL CHECK(kind IN ('income','expense')),
	title TEXT NOT NULL,
	amount_minor INTEGER NOT NULL,
	currency TEXT NOT NULL CHECK(currency IN ('BDT','USD','AUD')),
	account_id INTEGER REFERENCES fin_accounts(id) ON DELETE SET NULL,
	category_id INTEGER REFERENCES fin_categories(id) ON DELETE SET NULL,
	contact_id INTEGER REFERENCES fin_contacts(id) ON DELETE SET NULL,
	payment_method TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	freq TEXT NOT NULL CHECK(freq IN ('daily','weekly','monthly','yearly','custom')),
	every INTEGER NOT NULL DEFAULT 1,
	start_date TEXT NOT NULL,
	end_date TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'remind' CHECK(mode IN ('remind','auto')),
	active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE fin_recurring_occ (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	recurring_id INTEGER NOT NULL REFERENCES fin_recurring(id) ON DELETE CASCADE,
	due_date TEXT NOT NULL,
	status TEXT NOT NULL CHECK(status IN ('posted','skipped')),
	transaction_id INTEGER,
	created_at TEXT NOT NULL,
	UNIQUE(recurring_id, due_date)
);

CREATE TABLE fin_transactions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	env TEXT NOT NULL CHECK(env IN ('personal','business')),
	kind TEXT NOT NULL CHECK(kind IN ('income','expense','transfer')),
	flow TEXT NOT NULL CHECK(flow IN ('in','out')),
	title TEXT NOT NULL,
	date TEXT NOT NULL,
	account_id INTEGER NOT NULL REFERENCES fin_accounts(id),
	amount_minor INTEGER NOT NULL CHECK(amount_minor > 0),
	currency TEXT NOT NULL CHECK(currency IN ('BDT','USD','AUD')),
	account_amount_minor INTEGER NOT NULL CHECK(account_amount_minor > 0),
	fx_usd_bdt TEXT NOT NULL DEFAULT '',
	fx_usd_aud TEXT NOT NULL DEFAULT '',
	fx_source TEXT NOT NULL DEFAULT '',
	fx_as_of TEXT NOT NULL DEFAULT '',
	amt_bdt INTEGER,
	amt_usd INTEGER,
	amt_aud INTEGER,
	report_currency TEXT NOT NULL DEFAULT '',
	category_id INTEGER REFERENCES fin_categories(id) ON DELETE SET NULL,
	contact_id INTEGER REFERENCES fin_contacts(id) ON DELETE SET NULL,
	invoice_id INTEGER REFERENCES fin_invoices(id),
	bill_id INTEGER REFERENCES fin_bills(id),
	recurring_id INTEGER REFERENCES fin_recurring(id) ON DELETE SET NULL,
	transfer_id INTEGER REFERENCES fin_transfers(id),
	payment_method TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	project TEXT NOT NULL DEFAULT '',
	client_ref TEXT,
	deleted_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX ix_fin_tx_env_date ON fin_transactions(env, date);
CREATE INDEX ix_fin_tx_account ON fin_transactions(account_id, date);
CREATE INDEX ix_fin_tx_category ON fin_transactions(category_id);
CREATE INDEX ix_fin_tx_contact ON fin_transactions(contact_id);
CREATE INDEX ix_fin_tx_invoice ON fin_transactions(invoice_id) WHERE invoice_id IS NOT NULL;
CREATE INDEX ix_fin_tx_bill ON fin_transactions(bill_id) WHERE bill_id IS NOT NULL;
CREATE INDEX ix_fin_tx_transfer ON fin_transactions(transfer_id) WHERE transfer_id IS NOT NULL;
CREATE UNIQUE INDEX ux_fin_tx_ref ON fin_transactions(client_ref) WHERE client_ref IS NOT NULL;

CREATE TABLE fin_budgets (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	env TEXT NOT NULL CHECK(env IN ('personal','business')),
	name TEXT NOT NULL DEFAULT '',
	category_id INTEGER REFERENCES fin_categories(id) ON DELETE CASCADE,
	period TEXT NOT NULL CHECK(period IN ('monthly','custom')),
	start_date TEXT NOT NULL DEFAULT '',
	end_date TEXT NOT NULL DEFAULT '',
	amount_minor INTEGER NOT NULL CHECK(amount_minor > 0),
	currency TEXT NOT NULL CHECK(currency IN ('BDT','USD','AUD')),
	warn_pct INTEGER NOT NULL DEFAULT 80,
	active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE fin_rates (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fetched_at TEXT NOT NULL,
	source TEXT NOT NULL,
	usd_bdt TEXT NOT NULL,
	usd_aud TEXT NOT NULL,
	provider_time TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ix_fin_rates ON fin_rates(fetched_at);

CREATE TABLE fin_attachments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	owner_type TEXT NOT NULL CHECK(owner_type IN ('transaction','bill','invoice')),
	owner_id INTEGER NOT NULL,
	file_name TEXT NOT NULL,
	stored_name TEXT NOT NULL,
	mime TEXT NOT NULL,
	size INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	deleted_at TEXT,
	created_at TEXT NOT NULL
);
CREATE INDEX ix_fin_attachments ON fin_attachments(owner_type, owner_id);

CREATE TABLE fin_audit (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	action TEXT NOT NULL,
	entity TEXT NOT NULL,
	entity_id INTEGER NOT NULL DEFAULT 0,
	summary TEXT NOT NULL,
	before TEXT NOT NULL DEFAULT '',
	after TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ix_fin_audit ON fin_audit(entity, entity_id);

CREATE TABLE fin_counters (
	name TEXT PRIMARY KEY,
	value INTEGER NOT NULL
);

CREATE TABLE fin_backups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at TEXT NOT NULL,
	path TEXT NOT NULL,
	size INTEGER NOT NULL DEFAULT 0,
	auto INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	verified_at TEXT,
	verify_result TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '{}'
);
`,

	// 3 — how a transfer was made (Payoneer withdrawal, P2P exchange, …)
	`
ALTER TABLE fin_transfers ADD COLUMN method TEXT NOT NULL DEFAULT '';
ALTER TABLE fin_transfers ADD COLUMN platform TEXT NOT NULL DEFAULT '';
`,

	// 4 — card and gateway fees on invoices (fixed part, who keeps it, gross-up)
	`
ALTER TABLE fin_invoices ADD COLUMN tax_fixed_minor INTEGER NOT NULL DEFAULT 0;
ALTER TABLE fin_invoices ADD COLUMN tax_mode TEXT NOT NULL DEFAULT 'collect';
ALTER TABLE fin_invoices ADD COLUMN tax_grossup INTEGER NOT NULL DEFAULT 0;
`,

	// 5 — Work (projects, tasks, time) and the log of internet requests.
	// Links to finance records are plain ids: finance restore replaces those
	// tables, and a cascade there must never touch recorded time.
	`
CREATE TABLE work_projects (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	client_id INTEGER NOT NULL DEFAULT 0,
	client_name TEXT NOT NULL DEFAULT '',
	rate_minor INTEGER NOT NULL DEFAULT 0 CHECK(rate_minor >= 0),
	currency TEXT NOT NULL DEFAULT 'USD' CHECK(currency IN ('BDT','USD','AUD')),
	archived INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_work_projects_name ON work_projects(name COLLATE NOCASE);

CREATE TABLE work_tasks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	project_id INTEGER REFERENCES work_projects(id) ON DELETE SET NULL,
	due_date TEXT NOT NULL DEFAULT '',
	priority INTEGER NOT NULL DEFAULT 0,
	done_at TEXT,
	reminded_on TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX ix_work_tasks_open ON work_tasks(done_at, due_date);

CREATE TABLE work_time (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES work_projects(id) ON DELETE CASCADE,
	task_id INTEGER REFERENCES work_tasks(id) ON DELETE SET NULL,
	note TEXT NOT NULL DEFAULT '',
	day TEXT NOT NULL,
	started_at TEXT NOT NULL,
	ended_at TEXT,
	seconds INTEGER NOT NULL DEFAULT 0 CHECK(seconds >= 0),
	billable INTEGER NOT NULL DEFAULT 1,
	invoice_id INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX ix_work_time_project ON work_time(project_id, day);
CREATE UNIQUE INDEX ux_work_time_running ON work_time((ended_at IS NULL)) WHERE ended_at IS NULL;

CREATE TABLE net_log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	host TEXT NOT NULL,
	purpose TEXT NOT NULL,
	sent TEXT NOT NULL DEFAULT '',
	result TEXT NOT NULL DEFAULT ''
);
`,

	// 6 — entries shared between Personal and Business, the Library and breaks.
	// split_id is the same on every part of a split entry (0 = not split).
	`
ALTER TABLE fin_transactions ADD COLUMN split_id INTEGER NOT NULL DEFAULT 0;
CREATE INDEX ix_fin_tx_split ON fin_transactions(split_id) WHERE split_id > 0;

CREATE TABLE library_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL DEFAULT 'prompt' CHECK(kind IN ('prompt','skill','snippet','note','link')),
	title TEXT NOT NULL,
	body TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '',
	favourite INTEGER NOT NULL DEFAULT 0,
	uses INTEGER NOT NULL DEFAULT 0,
	last_used_at TEXT,
	deleted_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX ix_library_kind ON library_items(deleted_at, kind);

CREATE TABLE break_log (
	day TEXT NOT NULL,
	kind TEXT NOT NULL,
	taken INTEGER NOT NULL DEFAULT 0,
	skipped INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(day, kind)
);
`,
}

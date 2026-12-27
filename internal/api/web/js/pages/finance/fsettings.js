import { html, os, useState, useEffect, useRef, Card, Btn, Icon, Banner, Table, Toggle, Modal, openModal, confirmBox, useJob, Progress, runJob, toast, toastError, get, post, put, del, reveal, pickFiles, bytes, ago } from '../../core.js';
import { money, amt, fmtDate, CURS, SYM, AccountSelect, AuditList } from './fcore.js';

function PinDialog({ F, mode, close }) {
  const [cur, setCur] = useState('');
  const [pin, setPin] = useState('');
  const [pin2, setPin2] = useState('');
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const go = async () => {
    if (mode !== 'remove' && pin !== pin2) { toastError(new Error('The PINs don\'t match')); return; }
    setBusy(true);
    try {
      if (mode === 'remove') { await post('/api/finance/lock/remove', { pin: cur }); toast('Finance PIN removed', 'ok'); close(true); return; }
      const r = await post('/api/finance/lock/set', { current: cur, pin });
      setCode(r.recoveryCode);
    } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  if (code) return html`<${Modal} title="Save your recovery code" icon="key-round" close=${() => close(true)} footer=${html`<${Btn} kind="primary" onClick=${() => close(true)}>I've saved it</${Btn}>`}>
    <p>Your Finance PIN is set. If you ever forget it, this one-time code lets you set a new PIN:</p>
    <p class="pin" style="font-size:22px;letter-spacing:3px;text-align:center">${code}</p>
    <p class="small muted">Write it down and keep it somewhere safe (not on this PC). It won't be shown again.</p></${Modal}>`;
  return html`<${Modal} title=${mode === 'remove' ? 'Remove Finance PIN' : F.meta.settings.pinSet ? 'Change Finance PIN' : 'Set a Finance PIN'} icon="lock" close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${go}>${mode === 'remove' ? 'Remove PIN' : 'Save PIN'}</${Btn}>`}>
    <div class="col">
      ${F.meta.settings.pinSet && html`<label class="fld">${mode === 'remove' ? 'Current PIN or recovery code' : 'Current PIN'}<input class="inp" type="password" inputmode="numeric" autofocus value=${cur} onInput=${(e) => setCur(e.target.value)} /></label>`}
      ${mode !== 'remove' && html`<label class="fld">New PIN (4–12 digits)<input class="inp" type="password" inputmode="numeric" value=${pin} onInput=${(e) => setPin(e.target.value)} /></label>
        <label class="fld">Repeat new PIN<input class="inp" type="password" inputmode="numeric" value=${pin2} onInput=${(e) => setPin2(e.target.value)} /></label>`}
      <p class="tiny faint">The PIN hides Finance from anyone else using Jarvis on this PC, and locks it after a period of inactivity. It isn't encryption: the data is protected by your Windows account like the rest of Jarvis.</p>
    </div></${Modal}>`;
}

export function LockScreen({ onUnlock }) {
  const [pin, setPin] = useState('');
  const [mode, setMode] = useState('pin');
  const [code, setCode] = useState('');
  const [newPin, setNewPin] = useState('');
  const [recovery, setRecovery] = useState('');
  const [busy, setBusy] = useState(false);
  const inp = useRef(null);
  useEffect(() => { inp.current && inp.current.focus(); }, [mode]);
  const unlock = async () => { setBusy(true); try { await post('/api/finance/lock/unlock', { pin }); onUnlock(); } catch (e) { toastError(e); setPin(''); } finally { setBusy(false); } };
  const reset = async () => { setBusy(true); try { const r = await post('/api/finance/lock/reset', { code, pin: newPin }); setRecovery(r.recoveryCode); } catch (e) { toastError(e); } finally { setBusy(false); } };
  if (recovery) return html`<div class="lockbox card"><${Icon} n="key-round" cls="lg" /><h2>New PIN set</h2><p>Your new recovery code (shown once):</p><p class="pin" style="font-size:20px">${recovery}</p><${Btn} kind="primary" onClick=${onUnlock}>Continue</${Btn}></div>`;
  return html`<div class="lockbox card">
    <${Icon} n="lock" cls="lg" /><h2>Finance is locked</h2>
    ${mode === 'pin' ? html`<p class="muted small">Enter your Finance PIN.</p>
      <input ref=${inp} class="inp pin-in" type="password" inputmode="numeric" value=${pin} onInput=${(e) => setPin(e.target.value)} onKeyDown=${(e) => e.key === 'Enter' && unlock()} />
      <${Btn} kind="primary" busy=${busy} onClick=${unlock}>Unlock</${Btn}><a class="small" onClick=${() => setMode('reset')}>Forgot PIN?</a>`
      : html`<p class="muted small">Enter the recovery code you saved when you set the PIN, and choose a new PIN.</p>
      <input ref=${inp} class="inp" placeholder="XXXX-XXXX-XXXX-XXXX" value=${code} onInput=${(e) => setCode(e.target.value)} />
      <input class="inp" type="password" inputmode="numeric" placeholder="New PIN" value=${newPin} onInput=${(e) => setNewPin(e.target.value)} />
      <${Btn} kind="primary" busy=${busy} onClick=${reset}>Set new PIN</${Btn}><a class="small" onClick=${() => setMode('pin')}>Back</a>`}
  </div>`;
}

function Backups({ F }) {
  const [d, setD] = useState(null);
  const job = useJob();
  const load = () => get('/api/finance/backups').then(setD).catch(toastError);
  useEffect(() => { load(); }, [F.tick]);
  const create = async () => { try { const r = await job.start(post('/api/finance/backups')); toast('Backup created and verified: ' + r.path.split(/[\\/]/).pop(), 'ok', 6000); load(); } catch (e) { toastError(e); load(); } };
  const verify = async (b) => { try { const r = await post(`/api/finance/backups/${b.id}/verify`); toast(r.status === 'verified' ? 'Backup verified ✓' : 'Problem: ' + r.verifyResult, r.status === 'verified' ? 'ok' : 'bad', 7000); load(); } catch (e) { toastError(e); } };
  const restorePath = async (path, made) => {
    const ok = await confirmBox({ title: 'Restore Finance data?', danger: true, confirmText: 'Restore', typed: 'RESTORE',
      body: html`<p>All current Finance data (accounts, transactions, invoices, contacts, budgets…) will be replaced with the backup${made ? ' from ' + new Date(made).toLocaleString('en-GB') : ''}.</p><p class="muted">Jarvis first saves a backup of what you have now, and the replacement happens all-or-nothing. Other Jarvis modules are not affected.</p>` });
    if (!ok) return;
    try { const r = await job.start(post(path.id ? `/api/finance/backups/${path.id}/restore` : '/api/finance/backups/restore-file', { path: path.path, confirm: 'RESTORE' })); toast('Finance data restored. Your previous data was saved first.', 'ok', 8000); F.refresh(); load(); }
    catch (e) { toastError(e); }
  };
  const restoreFile = async () => {
    const [p] = await pickFiles('Choose a Jarvis Finance backup', false, [['Jarvis Finance backup', '*.zip']]);
    if (!p) return;
    try { const m = await post('/api/finance/backups/verify-file', { path: p }); restorePath({ path: p }, m.createdAt); } catch (e) { toastError(e); }
  };
  const remove = async (b) => { if (await confirmBox({ title: 'Delete this backup?', body: b.path, confirmText: os('Move to Recycle Bin'), danger: true })) { await del(`/api/finance/backups/${b.id}?file=1`).catch(toastError); load(); } };
  const exportDb = async () => { try { const r = await post('/api/finance/export-db'); if (r.path) { toast('Exported to ' + r.path, 'ok', 7000); reveal(r.path); } } catch (e) { toastError(e); } };
  return html`<${Card} cls="span2" title="Backup & restore" sub="Finance data and receipts" right=${html`<${Btn} size="sm" icon="folder-open" onClick=${() => reveal(d && d.dir)}>Open folder</${Btn}>`}>
    <${Progress} job=${job.job} />
    <div class="row wrap mb"><${Btn} kind="primary" icon="archive" busy=${job.busy} onClick=${create}>Back up now</${Btn}><${Btn} icon="upload" onClick=${restoreFile}>Restore from a file…</${Btn}><${Btn} icon="download" onClick=${exportDb}>Export Finance database (.db)</${Btn}>
      <span class="grow"></span><span class="small muted">Last automatic backup: ${d && d.lastAuto && !d.lastAuto.startsWith('0001') ? ago(d.lastAuto) : 'none yet'}</span></div>
    <${Table} rows=${(d && d.backups) || []} empty=${html`<p class="muted small">No Finance backups yet. They're also made automatically (see below).</p>`} cols=${[
      { key: 'createdAt', label: 'Made', render: (b) => new Date(b.createdAt).toLocaleString('en-GB') },
      { key: 'auto', label: 'Type', render: (b) => html`<span class="pill">${b.auto ? 'automatic' : 'manual'}</span>` },
      { key: 'summary', label: 'Contents', render: (b) => b.summary && b.summary.counts ? html`<span class="small">${b.summary.counts.transactions} transaction(s) · ${b.summary.counts.invoices} invoice(s) · ${b.summary.counts.attachments} file(s)</span>${b.summary.note ? html`<div class="tiny faint">${b.summary.note}</div>` : ''}` : '' },
      { key: 'size', label: 'Size', cls: 'num', render: (b) => bytes(b.size) },
      { key: 'status', label: 'Check', render: (b) => html`<span class=${'pill ' + (b.status === 'verified' ? 'ok' : 'bad')} title=${b.verifyResult}>${b.exists ? b.status : 'file missing'}</span>` },
      { label: '', cls: 'acts', render: (b) => html`<${Btn} size="sm" kind="ghost" onClick=${() => verify(b)}>Verify</${Btn}><${Btn} size="sm" kind="ghost" disabled=${!b.exists} onClick=${() => restorePath({ id: b.id }, b.createdAt)}>Restore</${Btn}><${Btn} size="sm" kind="ghost" icon="trash-2" onClick=${() => remove(b)} />` },
    ]} />
    <p class="tiny faint mt">Each backup is a ZIP with a finance-only database, your receipts and a SHA-256 checksum for every file. It's written to a temporary name and only appears here once it has been verified, so an interrupted backup can never be mistaken for a good one. Backups live outside the program folder, so updates never touch them. Jarvis's own app backup (Backup & Restore page) also includes the Finance records, but not the receipt files.</p>
  </${Card}>`;
}

function Trash({ F }) {
  const [d, setD] = useState(null);
  const load = () => get('/api/finance/transactions?trash=1&env=all&limit=500').then(setD).catch(toastError);
  useEffect(() => { load(); }, [F.tick]);
  const restore = async (t) => { try { await post(`/api/finance/transactions/${t.id}/restore`); toast('Restored', 'ok'); load(); F.refresh(); } catch (e) { toastError(e); } };
  const purge = async () => {
    if (await confirmBox({ title: 'Empty Finance Trash?', danger: true, typed: 'DELETE', confirmText: 'Delete permanently', body: `${d.total} entr${d.total === 1 ? 'y' : 'ies'} will be deleted for good. They remain in older backups.` })) {
      try { const r = await post('/api/finance/trash/purge', { days: 0, confirm: 'DELETE' }); toast(r.purged + ' deleted permanently', 'ok'); load(); } catch (e) { toastError(e); }
    }
  };
  return html`<${Card} title="Trash" sub="deleted entries can be restored" right=${d && d.total > 0 && html`<${Btn} size="sm" kind="danger" icon="trash-2" onClick=${purge}>Empty Trash</${Btn}>`}>
    ${d && d.rows.length ? html`<ul class="list">${d.rows.map((t) => html`<li><span class="small faint">${fmtDate(t.date)}</span><span class="grow small ellip">${t.title}</span><span class="small">${amt(t.amount, t.currency)}</span><${Btn} size="sm" kind="ghost" icon="archive-restore" onClick=${() => restore(t)}>Restore</${Btn}></li>`)}</ul>`
      : html`<p class="muted small">Trash is empty.</p>`}
  </${Card}>`;
}

function Rates({ F }) {
  const [r, setR] = useState(null);
  const [busy, setBusy] = useState(false);
  const [fix, setFix] = useState({ usdBdt: '', usdAud: '' });
  const load = () => get('/api/finance/rates').then(setR).catch(toastError);
  useEffect(() => { load(); }, [F.tick]);
  const refresh = async () => { setBusy(true); try { await post('/api/finance/rates/refresh'); toast('Exchange rates updated', 'ok', 2500); load(); F.refresh(); } catch (e) { toastError(e); load(); } finally { setBusy(false); } };
  const doFix = async () => { try { const x = await post('/api/finance/rates/fix', fix); toast(x.fixed + ' entries converted', 'ok'); F.refresh(); load(); } catch (e) { toastError(e); } };
  if (!r) return null;
  const c = r.current || {};
  return html`<${Card} title="Exchange rates" right=${html`<${Btn} size="sm" icon="refresh-cw" busy=${busy} onClick=${refresh}>Refresh now</${Btn}>`}>
    ${c.usdBdt ? html`<div class="grid g3 mb">${[['USD', 'BDT'], ['USD', 'AUD'], ['AUD', 'BDT']].map(([a, b]) => html`<div class="card stat"><span class="k">1 ${a} =</span><span class="v">${parseFloat(r.cross[a + b]).toLocaleString('en-US', { maximumFractionDigits: 4 })} ${b}</span></div>`)}</div>
      <p class="small">Source: <span class=${'pill ' + (c.source === 'live' ? 'ok' : c.source === 'manual' ? 'info' : 'warn')}>${c.source}</span> ${c.asOf ? 'from ' + new Date(c.asOf).toLocaleString('en-GB') : ''}</p>` : html`<${Banner} kind="warn">No exchange rates yet. Refresh when online, or enter manual rates below.</${Banner}>`}
    ${r.lastAttempt && !r.lastAttempt.ok && html`<p class="small warn">Last automatic refresh failed ${ago(r.lastAttempt.at)}: ${r.lastAttempt.error}. Jarvis keeps using the saved rates.</p>`}
    <p class="tiny faint">Rates refresh automatically every ${r.autoRefreshHours} hours when online (open.er-api.com, with a second free provider as backup). New entries freeze the rate of the moment they're recorded; changing rates never alters past entries.</p>
    ${F.meta.missingConversions > 0 && html`<div class="banner warn"><${Icon} n="triangle-alert" /><div class="grow"><b>${F.meta.missingConversions} entries have no exchange rate</b><p class="muted small">They were recorded offline. Enter the rates to use for them (for example those of the day) — entries that already have rates are never changed.</p>
      <div class="row mt-s"><input class="inp" placeholder="1 USD = BDT" value=${fix.usdBdt} onInput=${(e) => setFix({ ...fix, usdBdt: e.target.value })} /><input class="inp" placeholder="1 USD = AUD" value=${fix.usdAud} onInput=${(e) => setFix({ ...fix, usdAud: e.target.value })} /><${Btn} size="sm" onClick=${doFix}>Apply</${Btn}></div></div></div>`}
    <details class="fold"><summary>Recent downloads</summary><ul class="list">${(r.history || []).slice(0, 15).map((h) => html`<li><span class="small grow">${new Date(h.fetchedAt).toLocaleString('en-GB')}</span><span class="small">1 USD = ${h.usdBdt} BDT · ${h.usdAud} AUD</span><span class="faint tiny">${h.source}</span></li>`)}</ul></details>
  </${Card}>`;
}

export function FinSettings({ F }) {
  const [s, setS] = useState(null);
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [audit, setAudit] = useState(null);
  const logoIn = useRef(null);
  useEffect(() => { get('/api/finance/settings').then(setS).catch(toastError); }, [F.tick]);
  if (!s) return null;
  const u = (k, v) => { setS({ ...s, [k]: v }); setDirty(true); };
  const save = async () => { setBusy(true); try { const r = await put('/api/finance/settings', s); setS(r); setDirty(false); toast('Finance settings saved', 'ok', 2500); F.refresh(); } catch (e) { toastError(e); } finally { setBusy(false); } };
  const logo = (file) => {
    if (!file) return;
    if (!/^image\/(png|jpeg)$/.test(file.type)) { toastError(new Error('Choose a PNG or JPEG image')); return; }
    if (file.size > 1.4e6) { toastError(new Error('Keep the logo under 1.4 MB')); return; }
    const rd = new FileReader(); rd.onload = () => u('logo', rd.result); rd.readAsDataURL(file);
  };
  const counter = async () => { const n = prompt('Next invoice sequence number (e.g. 101 to continue an existing series):'); if (n) { try { const r = await post('/api/finance/settings/counter', { next: Number(n) }); toast('Next invoice will be ' + r.next, 'ok'); F.refresh(); } catch (e) { toastError(e); } } };
  const pro = async (on) => {
    if (dirty) { u('proTools', on); toast('Save changes to apply'); return; }
    try { setS(await put('/api/finance/settings', { ...s, proTools: on })); toast(on ? 'Pro tools are on. See the Pro tab.' : 'Pro tools are off', 'ok', 3000); F.refresh(); } catch (e) { toastError(e); }
  };
  const pin = async (mode) => { if (await openModal(PinDialog, { F, mode })) F.refresh(); };
  return html`<div>
    <div class="row mb"><span class="grow small muted">Settings for Finance only. Changes apply after you save.</span><${Btn} kind="primary" icon="save" disabled=${!dirty} busy=${busy} onClick=${save}>Save changes</${Btn}></div>
    <${Card} cls="mb"><div class="row"><div class="grow"><b>Pro tools</b><p class="small muted">Profit layers (CM1, CM2, CM3), ROI, a book check, loans and economics. Leave it off if you don't need them.</p></div><${Toggle} checked=${!!s.proTools} onChange=${pro} label="Pro tools" /></div></${Card}>
    <div class="grid g2">
      <${Card} title="Reporting currencies">
        <div class="grid g2">${['personal', 'business'].map((e) => html`<label class="fld">${e === 'personal' ? 'Personal' : 'Business'} reports in<select class="inp" value=${s.reportingCurrency[e]} onChange=${(ev) => u('reportingCurrency', { ...s.reportingCurrency, [e]: ev.target.value })}>${CURS.map((c) => html`<option value=${c}>${c} (${SYM[c]})</option>`)}</select></label>`)}</div>
        <p class="tiny faint">Used for totals, the dashboard and reports. Each entry keeps its original amount and frozen rates, so switching the reporting currency never changes history. Consolidated views use the Business currency.</p>
        <label class="fld mt">Budget warning at (% used)<input class="inp" type="number" min="1" max="100" value=${s.budgetWarnPct} onInput=${(e) => u('budgetWarnPct', Number(e.target.value))} /></label>
      </${Card}>
      <${Rates} F=${F} />
      <${Card} title="Your business (shown on invoices)">
        <div class="row mb"><div class="logo-box">${s.logo ? html`<img src=${s.logo} alt="Logo" />` : html`<span class="faint tiny">No logo</span>`}</div>
          <div class="col"><input ref=${logoIn} type="file" accept="image/png,image/jpeg" style="display:none" onChange=${(e) => logo(e.target.files[0])} />
            <${Btn} size="sm" icon="image" onClick=${() => logoIn.current.click()}>${s.logo ? 'Change logo' : 'Upload logo'}</${Btn}>${s.logo && html`<${Btn} size="sm" kind="ghost" onClick=${() => u('logo', '')}>Remove</${Btn}>`}</div></div>
        <div class="grid g2">
          <label class="fld">Business name<input class="inp" value=${s.businessName} onInput=${(e) => u('businessName', e.target.value)} /></label>
          <label class="fld">Email<input class="inp" value=${s.businessEmail} onInput=${(e) => u('businessEmail', e.target.value)} /></label>
          <label class="fld">Phone<input class="inp" value=${s.businessPhone} onInput=${(e) => u('businessPhone', e.target.value)} /></label>
          <label class="fld">Website<input class="inp" value=${s.businessWebsite} onInput=${(e) => u('businessWebsite', e.target.value)} /></label>
          <label class="fld">Tax / VAT / BIN number<input class="inp" value=${s.businessTaxId} onInput=${(e) => u('businessTaxId', e.target.value)} /></label>
          <label class="fld">Accent colour<input class="inp" type="color" value=${s.invoiceAccentColor} onInput=${(e) => u('invoiceAccentColor', e.target.value)} /></label>
        </div>
        <label class="fld">Address<textarea class="inp" rows="3" value=${s.businessAddress} onInput=${(e) => u('businessAddress', e.target.value)}></textarea></label>
      </${Card}>
      <${Card} title="Invoice defaults">
        <div class="grid g2">
          <label class="fld">Number prefix<input class="inp mono" value=${s.invoicePrefix} onInput=${(e) => u('invoicePrefix', e.target.value)} /></label>
          <label class="fld">Digits<input class="inp" type="number" min="1" max="10" value=${s.invoicePad} onInput=${(e) => u('invoicePad', Number(e.target.value))} /></label>
          <label class="fld">Default currency<select class="inp" value=${s.defaultInvoiceCurrency} onChange=${(e) => u('defaultInvoiceCurrency', e.target.value)}>${CURS.map((c) => html`<option>${c}</option>`)}</select></label>
          <label class="fld">Payment due after (days)<input class="inp" type="number" min="0" value=${s.defaultDueDays} onInput=${(e) => u('defaultDueDays', Number(e.target.value))} /></label>
          <label class="fld">Tax / fee name<input class="inp" value=${s.defaultTaxLabel} placeholder="Card fee" onInput=${(e) => u('defaultTaxLabel', e.target.value)} /></label>
          <label class="fld">Default rate %<input class="inp" value=${s.defaultTaxRate} placeholder="e.g. 2.9" onInput=${(e) => u('defaultTaxRate', e.target.value)} /></label>
          <label class="fld">Default fixed fee<input class="inp" inputmode="decimal" value=${s.defaultTaxFixed || ''} placeholder="e.g. 0.30" onInput=${(e) => u('defaultTaxFixed', e.target.value)} /></label>
          <label class="fld">Who keeps it<select class="inp" value=${s.defaultTaxMode || 'gateway'} onChange=${(e) => u('defaultTaxMode', e.target.value)}>
            <option value="gateway">Payment gateway / card company (not my income)</option><option value="collect">I receive it (counts as paid to me)</option></select></label>
          <label class="fld">Payments usually go to<${AccountSelect} accounts=${F.meta.accounts} env="business" both value=${s.defaultDepositAccount} placeholder="Ask each time" onChange=${(id) => u('defaultDepositAccount', id)} /></label>
        </div>
        <p class="small">Next number: <b class="mono">${F.meta.nextInvoiceNumber}</b> <a onClick=${counter}>change sequence</a> <span class="tiny faint">— numbers are never reused.</span></p>
        <label class="fld">Payment instructions<textarea class="inp" rows="3" value=${s.defaultPaymentInstructions} placeholder="Bank name, account name & number, SWIFT/routing, or PayPal/Wise/Payoneer details" onInput=${(e) => u('defaultPaymentInstructions', e.target.value)}></textarea></label>
        <label class="fld">Terms<textarea class="inp" rows="2" value=${s.defaultTerms} onInput=${(e) => u('defaultTerms', e.target.value)}></textarea></label>
      </${Card}>
      <${Backups} F=${F} />
      <${Card} title="Automatic backups">
        <div class="grid g2">
          <label class="fld">Back up every (days, 0 = off)<input class="inp" type="number" min="0" value=${s.autoBackupDays} onInput=${(e) => u('autoBackupDays', Number(e.target.value))} /></label>
          <label class="fld">Keep automatic backups<input class="inp" type="number" min="1" value=${s.backupKeep} onInput=${(e) => u('backupKeep', Number(e.target.value))} /></label>
        </div>
        <label class="fld">Backup folder<div class="row"><input class="inp grow mono" value=${s.backupDir} onChange=${(e) => u('backupDir', e.target.value)} /><${Btn} icon="folder-open" onClick=${async () => { try { const r = await post('/api/dialog/folder', { title: 'Finance backup folder', initial: s.backupDir }); if (r.path) u('backupDir', r.path); } catch (e) { toastError(e); } }}>Browse</${Btn}></div></label>
        <p class="tiny faint">Tip: choose a folder that's synced to OneDrive/Google Drive or on another drive, so a backup survives a disk failure.</p>
      </${Card}>
      <${Card} title="Security">
        <p class="small">${s.pinSet ? html`<span class="pill ok">PIN on</span> Finance locks after ${s.lockIdleMinutes} minutes without use.` : html`<span class="pill">No PIN</span> Anyone using Jarvis on this PC can open Finance.`}</p>
        <div class="row wrap">${s.pinSet ? html`<${Btn} icon="lock" onClick=${() => post('/api/finance/lock/lock').then(() => F.refresh())}>Lock now</${Btn}><${Btn} onClick=${() => pin('set')}>Change PIN</${Btn}><${Btn} kind="danger" onClick=${() => pin('remove')}>Remove PIN</${Btn}>` : html`<${Btn} kind="primary" icon="lock" onClick=${() => pin('set')}>Set a PIN</${Btn}>`}</div>
        <label class="fld mt">Lock after inactivity (minutes)<input class="inp" type="number" min="1" max="240" value=${s.lockIdleMinutes} onInput=${(e) => u('lockIdleMinutes', Number(e.target.value))} /></label>
      </${Card}>
      <${Trash} F=${F} />
      <${Card} cls="span2" title="Audit history" sub="every financial change is recorded" right=${!audit && html`<${Btn} size="sm" onClick=${() => get('/api/finance/audit?limit=300').then(setAudit).catch(toastError)}>Show</${Btn}>`}>
        ${audit ? html`<div style="max-height:360px;overflow:auto"><${AuditList} rows=${audit} /></div>` : html`<p class="muted small">Creates, edits, deletions, restores, revisions and settings changes, with what changed.</p>`}
      </${Card}>
      <${Card} cls="span2" title="Where Finance keeps your data">
        <dl class="kv"><dt>Records</dt><dd class="mono small">In Jarvis's database (%LOCALAPPDATA%\\Jarvis\\jarvis.db) — the same protected database as the rest of Jarvis, with daily snapshots and integrity checks.</dd>
          <dt>Receipts</dt><dd class="mono small">${F.meta.attachmentDir}</dd><dt>PDFs you save</dt><dd class="mono small">${F.meta.outputDir}</dd></dl>
        <p class="tiny faint">Nothing is stored in the program folder, so updating or reinstalling Jarvis never touches your finance data. Nothing is sent anywhere except the exchange-rate lookup (which sends no personal data).</p>
      </${Card}>
    </div>
  </div>`;
}

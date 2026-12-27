// Shared Finance helpers and controls.
import { html, useState, useEffect, useRef, Icon, Btn, Modal, openModal, confirmBox, toast, toastError, api, get, post, dl, ApiError } from '../../core.js';
import { Columns } from '../../charts.js';

export const SYM = { BDT: '৳', USD: '$', AUD: 'A$' };
export const CURS = ['BDT', 'USD', 'AUD'];
const nf = new Intl.NumberFormat('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 });

/** Formats minor units (integer) with the currency symbol. */
export function money(minor, cur, opts = {}) {
  if (minor == null || isNaN(minor)) return '—';
  const v = Number(minor) / 100;
  const s = (SYM[cur] || cur || '') + ' ' + nf.format(Math.abs(v));
  if (v < 0) return '−' + s;
  return opts.sign && v > 0 ? '+' + s : s;
}
/** Formats an Amount string from the API ("1234.50"). */
export const amt = (s, cur, opts) => money(Math.round(parseFloat(s || '0') * 100), cur, opts);
/** Parses a typed amount to minor units for local maths (server re-validates). */
export function toMinor(s) {
  if (s == null) return 0;
  const v = parseFloat(String(s).replace(/[^0-9.\-]/g, ''));
  return isNaN(v) ? 0 : Math.round(v * 100);
}
export const plain = (minor) => (Number(minor) / 100).toFixed(2);
export const uuid = () => (crypto.randomUUID ? crypto.randomUUID() : Date.now() + '-' + Math.random());

export function fmtDate(d) {
  if (!d) return '—';
  const t = new Date(d.length === 10 ? d + 'T00:00:00' : d);
  return isNaN(t) ? d : t.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
}
export const iso = (t) => `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')}`;
export function today() { return iso(new Date()); }

export const PRESETS = [
  { id: 'today', label: 'Today' }, { id: 'week', label: 'This week' }, { id: 'month', label: 'This month' },
  { id: 'lastmonth', label: 'Last month' }, { id: 'year', label: 'This year' }, { id: 'custom', label: 'Custom' },
];
export function presetRange(id) {
  const n = new Date();
  const y = n.getFullYear(), m = n.getMonth();
  switch (id) {
    case 'today': return [iso(n), iso(n)];
    case 'week': { const d = new Date(n); d.setDate(n.getDate() - ((n.getDay() + 6) % 7)); return [iso(d), iso(n)]; }
    case 'lastmonth': return [iso(new Date(y, m - 1, 1)), iso(new Date(y, m, 0))];
    case 'year': return [iso(new Date(y, 0, 1)), iso(n)];
    default: return [iso(new Date(y, m, 1)), iso(n)];
  }
}

export const ENV_LABEL = { personal: 'Personal', business: 'Business', all: 'Consolidated' };
export const STATUS = {
  draft: ['Draft', ''], sent: ['Sent', 'info'], partial: ['Partially paid', 'warn'], paid: ['Paid', 'ok'], overdue: ['Overdue', 'bad'], cancelled: ['Cancelled', ''],
  open: ['Unpaid', 'info'],
};
export function InvStatus({ s }) { const [l, k] = STATUS[s] || [s, '']; return html`<span class=${'pill ' + k}>${l}</span>`; }

export { dl };

/**
 * Saves with the server's duplicate protection: a 409 shows the warning and,
 * if the user confirms, retries with force=true (same clientRef, so a
 * double-click can still never create two entries).
 */
export async function saveConfirm(path, body) {
  try { return await post(path, body); }
  catch (e) {
    if (e.status !== 409) throw e;
    const ok = await confirmBox({ title: e.data && e.data.code === 'invoice_payment' ? 'Is this an invoice payment?' : 'Possible duplicate', body: e.message,
      confirmText: 'Save anyway', cancelText: 'Go back' });
    if (!ok) { const c = new ApiError('Cancelled', 499); c.cancelled = true; throw c; }
    return await post(path, { ...body, force: true });
  }
}

// ---------------------------------------------------------------- inputs

export function MoneyInput({ value, onChange, cur, placeholder = '0.00', autofocus, disabled }) {
  return html`<div class="money-in">${cur && html`<span class="sym">${SYM[cur] || cur}</span>`}<input class="inp" inputmode="decimal" value=${value ?? ''} placeholder=${placeholder} disabled=${disabled}
    autofocus=${autofocus} onInput=${(e) => onChange(e.target.value)} /></div>`;
}
export function CurSelect({ value, onChange, disabled }) {
  return html`<select class="inp" value=${value} disabled=${disabled} onChange=${(e) => onChange(e.target.value)}>${CURS.map((c) => html`<option value=${c}>${c} (${SYM[c]})</option>`)}</select>`;
}
/** both: also offer the other ledger's accounts, listed under their own heading. */
export function AccountSelect({ accounts, value, onChange, env, placeholder = 'Choose an account…', exclude, both }) {
  if (both && env && env !== 'all') {
    const all = (accounts || []).filter((a) => !a.archived && a.id !== exclude);
    const grp = (e) => { const l = all.filter((a) => a.env === e); return l.length > 0 && html`<optgroup label=${ENV_LABEL[e] + ' accounts'}>${l.map((a) => html`<option value=${a.id}>${a.name} · ${a.currency}</option>`)}</optgroup>`; };
    return html`<select class="inp" value=${value || ''} onChange=${(e) => onChange(Number(e.target.value) || 0)}><option value="">${placeholder}</option>${grp(env)}${grp(env === 'personal' ? 'business' : 'personal')}</select>`;
  }
  const list = (accounts || []).filter((a) => !a.archived && (!env || env === 'all' || a.env === env) && a.id !== exclude);
  return html`<select class="inp" value=${value || ''} onChange=${(e) => onChange(Number(e.target.value) || 0)}>
    <option value="">${placeholder}</option>
    ${list.map((a) => html`<option value=${a.id}>${a.name} · ${a.currency}${env === 'all' ? ' · ' + ENV_LABEL[a.env] : ''}</option>`)}</select>`;
}
export function CategorySelect({ categories, env, kind, value, onChange, allowNone = true, label = 'Uncategorised' }) {
  const list = (categories || []).filter((c) => c.env === env && c.kind === kind && (!c.archived || c.id === value));
  return html`<select class="inp" value=${value || ''} onChange=${(e) => onChange(Number(e.target.value) || 0)}>
    ${allowNone && html`<option value="">${label}</option>`}${list.map((c) => html`<option value=${c.id}>${c.name}</option>`)}</select>`;
}
export function ContactSelect({ env, kind, value, onChange, placeholder = 'None' }) {
  const [list, setList] = useState([]);
  useEffect(() => { get(`/api/finance/contacts?kind=${kind}${env && env !== 'all' ? '&env=' + env : ''}`).then(setList).catch(() => {}); }, [env, kind]);
  return html`<select class="inp" value=${value || ''} onChange=${(e) => onChange(Number(e.target.value) || 0, list.find((c) => c.id === Number(e.target.value)))}>
    <option value="">${placeholder}</option>${list.map((c) => html`<option value=${c.id}>${c.name}${c.company ? ' — ' + c.company : ''}</option>`)}</select>`;
}
export const METHODS = ['Bank transfer', 'Cash', 'bKash', 'Nagad', 'Rocket', 'Card', 'PayPal', 'Wise', 'Payoneer', 'P2P', 'Binance P2P', 'Bybit P2P', 'OKX P2P', 'Cheque', 'Other'];
export function MethodInput({ value, onChange }) {
  return html`<span><input class="inp w100" list="fin-methods" value=${value || ''} placeholder="e.g. Bank transfer" onInput=${(e) => onChange(e.target.value)} />
    <datalist id="fin-methods">${METHODS.map((m) => html`<option value=${m} />`)}</datalist></span>`;
}

// ---------------------------------------------------------------- exchange rates

// Rates are always quoted the readable way round: 1 USD = 124 BDT, 1 AUD = 80 BDT, 1 USD = 1.53 AUD.
const RANK = { USD: 0, AUD: 1, BDT: 2 };
export const quotePair = (a, b) => (RANK[a] <= RANK[b] ? [a, b] : [b, a]);
const perUSD = (r) => (r && parseFloat(r.usdBdt) > 0 && parseFloat(r.usdAud) > 0 ? { USD: 1, BDT: parseFloat(r.usdBdt), AUD: parseFloat(r.usdAud) } : null);
/** Market rate as "1 base = x quote", or null. */
export function marketRate(base, quote, rates) { const p = perUSD(rates); return p ? p[quote] / p[base] : null; }
export const fmtRate = (r) => (r == null || !isFinite(r) || r <= 0 ? '—' : r >= 10 ? r.toFixed(2) : r.toFixed(4));
/** A rate string from the API ("124" or "0.0080645") turned the readable way round. */
export function readableRate(rateStr, from, to) {
  const r = parseFloat(rateStr);
  if (!(r > 0)) return null;
  const [base] = quotePair(from, to);
  return base === from ? r : 1 / r;
}

/**
 * The amount that actually arrived in (or left) an account in another currency,
 * typed either as an amount or as the rate the provider gave (Payoneer, bank,
 * P2P buyer). It always shows the market rate next to it, so the exchange loss
 * (e.g. Payoneer paying 120 when the market is 124) is visible before saving.
 *   amount, cur   — the foreign side (what was sent or invoiced)
 *   accCur        — the account's currency; value/onChange is in accCur (major units)
 *   dir           — 'in': money arrives (less than market = loss)
 *                   'out': money leaves (more than market = loss)
 */
export function RateBox({ amount, cur, accCur, accName, value, onChange, rates, dir = 'in', amountLabel, rateLabel, hint }) {
  const [base, q] = quotePair(cur, accCur);
  const sent = toMinor(amount);
  const got = toMinor(value);
  const [rateText, setRateText] = useState('');
  const [typing, setTyping] = useState(false);
  const toGot = (r) => Math.round(base === cur ? sent * r : sent / r);
  const yours = sent > 0 && got > 0 ? (base === cur ? got / sent : sent / got) : null;
  const mkt = marketRate(base, q, rates);
  const mktGot = mkt && sent > 0 ? toGot(mkt) : null;
  // keep the typed rate when the amount changes
  useEffect(() => { if (typing) { const r = parseFloat(rateText); if (r > 0 && sent > 0) onChange(plain(toGot(r))); } }, [sent]);
  const onRate = (t) => {
    setTyping(true); setRateText(t);
    const r = parseFloat(t);
    if (r > 0 && sent > 0) onChange(plain(toGot(r))); else if (!t.trim()) onChange('');
  };
  const diff = mktGot != null && got > 0 ? (dir === 'in' ? got - mktGot : mktGot - got) : null;
  const pct = diff != null && mktGot ? (Math.abs(diff) / mktGot) * 100 : null;
  const tone = diff == null || Math.abs(diff) < 1 ? '' : diff < 0 ? 'bad' : 'ok';
  const word = tone === 'bad' ? 'Exchange loss' : tone === 'ok' ? 'Exchange gain' : 'Difference';
  return html`<div class="ratebox">
    <div class="grid g2">
      <label class="fld"><span>${rateLabel || (dir === 'in' ? 'Rate you got' : 'Rate you were charged')} <span class="faint">· ${q} per 1 ${base}</span></span>
        <input class="inp" inputmode="decimal" value=${typing ? rateText : (yours ? fmtRate(yours) : '')} placeholder=${mkt ? fmtRate(mkt) + ' (market)' : 'e.g. 120'}
          onInput=${(e) => onRate(e.target.value)} onBlur=${() => setTyping(false)} /></label>
      <label class="fld"><span>${amountLabel || (dir === 'in' ? `Amount that arrived in ${accName || 'the account'}` : `Amount that left ${accName || 'the account'}`)} <span class="faint">· ${accCur}</span></span>
        <${MoneyInput} value=${value} cur=${accCur} placeholder=${mktGot != null ? plain(mktGot) : 'required'} onChange=${(x) => { setTyping(false); onChange(x); }} /></label>
    </div>
    <div class="fxcmp">
      <div><span class="k">Market rate</span><b>${mkt ? fmtRate(mkt) : '—'} <small>${q}/${base}</small></b><span class="s">${mktGot != null ? 'worth ' + money(mktGot, accCur) : 'no live rate'}</span></div>
      <div><span class="k">${dir === 'in' ? 'Your rate' : 'Rate charged'}</span><b>${yours ? fmtRate(yours) : '—'} <small>${q}/${base}</small></b><span class="s">${got > 0 ? (dir === 'in' ? 'received ' : 'paid ') + money(got, accCur) : 'enter the rate or amount'}</span></div>
      <div class=${'diff ' + tone}><span class="k">${word}</span><b>${diff != null ? money(diff, accCur, { sign: true }) : '—'}</b><span class="s">${pct != null && tone ? pct.toFixed(2) + '% ' + (tone === 'bad' ? (dir === 'in' ? 'below' : 'above') : (dir === 'in' ? 'above' : 'below')) + ' market' : got > 0 ? 'same as market' : ''}</span></div>
    </div>
    <span class="tiny faint">${hint || (got > 0 ? 'The difference is recorded as a realised exchange gain/loss in Profit & Loss and the Currency Exposure report.' : `Leave both empty to use the market rate. Enter the real figure from ${dir === 'in' ? 'your Payoneer / bank / P2P receipt' : 'your statement'} to record the exact amount.`)}</span>
  </div>`;
}

/** Shows how a foreign amount converts at the current rate (an estimate only). */
export function convert(minor, from, to, rates) {
  if (from === to) return minor;
  if (!rates || !rates.usdBdt || !rates.usdAud) return null;
  const per = { USD: 1, BDT: parseFloat(rates.usdBdt), AUD: parseFloat(rates.usdAud) };
  return Math.round((minor / per[from]) * per[to]);
}

// ---------------------------------------------------------------- charts (SVG, flat 2D)

export const FLOW = [{ key: 'income', name: 'Income', color: 'var(--c1)' }, { key: 'expense', name: 'Expenses', color: 'var(--c2)' }];
/** Monthly income next to expenses. */
export function TrendChart({ data, cur, height = 200, onPick }) {
  const at = (m, o) => new Date(m + '-01T00:00:00').toLocaleDateString('en-GB', o);
  return html`<${Columns} label="Monthly income and expenses" height=${height} series=${FLOW} format=${(v) => money(v, cur)} tick=${short} onPick=${onPick && ((d) => onPick(d.month))}
    data=${data.map((d) => ({ ...d, label: at(d.month, { month: 'short' }), title: at(d.month, { month: 'long', year: 'numeric' }) }))} />`;
}
export function short(v) {
  const a = Math.abs(v) / 100;
  if (a >= 1e7) return (a / 1e6).toFixed(0) + 'M';
  if (a >= 1e6) return (a / 1e6).toFixed(1) + 'M';
  if (a >= 1e4) return (a / 1e3).toFixed(0) + 'k';
  if (a >= 1e3) return (a / 1e3).toFixed(1) + 'k';
  return a.toFixed(0);
}

/** Horizontal bars with values (used for category breakdowns). */
export function HBars({ rows, cur, onPick }) {
  const max = Math.max(1, ...rows.map((r) => r.amount));
  const total = rows.reduce((a, r) => a + r.amount, 0) || 1;
  return html`<div class="hbars">${rows.map((r) => html`<div class=${'hb' + (onPick ? ' click' : '')} onClick=${() => onPick && onPick(r)}>
    <div class="row small"><span class="grow ellip">${r.name}</span><span class="faint">${Math.round((r.amount / total) * 100)}%</span><b>${money(r.amount, cur)}</b></div>
    <div class="bar"><i style=${{ width: (r.amount / max) * 100 + '%' }}></i></div></div>`)}</div>`;
}

/** File attachments for a record (receipts, PDFs). */
export function Attachments({ owner, id, list, reload }) {
  const inp = useRef(null);
  const [busy, setBusy] = useState(false);
  const upload = async (files) => {
    setBusy(true);
    try {
      for (const f of files) await api('POST', `/api/finance/attachments?owner=${owner}&id=${id}&name=${encodeURIComponent(f.name)}`, f);
      toast(files.length > 1 ? `${files.length} files attached` : 'File attached', 'ok', 2500);
      reload();
    } catch (e) { toastError(e); } finally { setBusy(false); if (inp.current) inp.current.value = ''; }
  };
  const remove = async (a) => { if (await confirmBox({ title: 'Remove attachment?', body: `“${a.fileName}” will be removed from this record. It stays in your backups.`, confirmText: 'Remove' })) { await api('DELETE', '/api/finance/attachments/' + a.id).catch(toastError); reload(); } };
  const [over, setOver] = useState(false);
  return html`<div class=${'dropz' + (over ? ' over' : '')} onDragOver=${(e) => { if ([...e.dataTransfer.types].includes('Files')) { e.preventDefault(); setOver(true); } }} onDragLeave=${() => setOver(false)}
      onDrop=${(e) => { setOver(false); if (e.dataTransfer.files.length) { e.preventDefault(); upload([...e.dataTransfer.files]); } }}>
    <ul class="list">${(list || []).map((a) => html`<li><${Icon} n=${a.mime === 'application/pdf' ? 'file-text' : 'image'} cls="sm faint" />
      <a class="grow ellip" href=${dl('/api/finance/attachments/' + a.id + '/raw')} target="_blank" rel="noopener">${a.fileName}</a><span class="faint small">${Math.max(1, Math.round(a.size / 1024))} KB</span>
      <${Btn} size="sm" kind="ghost" icon="x" title="Remove" onClick=${() => remove(a)} /></li>`)}</ul>
    ${(!list || !list.length) && html`<p class="muted small">No receipts yet. Drop a picture or PDF here.</p>`}
    <input ref=${inp} type="file" multiple accept="image/png,image/jpeg,image/gif,image/webp,application/pdf" style="display:none" onChange=${(e) => e.target.files.length && upload([...e.target.files])} />
    <${Btn} size="sm" icon="paperclip" busy=${busy} onClick=${() => inp.current.click()}>Attach receipt or PDF</${Btn}>
  </div>`;
}

/** Audit history list. */
export function AuditList({ rows }) {
  if (!rows || !rows.length) return html`<p class="muted small">No changes recorded.</p>`;
  return html`<ul class="list">${rows.map((a) => html`<li><span class="pill">${a.action}</span><span class="grow small">${a.summary}</span><span class="faint tiny nowrap">${new Date(a.at).toLocaleString('en-GB')}</span></li>`)}</ul>`;
}

export function Help({ text }) { return html`<span class="help" title=${text}><${Icon} n="info" cls="sm" /></span>`; }

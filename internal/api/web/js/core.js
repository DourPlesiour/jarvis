// Shared helpers and UI components for Jarvis.
import { h, render, Fragment } from '../vendor/preact.js';
import { useState, useEffect, useRef, useCallback, useMemo } from '../vendor/hooks.js';
import htm from '../vendor/htm.js';
import { os, isMac, localTag } from './words.js';
import { useGlide, useCount, useFlip, growFrom, fly, setCalm, dragProps } from './motion.js';

export const html = localTag(htm.bind(h));
export { os, isMac, h, render, Fragment, useState, useEffect, useRef, useCallback, useMemo, useFlip, fly, setCalm, dragProps };

// ---------------------------------------------------------------- API
let token = '';
export function setToken(t) { token = t; }
export function getToken() { return token; }

export class ApiError extends Error { constructor(msg, status) { super(msg); this.status = status; } }

export async function api(method, path, body) {
  const opt = { method, headers: { 'X-Jarvis-Token': token } };
  if (body !== undefined) {
    if (body instanceof Blob || body instanceof ArrayBuffer) { opt.body = body; }
    else { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
  }
  const res = await fetch(path, opt);
  let data = null;
  try { data = await res.json(); } catch (_) { /* empty */ }
  if (!res.ok) { const err = new ApiError((data && data.error) || `Request failed (${res.status})`, res.status); err.data = data; throw err; }
  return data;
}
export const get = (p) => api('GET', p);
export const post = (p, b) => api('POST', p, b === undefined ? {} : b);
export const put = (p, b) => api('PUT', p, b);
export const del = (p) => api('DELETE', p);

/** Starts a background job (endpoint returns a job) and polls until it ends. */
export async function runJob(startPromise, onProgress) {
  let job = await startPromise;
  while (job && job.status === 'running') {
    if (onProgress) onProgress(job);
    await sleep(job.kind === 'storage' || job.kind === 'cleanup-scan' ? 500 : 350);
    job = await get('/api/jobs/' + job.id);
  }
  if (onProgress) onProgress(job);
  if (job.status === 'failed') throw new ApiError(job.error || 'The task failed', 500);
  if (job.status === 'cancelled') { const e = new ApiError('Cancelled', 499); e.cancelled = true; throw e; }
  return job.result;
}

/** React-style hook around runJob with progress and cancel. */
export function useJob() {
  const [job, setJob] = useState(null);
  const [busy, setBusy] = useState(false);
  const cur = useRef(null);
  const start = useCallback(async (promise) => {
    setBusy(true);
    try {
      return await runJob(promise.then((j) => { cur.current = j; return j; }), (j) => setJob({ ...j }));
    } finally { setBusy(false); }
  }, []);
  const cancel = useCallback(() => { if (cur.current) post('/api/jobs/' + cur.current.id + '/cancel'); }, []);
  return { job, busy, start, cancel };
}

export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// ---------------------------------------------------------------- format
export function bytes(n, dp = 1) {
  if (n == null || isNaN(n)) return '—';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0; let v = Number(n);
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return (i === 0 ? v : v.toFixed(v >= 100 ? 0 : dp)) + ' ' + u[i];
}
export function num(n) { return n == null ? '—' : Number(n).toLocaleString('en-AU'); }
export function pct(n) { return n == null ? '—' : Math.round(n) + '%'; }
export function when(ts) {
  if (!ts) return '—';
  const d = new Date(ts);
  if (isNaN(d)) return ts;
  return d.toLocaleString('en-AU', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' });
}
export function day(ts) {
  if (!ts) return '—';
  const d = new Date(ts);
  if (isNaN(d)) return ts;
  return d.toLocaleDateString('en-AU', { day: 'numeric', month: 'short', year: 'numeric' });
}
export function ago(ts) {
  if (!ts) return 'never';
  const s = (Date.now() - new Date(ts).getTime()) / 1000;
  if (s < 60) return 'just now';
  if (s < 3600) return Math.round(s / 60) + ' min ago';
  if (s < 86400) return Math.round(s / 3600) + ' h ago';
  if (s < 86400 * 30) return Math.round(s / 86400) + ' days ago';
  return day(ts);
}
export function duration(ms) {
  if (!ms) return '—';
  const s = Math.round(ms / 1000);
  const m = Math.floor(s / 60);
  const hh = Math.floor(m / 60);
  if (hh) return `${hh}:${String(m % 60).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`;
  return `${m}:${String(s % 60).padStart(2, '0')}`;
}
export function uptime(sec) {
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`;
}
export const base = (p) => (p || '').split(/[\\/]/).filter(Boolean).pop() || p;
export const dirname = (p) => { const s = (p || '').replace(/[\\/][^\\/]*$/, ''); return s || p; };

const KEPT = {};
/** useState that remembers the last value, so a page you come back to shows at once and then refreshes. */
export function useKept(key) {
  const [v, set] = useState(key in KEPT ? KEPT[key] : null);
  return [v, (n) => set((old) => (KEPT[key] = typeof n === 'function' ? n(old) : n))];
}

/** Download URL for API files (the token travels as ?t=). */
export const dl = (path) => path + (path.includes('?') ? '&' : '?') + 't=' + encodeURIComponent(getToken());

export async function copyText(text) {
  try { await navigator.clipboard.writeText(text); return; } catch (_) { /* older way below */ }
  const t = document.createElement('textarea');
  t.value = text; t.style.cssText = 'position:fixed;opacity:0'; document.body.appendChild(t); t.select();
  const ok = document.execCommand('copy'); t.remove();
  if (!ok) throw new Error(os("Windows didn't allow copying. Try again."));
}

// ---------------------------------------------------------------- sounds
// Two or three soft notes made on the spot, so there are no sound files.
let audio = null, soundOn = true, soundVol = 0.5;
export function setSound(a) { if (a) { soundOn = a.sounds; soundVol = a.volume / 100; } }
const NOTES = { ok: [[659, 0], [880, 0.09]], bad: [[330, 0], [262, 0.12]], warn: [[523, 0], [523, 0.14]], info: [[740, 0]] };
export function sound(kind) {
  if (!soundOn || !NOTES[kind]) return;
  try {
    audio = audio || new AudioContext();
    if (audio.state === 'suspended') { audio.resume(); if (audio.state === 'suspended') return; }
    for (const [f, at] of NOTES[kind]) {
      const o = audio.createOscillator(), g = audio.createGain(), t = audio.currentTime + at;
      o.type = 'sine'; o.frequency.value = f;
      g.gain.setValueAtTime(0, t); g.gain.linearRampToValueAtTime(0.16 * soundVol, t + 0.012); g.gain.exponentialRampToValueAtTime(0.0001, t + 0.32);
      o.connect(g); g.connect(audio.destination); o.start(t); o.stop(t + 0.34);
    }
  } catch (_) { /* no sound device */ }
}

// ---------------------------------------------------------------- toasts
const toastSubs = new Set();
let toastList = [];
const tally = { ok: 0, bad: 0 }; // lets a button know whether its work went well
const showToasts = () => toastSubs.forEach((f) => f([...toastList]));
function dropToast(t) {
  if (t.gone) return;
  t.gone = true; showToasts();
  setTimeout(() => { toastList = toastList.filter((x) => x !== t); showToasts(); }, 200);
}
/** Shows a message. With undo, it carries an Undo button and a line that runs out. */
export function toast(text, kind = 'info', ms = 5000, undo) {
  const t = { id: Math.random(), text, kind, ms, undo };
  if (kind in tally) tally[kind]++;
  toastList = [...toastList.slice(-4), t];
  sound(kind); showToasts();
  setTimeout(() => dropToast(t), ms);
  return t;
}
/** Does something only after a few seconds, so Undo simply means "don't". If
    Jarvis closes first, nothing happens and nothing is lost. */
export function later(text, commit, back) {
  const id = setTimeout(() => commit().catch((e) => { toastError(e); back(); }), 6000);
  toast(text, 'info', 6000, () => { clearTimeout(id); back(); });
}
export const toastError = (e) => { if (!e || e.cancelled) return; toast(e.message || String(e), 'bad', 8000); };
export function Toasts() {
  const [list, setList] = useState(toastList);
  useEffect(() => { toastSubs.add(setList); return () => toastSubs.delete(setList); }, []);
  const icon = { ok: 'circle-check', bad: 'circle-alert', warn: 'triangle-alert', info: 'info' };
  return html`<div class="toasts" role="status" aria-live="polite">${list.map((t) => html`<div key=${t.id} class=${'toast ' + t.kind + (t.gone ? ' gone' : '')}><${Icon} n=${icon[t.kind] || 'info'} /><div class="grow">${t.text}</div>
    ${t.undo && html`<${Btn} size="sm" icon="undo-2" onClick=${() => { if (!t.gone) { t.undo(); dropToast(t); } }}>Undo</${Btn}><i class="drain" style=${{ animationDuration: t.ms + 'ms' }}></i>`}</div>`)}</div>`;
}

// ---------------------------------------------------------------- modal / confirm
const modalSubs = new Set();
let modalStack = [];
function pushModal(m) { modalStack = [...modalStack, m]; modalSubs.forEach((f) => f(modalStack)); }
function popModal(m) { // fades out, then leaves
  m.leaving = true; modalStack = [...modalStack]; modalSubs.forEach((f) => f(modalStack));
  setTimeout(() => { modalStack = modalStack.filter((x) => x !== m); modalSubs.forEach((f) => f(modalStack)); }, 150);
}
export function Modals() {
  const [list, setList] = useState(modalStack);
  useEffect(() => { modalSubs.add(setList); return () => modalSubs.delete(setList); }, []);
  return html`${list.map((m) => html`<div key=${m.id} class=${m.leaving ? 'leaving' : ''}><${m.Comp} ...${m.props} close=${(v) => { if (m.leaving) return; popModal(m); m.resolve(v); }} /></div>`)}`;
}
/** Opens a component as a modal; resolves with the value passed to close(). */
export function openModal(Comp, props = {}) {
  return new Promise((resolve) => pushModal({ id: Math.random(), Comp, props, resolve }));
}

export function Modal({ title, icon, children, footer, wide, close }) {
  const box = useRef(null);
  useEffect(() => {
    growFrom(box.current);
    const top = () => [...document.querySelectorAll('div:not(.leaving) > .overlay')].pop();
    const k = (e) => { if (e.key === 'Escape' && box.current && box.current.parentElement === top()) close(undefined); };
    window.addEventListener('keydown', k);
    return () => window.removeEventListener('keydown', k);
  }, []);
  return html`<div class="overlay" onMouseDown=${(e) => { if (e.target === e.currentTarget) close(undefined); }}>
    <div ref=${box} class=${'modal' + (wide ? ' wide' : '')} role="dialog" aria-modal="true">
      <div class="modal-h">${icon && html`<${Icon} n=${icon} cls="lg" />`}<h3>${title}</h3></div>
      <div class="modal-b">${children}</div>
      ${footer && html`<div class="modal-f">${footer}</div>`}
    </div></div>`;
}

function ConfirmDialog({ title, body, details, confirmText = 'Continue', cancelText = 'Cancel', danger, typed, checkbox, level, close }) {
  const [text, setText] = useState('');
  const [ack, setAck] = useState(false);
  const ok = (!typed || text.trim().toUpperCase() === typed.toUpperCase()) && (!checkbox || ack);
  const icon = danger ? 'triangle-alert' : level === 2 ? 'shield-alert' : level === 4 ? 'circle-alert' : 'info';
  return html`<${Modal} title=${title} icon=${icon} close=${close} footer=${html`
      <button class="btn" onClick=${() => close(false)}>${cancelText}</button>
      <button class=${'btn ' + (danger ? 'danger solid' : 'primary')} disabled=${!ok} onClick=${() => close(true)}>${confirmText}</button>`}>
    ${typeof body === 'string' ? html`<p>${body}</p>` : body}
    ${details && html`<div class="banner warn mt-s"><${Icon} n="triangle-alert" /><div class="grow">${details}</div></div>`}
    ${checkbox && html`<label class="chk mt"><input type="checkbox" checked=${ack} onChange=${(e) => setAck(e.target.checked)} /> ${checkbox}</label>`}
    ${typed && html`<label class="fld mt">Type <b>${typed}</b> to confirm<input class="inp w100" value=${text} onInput=${(e) => setText(e.target.value)} autofocus /></label>`}
  </${Modal}>`;
}
export const confirmBox = (opts) => openModal(ConfirmDialog, opts).then((v) => v === true);

// ---------------------------------------------------------------- components
/** Icons turn into each other: when the name changes the new one pops in. */
export function Icon({ n, cls = '', title }) {
  const first = useRef(n), swap = first.current !== n;
  if (swap) first.current = null;
  return html`<svg key=${n} class=${'i ' + cls + (swap ? ' swap' : '')} aria-hidden=${title ? undefined : 'true'}>${title && html`<title>${title}</title>`}<use href=${'/icons.svg#i-' + n} /></svg>`;
}
export function Btn({ icon, children, kind = '', size = '', onClick, disabled, title, busy, type = 'button' }) {
  // after a successful save, send or copy the icon turns into a tick for a moment
  const [done, setDone] = useState(false);
  const live = useRef(true);
  useEffect(() => () => { live.current = false; }, []);
  const click = onClick && ((e) => {
    const { ok, bad } = tally, r = onClick(e);
    if (r && r.then) r.then(() => { if (live.current && tally.ok > ok && tally.bad === bad) { setDone(true); setTimeout(() => live.current && setDone(false), 1300); } }, () => {});
  });
  if (done) icon = 'check';
  return html`<button type=${type} class=${['btn', kind, size, !children && icon ? 'icon' : '', done ? 'done' : ''].filter(Boolean).join(' ')} onClick=${click} disabled=${disabled || busy} title=${title}>
    ${busy ? html`<${Icon} n="refresh-cw" cls="spin sm" />` : icon && html`<${Icon} n=${icon} cls="sm" />`}${children}</button>`;
}
export function Page({ title, sub, actions, children }) {
  return html`<div><div class="page-h"><div><h1>${title}</h1>${sub && html`<p>${sub}</p>`}</div>${actions && html`<div class="actions">${actions}</div>`}</div>${children}</div>`;
}
export function Card({ title, sub, right, children, cls = '' }) {
  return html`<section class=${'card ' + cls}>${title && html`<h2>${title}${sub && html`<span class="sub">${sub}</span>`}${right && html`<span class="right">${right}</span>`}</h2>`}${children}</section>`;
}
export function Banner({ kind = 'info', icon, title, children, actions }) {
  const ic = icon || { info: 'info', warn: 'triangle-alert', bad: 'octagon-x', ok: 'circle-check' }[kind];
  return html`<div class=${'banner ' + kind}><${Icon} n=${ic} /><div class="grow">${title && html`<b>${title}</b>`}${children && html`<p class="muted">${children}</p>`}</div>${actions}</div>`;
}
export function Empty({ icon = 'info', title, children, action }) {
  return html`<div class="empty"><${Icon} n=${icon} /><h3>${title}</h3>${children && html`<p>${children}</p>`}${action}</div>`;
}
export function Toggle({ checked, onChange, disabled, label }) {
  const sw = html`<span class="switch"><input type="checkbox" checked=${!!checked} disabled=${disabled} onChange=${(e) => onChange(e.target.checked)} /><i onClick=${(e) => { if (!disabled) { e.preventDefault(); onChange(!checked); } }}></i></span>`;
  return label ? html`<label class="chk">${sw}<span>${label}</span></label>` : sw;
}
/** Marker that slides to the chosen button of its row. */
export function Glide() { const r = useRef(null); useGlide(r); return html`<i class="glide" ref=${r} aria-hidden="true"></i>`; }
/** A figure that counts up to its value. */
export function Count({ v }) { return useCount(v); }
export function Tabs({ tabs, value, onChange }) {
  return html`<div class="tabs" role="tablist">${tabs.map((t) => html`<button role="tab" class=${value === t.id ? 'on' : ''} onClick=${() => onChange(t.id)}>${t.icon && html`<${Icon} n=${t.icon} cls="sm" />`}${t.label}${t.count != null && html`<span class="pill">${t.count}</span>`}</button>`)}<${Glide} at=${value} /></div>`;
}
/** A button that opens a small list of actions. */
export function Menu({ label, icon, kind = '', items, title }) {
  const [open, setOpen] = useState(false);
  const box = useRef(null);
  useEffect(() => {
    if (!open) return undefined;
    const f = (e) => { if (e.type === 'keydown' ? e.key === 'Escape' : !box.current.contains(e.target)) setOpen(false); };
    window.addEventListener('mousedown', f); window.addEventListener('keydown', f);
    return () => { window.removeEventListener('mousedown', f); window.removeEventListener('keydown', f); };
  }, [open]);
  return html`<div class="menu" ref=${box}><button type="button" class=${'btn ' + kind} aria-haspopup="menu" aria-expanded=${open} title=${title} onClick=${() => setOpen(!open)}>${icon && html`<${Icon} n=${icon} cls="sm" />`}${label}<${Icon} n="chevron-down" cls="sm" /></button>
    ${open && html`<div class="menu-l" role="menu">${items.map((it) => html`<button type="button" role="menuitem" onClick=${() => { setOpen(false); it.do(); }}><${Icon} n=${it.icon} />${it.label}</button>`)}</div>`}</div>`;
}
export function Seg({ options, value, onChange }) {
  return html`<div class="seg">${options.map((o) => html`<button class=${value === o.id ? 'on' : ''} aria-pressed=${value === o.id} onClick=${() => onChange(o.id)}>${o.label}</button>`)}<${Glide} at=${value} /></div>`;
}
export function Bar({ value, max = 100, kind, thick }) {
  const p = max ? Math.max(0, Math.min(100, (value / max) * 100)) : 0;
  return html`<div class=${'bar' + (kind ? ' ' + kind : '') + (thick ? ' thick' : '')}><i style=${{ width: p + '%' }}></i></div>`;
}
export function Stat({ k, v, s, icon }) {
  return html`<div class="card stat"><span class="k">${icon && html`<${Icon} n=${icon} cls="sm" />`}${k}</span><span class="v">${typeof v === 'string' || typeof v === 'number' ? html`<${Count} v=${v} />` : v}</span>${s && html`<span class="s">${s}</span>`}</div>`;
}
export function LevelPill({ level, text }) {
  const names = { 1: 'L1 Critical', 2: 'L2 Program', 3: 'L3 Personal', 4: 'L4 Unknown' };
  return level ? html`<span class=${'pill l' + level} title=${text || ''}>${names[level]}</span>` : null;
}
export function StatusPill({ status }) {
  const map = { completed: 'ok', done: 'ok', verified: 'ok', undone: 'info', partially_undone: 'warn', partial: 'warn', interrupted: 'warn', failed: 'bad', 'verify failed': 'bad', running: 'info',
    move: 'ok', renamed: 'warn', ok: 'ok', unchanged: '', skipped: '', blocked: 'bad', conflict: 'bad', invalid: 'bad', duplicate: 'warn', detected: 'ok', confirmed: 'ok', inferred: 'warn', likely: 'warn', possible: '' };
  const label = { partially_undone: 'partly undone', renamed: 'renamed (conflict)' }[status] || status;
  return html`<span class=${'pill ' + (map[status] ?? '')}>${label}</span>`;
}
export function Progress({ job, onCancel }) {
  if (!job || job.status !== 'running') return null;
  const p = job.progress || {};
  const det = p.total > 0;
  return html`<div class="card progress"><div class="row"><${Icon} n="refresh-cw" cls="spin sm" /><b>${job.title}</b><span class="grow muted small ellip">${p.message || ''}</span>
    ${det ? html`<span class="small muted">${Math.round((p.done / p.total) * 100)}%</span>` : p.done ? html`<span class="small muted">${num(p.done)} items</span>` : null}
    ${onCancel && html`<${Btn} size="sm" kind="ghost" onClick=${onCancel}>Cancel</${Btn}>`}</div>
    ${det && html`<${Bar} value=${p.done} max=${p.total} />`}</div>`;
}

/** Path input with a native Browse button (falls back to typing). */
export function PathField({ value, onChange, placeholder = 'Choose a folder…', files, title, disabled }) {
  const browse = async () => {
    try {
      if (files) {
        const r = await post('/api/dialog/files', { title: title || 'Choose a file', multi: false });
        if (r.paths && r.paths[0]) onChange(r.paths[0]);
      } else {
        const r = await post('/api/dialog/folder', { title: title || 'Choose a folder', initial: value || '' });
        if (r.path) onChange(r.path);
      }
    } catch (e) { if (e.status === 501) toast(os('Type the path — the Windows folder picker is only available on Windows.'), 'warn'); else toastError(e); }
  };
  return html`<div class="row grow"><input class="inp grow mono" value=${value || ''} placeholder=${placeholder} disabled=${disabled} onChange=${(e) => onChange(e.target.value.trim())} spellcheck="false" />
    <${Btn} icon="folder-open" onClick=${browse} disabled=${disabled}>Browse</${Btn}></div>`;
}
export async function pickFolder(title, initial) {
  try { const r = await post('/api/dialog/folder', { title, initial: initial || '' }); return r.path || ''; }
  catch (e) { if (e.status === 501) { return prompt(title + ' (type a path):') || ''; } toastError(e); return ''; }
}
export async function pickFiles(title, multi = true, filters) {
  try { const r = await post('/api/dialog/files', { title, multi, filters }); return r.paths || []; }
  catch (e) { if (e.status === 501) { const p = prompt(title + ' (type a path):'); return p ? [p] : []; } toastError(e); return []; }
}
export const reveal = (path) => post('/api/shell/reveal', { path }).catch(toastError);
export const openPath = (path) => post('/api/shell/open', { path }).catch(toastError);

/** Simple table with optional selection, sorting and progressive rendering. */
export function Table({ cols, rows, rowKey = (r, i) => r.id ?? i, sel, onSel, empty, tall, rowClass, limit = 400, group }) {
  const [sort, setSort] = useState(null);
  const [shown, setShown] = useState(limit);
  useEffect(() => setShown(limit), [rows]);
  const sorted = useMemo(() => {
    if (!sort) return rows;
    const c = cols.find((x) => x.key === sort.key);
    const val = c.sortVal || ((r) => r[c.key]);
    return [...rows].sort((a, b) => { const x = val(a), y = val(b); return (x > y ? 1 : x < y ? -1 : 0) * sort.dir; });
  }, [rows, sort]);
  const bodyRef = useRef(null);
  useFlip(bodyRef, sort);
  if (!rows.length) return empty || html`<div class="empty"><p>Nothing to show.</p></div>`;
  const allSel = sel && rows.length > 0 && rows.every((r, i) => sel.has(rowKey(r, i)));
  const toggleAll = () => { const s = new Set(sel); rows.forEach((r, i) => (allSel ? s.delete(rowKey(r, i)) : s.add(rowKey(r, i)))); onSel(s); };
  const toggle = (k) => { const s = new Set(sel); if (s.has(k)) s.delete(k); else s.add(k); onSel(s); };
  let lastGroup = null;
  const body = [];
  sorted.slice(0, shown).forEach((r, i) => {
    const k = rowKey(r, i);
    if (group) {
      const g = group(r);
      if (g && g !== lastGroup) { body.push(html`<tr class="group" key=${'g' + g + i}><td colspan=${cols.length + (sel ? 1 : 0)}>${g}</td></tr>`); lastGroup = g; }
    }
    body.push(html`<tr key=${k} data-k=${k} class=${(sel && sel.has(k) ? 'sel ' : '') + (rowClass ? rowClass(r) : '')}>
      ${sel && html`<td style="width:28px"><input type="checkbox" checked=${sel.has(k)} disabled=${r._noSel} onChange=${() => toggle(k)} /></td>`}
      ${cols.map((c) => html`<td class=${c.cls || ''} style=${c.width ? { width: c.width } : null} title=${c.title ? c.title(r) : undefined}>${c.render ? c.render(r) : r[c.key]}</td>`)}</tr>`);
  });
  return html`<div class=${'tbl-wrap' + (tall ? ' tall' : '')}><table class="tbl"><thead><tr>
      ${sel && html`<th style="width:28px"><input type="checkbox" checked=${allSel} onChange=${toggleAll} /></th>`}
      ${cols.map((c) => html`<th class=${(c.cls || '').replace('path', '') + (c.sort !== false && c.key ? ' sortable' : '')} onClick=${() => c.key && c.sort !== false && setSort((s) => ({ key: c.key, dir: s && s.key === c.key ? -s.dir : (c.desc ? -1 : 1) }))}>${c.label}${sort && sort.key === c.key ? (sort.dir > 0 ? ' ▲' : ' ▼') : ''}</th>`)}
    </tr></thead><tbody ref=${bodyRef}>${body}</tbody></table>
    ${sorted.length > shown && html`<div class="more"><${Btn} size="sm" onClick=${() => setShown(shown + 1000)}>Show ${num(Math.min(1000, sorted.length - shown))} more of ${num(sorted.length - shown)}</${Btn}></div>`}</div>`;
}

export function Spark({ points, height = 34, color = 'var(--accent)' }) {
  if (!points || points.length < 2) return html`<div class="faint tiny">History appears after a few days.</div>`;
  const max = Math.max(...points), min = Math.min(...points);
  const w = 200, span = max - min || 1;
  const d = points.map((p, i) => `${(i / (points.length - 1)) * w},${height - 2 - ((p - min) / span) * (height - 4)}`).join(' ');
  return html`<svg class="spark" viewBox=${`0 0 ${w} ${height}`} preserveAspectRatio="none"><polyline points=${d} fill="none" stroke=${color} stroke-width="1.6" vector-effect="non-scaling-stroke" /></svg>`;
}

export function useLoad(fn, deps = []) {
  const [data, setData] = useState(null);
  const [err, setErr] = useState(null);
  const [loading, setLoading] = useState(true);
  const reload = useCallback(async () => {
    setLoading(true);
    try { setData(await fn()); setErr(null); } catch (e) { setErr(e); } finally { setLoading(false); }
  }, deps);
  useEffect(() => { reload(); }, [reload]);
  return { data, err, loading, reload, setData };
}

/** Grey shapes where the page will be, instead of a blank screen. */
export function Loading({ rows }) {
  if (rows) return html`<div class="skel" role="status" aria-label="Loading">${Array.from({ length: rows }, (_, i) => html`<i style=${{ width: [92, 74, 84, 62, 78][i % 5] + '%' }}></i>`)}</div>`;
  return html`<div class="skel page" role="status" aria-label="Loading"><i class="t"></i><div class="kpi-row">${[1, 2, 3, 4].map(() => html`<b></b>`)}</div><div class="grid g3"><b class="big span2"></b><b class="big"></b></div></div>`;
}
export function ErrorBox({ err, retry }) { return html`<${Banner} kind="bad" title="Something went wrong" actions=${retry && html`<${Btn} onClick=${retry}>Retry</${Btn}>`}>${err && err.message}</${Banner}>`; }

/** Asks for Level 2 / Level 4 acknowledgement when needed. */
export async function safetyAck(needsL2, needsL4, what) {
  let ack2 = false, ack4 = false;
  if (needsL2) {
    ack2 = await confirmBox({ title: 'Level 2 — installed program files', level: 2, confirmText: 'I understand, continue',
      body: html`<p>${what} includes files that belong to installed software. Changing them can stop a program from working. Jarvis recommends using the program's official uninstaller instead.</p>`,
      typed: 'I UNDERSTAND' });
    if (!ack2) return null;
  }
  if (needsL4) {
    ack4 = await confirmBox({ title: 'Level 4 — unrecognised location', level: 4, confirmText: 'Continue',
      body: html`<p>${what} includes items in locations Jarvis can't confirm are personal. They might be used by other software.</p>`,
      checkbox: 'I have checked these items and want to continue' });
    if (!ack4) return null;
  }
  return { ackLevel2: ack2, ackLevel4: ack4 };
}

/** Undo an operation from anywhere, with confirmation. */
export async function undoOperation(op, after) {
  const ok = await confirmBox({ title: 'Undo this operation?', confirmText: 'Undo',
    body: html`<p><b>${op.title}</b></p><p class="muted">Files are moved back to their original locations. If another file now occupies a location, that item is skipped — nothing is overwritten.</p>` });
  if (!ok) return;
  try {
    const r = await runJob(post(`/api/history/${op.id}/undo`));
    toast(`Undo finished: ${r.restored} restored${r.skipped ? `, ${r.skipped} skipped` : ''}${r.failed ? `, ${r.failed} failed` : ''}.`, r.failed ? 'warn' : 'ok', 8000);
    if (after) after(r);
  } catch (e) { toastError(e); }
}

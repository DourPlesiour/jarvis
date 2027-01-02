// Jarvis desktop shell: navigation, theme, global search and routing.
import { html, isMac, os, render, useState, useEffect, useRef, Icon, Btn, Toasts, Modals, get, post, put, del, setToken, getToken, toastError, toast, confirmBox, setSound, ago, Glide, fly, setCalm } from './core.js';
import { Dashboard } from './pages/dashboard.js';
import { Organizer } from './pages/organizer.js';
import { Renamer } from './pages/renamer.js';
import { Cleanup } from './pages/cleanup.js';
import { Storage } from './pages/storage.js';
import { Inventory } from './pages/inventory.js';
import { Startup } from './pages/startup.js';
import { Plugins } from './pages/plugins.js';
import { Transfer } from './pages/transfer.js';
import { Launcher } from './pages/launcher.js';
import { Backup } from './pages/backup.js';
import { History } from './pages/history.js';
import { Safety } from './pages/safety.js';
import { Settings } from './pages/settings.js';
import { Finance } from './pages/finance.js';
import { Work } from './pages/work.js';
import { Monitor } from './pages/monitor.js';
import { Library } from './pages/library.js';
import { Extensions } from './pages/extensions.js';
import { Breaks, BreakOverlay } from './pages/breaks.js';
import { Sound } from './pages/sound.js';
import { Devices } from './pages/devices.js';
import { Power, PowerOverlay } from './pages/power.js';
import { Wallpaper } from './pages/wallpaper.js';
import { Tray } from './pages/tray.js';
import { TimerChip } from './work-ui.js';

// Ten places in the menu; related pages share one as tabs. Every page keeps
// its own address, so old links and search results still work.
export const SECTIONS = [
  { id: 'dashboard', label: 'Dashboard', icon: 'layout-dashboard' }, { id: 'finance', label: 'Finance', icon: 'wallet' }, { id: 'work', label: 'Work', icon: 'list-checks' },
  { id: 'library', label: 'Library', icon: 'library' }, { id: 'files', label: 'Files', icon: 'folder' }, { id: 'pc', label: os('This PC'), icon: 'monitor' }, { id: 'control', label: 'Control', icon: 'sliders-horizontal' }, { id: 'tools', label: 'Tools', icon: 'wrench' },
  { id: 'safe', label: 'Safety', icon: 'shield-check' }, { id: 'settings', label: 'Settings', icon: 'settings' },
].filter((s) => !(isMac && s.id === 'control'));
const winOnly = { startup: 1, plugins: 1, sound: 1, devices: 1, power: 1, wallpaper: 1, tray: 1 }; // macOS manages these itself
export const PAGES = [
  { id: 'dashboard', label: 'Dashboard', icon: 'layout-dashboard', C: Dashboard },
  { id: 'finance', label: 'Finance', icon: 'wallet', C: Finance },
  { id: 'work', label: 'Work', icon: 'list-checks', C: Work },
  { id: 'library', label: 'Library', icon: 'library', C: Library },
  { id: 'organizer', label: 'Organise', find: 'file organizer', icon: 'folder-tree', C: Organizer, in: 'files' },
  { id: 'renamer', label: 'Rename', find: 'bulk renamer', icon: 'text-cursor-input', C: Renamer, in: 'files' },
  { id: 'extensions', label: 'Extensions', find: 'extension changer', icon: 'file-type', C: Extensions, in: 'files' },
  { id: 'cleanup', label: 'Clean up', find: 'cleanup center', icon: 'sparkles', C: Cleanup, in: 'files' },
  { id: 'storage', label: 'Storage', find: 'storage analyzer', icon: 'hard-drive', C: Storage, in: 'files' },
  { id: 'monitor', label: 'Live monitor', icon: 'activity', C: Monitor, in: 'pc' },
  { id: 'inventory', label: 'Apps', find: 'pc inventory', icon: 'package', C: Inventory, in: 'pc' },
  { id: 'startup', label: 'Startup', find: 'startup manager', icon: 'rocket', C: Startup, in: 'pc' },
  { id: 'plugins', label: 'Plug-ins', find: 'plugin manager', icon: 'puzzle', C: Plugins, in: 'pc' },
  { id: 'sound', label: 'Sound', find: 'speakers headphones volume bass equalizer microphone', icon: 'volume-2', C: Sound, in: 'control' },
  { id: 'devices', label: 'Devices', find: 'usb bluetooth camera motherboard brightness', icon: 'usb', C: Devices, in: 'control' },
  { id: 'wallpaper', label: 'Wallpaper', find: 'wallpaper engine desktop background picture', icon: 'image', C: Wallpaper, in: 'control' },
  { id: 'tray', label: 'Tray', find: 'tray icons background apps running', icon: 'layers', C: Tray, in: 'control' },
  { id: 'power', label: 'Power', find: 'shut down restart sleep wake schedule turn off', icon: 'power', C: Power, in: 'control' },
  { id: 'breaks', label: 'Breaks', find: 'eye break reminder', icon: 'eye', C: Breaks, in: 'tools' },
  { id: 'transfer', label: 'Phone', find: 'wireless transfer', icon: 'wifi', C: Transfer, in: 'tools' },
  { id: 'launcher', label: 'Launcher', find: 'quick launcher', icon: 'zap', C: Launcher, in: 'tools' },
  { id: 'backup', label: 'Backup', find: 'backup & restore', icon: 'archive', C: Backup, in: 'safe' },
  { id: 'history', label: 'History', find: 'history & undo', icon: 'history', C: History, in: 'safe' },
  { id: 'safety', label: 'Guard', find: 'safety guard', icon: 'shield-check', C: Safety, in: 'safe' },
  { id: 'settings', label: 'Settings', icon: 'settings', C: Settings },
].filter((p) => !(isMac && winOnly[p.id]));
const last = {}; // the tab you used last in each section
const openSection = (id) => nav(last[id] || (PAGES.find((p) => (p.in || p.id) === id) || PAGES[0]).id);

// --- token handling: the window opens /#<token>; keep it for reloads
(function initToken() {
  const h = location.hash.slice(1);
  if (h && !h.startsWith('/') && h.length >= 32) {
    sessionStorage.setItem('jarvis.token', h);
    setToken(h);
    history.replaceState(null, '', '#/dashboard');
  } else {
    setToken(sessionStorage.getItem('jarvis.token') || '');
  }
})();

function currentPage() {
  const m = location.hash.match(/^#\/([a-z]+)/);
  return m && PAGES.some((p) => p.id === m[1]) ? m[1] : 'dashboard';
}

export const nav = (id) => { location.hash = '#/' + id; };
window.jarvisNavigate = nav;

const media = window.matchMedia('(prefers-color-scheme: dark)');
function applyTheme(theme) {
  const dark = theme === 'dark' || (theme === 'system' && media.matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  post('/api/window/theme', { dark }).catch(() => {});
}

const TIPS = ['spent 500 on lunch', 'how much did I spend last month', '100 usd to bdt', 'remind me to send the invoice friday', 'who owes me money', 'why is my pc slow'];

/** Answer card for a sentence Jarvis understood. */
function Answer({ a, onDo, onOpen, busy }) {
  return html`<div class="answer" role="status"><div class="h"><span class="ico"><${Icon} n=${a.icon || 'sparkles'} /></span>
      <div class="grow"><b class="t">${a.title}</b>${a.detail && html`<span class="muted small">${a.detail}</span>`}</div>
      ${a.do ? html`<${Btn} kind="primary" busy=${busy} onClick=${onDo}>${a.do.label}</${Btn}>` : a.page && html`<${Btn} onClick=${onOpen}>Open</${Btn}>`}</div>
    ${a.rows && html`<dl>${a.rows.map((r) => html`<dt class="ellip">${r.label}</dt><dd>${r.value}</dd>`)}</dl>`}</div>`;
}

function Palette({ close, start = '' }) {
  const [q, setQ] = useState(start);
  const [hits, setHits] = useState([]);
  const [answer, setAnswer] = useState(null);
  const [busy, setBusy] = useState(false);
  const [i, setI] = useState(0);
  const inp = useRef(null);
  useEffect(() => { if (inp.current) { inp.current.focus(); inp.current.setSelectionRange(start.length, start.length); } }, []);
  useEffect(() => {
    let live = true;
    setAnswer(null); // never leave a button on screen that belongs to older text
    const t = setTimeout(async () => {
      const pages = PAGES.filter((p) => !q || (p.label + ' ' + (p.find || '')).toLowerCase().includes(q.toLowerCase())).map((p) => ({ kind: 'page', title: p.label, page: p.id, icon: p.icon }));
      let more = [], ans = null;
      if (q.trim().length >= 2) {
        const e = encodeURIComponent(q.trim());
        [ans, more] = await Promise.all([get('/api/ask?q=' + e).catch(() => null), get('/api/search?q=' + e).catch(() => [])]);
      }
      if (live) { setAnswer(ans && ans.kind ? ans : null); setHits([...pages, ...more]); setI(ans && ans.kind ? -1 : 0); }
    }, 140);
    return () => { live = false; clearTimeout(t); };
  }, [q]);
  const act = async () => {
    if (!answer || busy) return;
    if (!answer.do) { if (answer.page) { close(); nav(answer.page); } return; }
    setBusy(true);
    const d = answer.do;
    try {
      try { await post(d.url, d.body); }
      catch (e) {
        if (!(e.status === 409 && e.data && e.data.confirm)) throw e;
        if (!(await confirmBox({ title: 'Add it anyway?', body: e.message, confirmText: 'Add anyway' }))) return;
        await post(d.url, { ...d.body, force: true });
      }
      fly(d.url.includes('/finance') ? 'finance' : 'work', d.url.includes('/finance') ? 'banknote' : 'list-checks'); toast(d.done, 'ok', 3000); window.dispatchEvent(new Event('jarvis:changed')); close();
    } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  const go = async (h) => {
    close();
    if (h.kind === 'launcher') { try { await post(`/api/launcher/${h.id}/launch`); toast('Opened ' + h.title, 'ok'); } catch (e) { toastError(e); } return; }
    nav(h.page === 'library' ? 'library?open=' + h.id : h.page);
  };
  const iconFor = { page: null, launcher: 'zap', app: 'package', plugin: 'puzzle', history: 'history', recording: 'mic', invoice: 'receipt', transaction: 'banknote', contact: 'users', bill: 'file-text', prompt: 'sparkles', skill: 'wand-sparkles', snippet: 'code', note: 'file-text', link: 'link-2' };
  return html`<div class="palette" onMouseDown=${(e) => e.target === e.currentTarget && close()}>
    <div class="box" role="dialog" aria-label="Ask Jarvis"><input ref=${inp} value=${q} aria-label="Ask or search" placeholder="Ask, add or find anything" spellcheck="false"
      onInput=${(e) => setQ(e.target.value)} onKeyDown=${(e) => {
        if (e.key === 'Escape') close();
        else if (e.key === 'ArrowDown') { e.preventDefault(); setI(Math.min(hits.length - 1, i + 1)); }
        else if (e.key === 'ArrowUp') { e.preventDefault(); setI(Math.max(answer ? -1 : 0, i - 1)); }
        else if (e.key === 'Enter') { if (answer && i < 0) act(); else if (hits[i]) go(hits[i]); }
      }} />
    ${!q && html`<div class="tips">${TIPS.map((t) => html`<button class="chip-b" onClick=${() => { setQ(t); inp.current.focus(); }}>${t}</button>`)}</div>`}
    ${answer && html`<${Answer} a=${answer} busy=${busy} onDo=${act} onOpen=${act} />`}
    ${(hits.length > 0 || !answer) && html`<ul>${hits.length === 0 ? html`<li class="faint">Nothing found. Try “spent 500 on lunch” or “income last month”.</li>` : hits.map((h, k) => html`<li class=${k === i ? 'on' : ''} onMouseEnter=${() => setI(k)} onClick=${() => go(h)}>
      <${Icon} n=${h.icon || iconFor[h.kind] || 'search'} /><div class="grow" style="min-width:0"><div class="ellip">${h.title}</div>${h.detail && html`<div class="faint tiny ellip">${h.detail}</div>`}</div><span class="faint tiny">${h.kind === 'page' ? 'page' : h.kind}</span></li>`)}</ul>`}</div></div>`;
}

/** The + button opens sideways into the four things you add most. */
function Add({ onTask }) {
  const [open, setOpen] = useState(false);
  const box = useRef(null);
  useEffect(() => {
    if (!open) return undefined;
    const f = (e) => { if (e.type === 'keydown' ? e.key === 'Escape' : !box.current.contains(e.target)) setOpen(false); };
    window.addEventListener('mousedown', f); window.addEventListener('keydown', f);
    return () => { window.removeEventListener('mousedown', f); window.removeEventListener('keydown', f); };
  }, [open]);
  const go = (f) => () => { setOpen(false); f(); };
  const items = [['arrow-up-right', 'Expense', () => nav('finance/dashboard?add=expense')], ['arrow-down-left', 'Income', () => nav('finance/dashboard?add=income')], ['list-checks', 'Task', onTask], ['file-text', 'Note', () => nav('library?add=note')]];
  return html`<div class=${'xadd' + (open ? ' open' : '')} ref=${box}><div class="xadd-l" inert=${!open}><div>${items.map(([ic, l, f]) => html`<${Btn} kind="ghost" icon=${ic} onClick=${go(f)}>${l}</${Btn}>`)}</div></div>
    <button type="button" class="btn primary icon" aria-expanded=${open} aria-label="Add" title="Add" onClick=${() => setOpen(!open)}><${Icon} n="plus" cls="sm" /></button></div>`;
}

/** Notifications Jarvis sent while it was open. */
function Bell() {
  const [list, setList] = useState([]);
  const [open, setOpen] = useState(false);
  const [seen, setSeen] = useState(0);
  const newest = useRef(-1);
  const box = useRef(null);
  useEffect(() => {
    const load = async () => {
      try {
        const r = await get('/api/notes');
        const top = r.notes.length ? r.notes[0].id : 0;
        if (newest.current >= 0 && document.hasFocus()) for (const n of r.notes.filter((x) => x.id > newest.current).reverse()) toast(n.title + (n.text ? ': ' + n.text : ''), 'info', 6000);
        newest.current = top; setList(r.notes);
      } catch (_) { /* try again later */ }
    };
    load(); const t = setInterval(load, 4000);
    return () => clearInterval(t);
  }, []);
  useEffect(() => { if (!open) return undefined; const f = (e) => { if (!box.current.contains(e.target)) setOpen(false); }; window.addEventListener('mousedown', f); return () => window.removeEventListener('mousedown', f); }, [open]);
  const fresh = list.filter((n) => n.id > seen).length;
  return html`<div class="menu" ref=${box}><button class="btn ghost icon bell" title="Notifications" aria-label=${fresh ? `${fresh} new notifications` : 'Notifications'} onClick=${() => { setOpen(!open); setSeen(list.length ? list[0].id : 0); }}><${Icon} n="bell" cls="sm" />${fresh > 0 && html`<i>${fresh > 9 ? '9+' : fresh}</i>`}</button>
    ${open && html`<div class="menu-l notes"><div class="row"><b class="grow">Notifications</b>${list.length > 0 && html`<a class="small" onClick=${async () => { await fetchDelete(); setList([]); }}>Clear</a>`}</div>
      ${list.length ? list.map((n) => html`<div class="note"><b>${n.title}</b>${n.text && html`<p>${n.text}</p>`}<span class="faint tiny">${ago(n.at)}</span></div>`) : html`<p class="muted small">Nothing new.</p>`}</div>`}</div>`;
}
const fetchDelete = () => del('/api/notes').catch(toastError);

function App() {
  const [page, setPage] = useState(currentPage());
  const [boot, setBoot] = useState(null);
  const [err, setErr] = useState(null);
  const [palette, setPalette] = useState(false);
  const [collapsed, setCollapsed] = useState(false);
  const [pending, setPending] = useState(0);
  useEffect(() => {
    const onHash = () => setPage(currentPage());
    window.addEventListener('hashchange', onHash);
    const onKey = (e) => { if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); setPalette(true); } };
    window.addEventListener('keydown', onKey);
    return () => { window.removeEventListener('hashchange', onHash); window.removeEventListener('keydown', onKey); };
  }, []);
  const loadBoot = async () => {
    try {
      const b = await get('/api/bootstrap');
      setBoot(b); applyTheme(b.settings.theme); setSound(b.settings.alerts); setCalm(b.settings.calm); setCollapsed(!!b.settings.sidebarCollapsed);
      for (const n of b.notices || []) toast(n.message, n.level === 'error' ? 'bad' : n.level, 15000);
    } catch (e) { setErr(e); }
  };
  useEffect(() => { loadBoot(); }, []);
  useEffect(() => {
    const f = () => boot && applyTheme(boot.settings.theme);
    media.addEventListener('change', f);
    return () => media.removeEventListener('change', f);
  }, [boot]);
  // badge for pending phone transfers
  useEffect(() => {
    const t = setInterval(async () => {
      try { const s = await get('/api/transfer/status'); setPending((s.pending || []).length); } catch (_) {}
    }, 3000);
    return () => clearInterval(t);
  }, []);
  const P = PAGES.find((p) => p.id === page) || PAGES[0];
  const spot = useRef({ page, dir: 'fwd' }); // pages slide the way you move through the menu
  if (spot.current.page !== page) spot.current = { page, dir: PAGES.findIndex((p) => p.id === page) > PAGES.findIndex((p) => p.id === spot.current.page) ? 'fwd' : 'back' };
  useEffect(() => { document.title = P.label + ' — Jarvis'; }, [P]);
  if (err) return html`<div class="content"><div class="banner bad"><${Icon} n="octagon-x" /><div class="grow"><b>Jarvis can't reach its engine</b><p class="muted">${err.message}. Close and reopen Jarvis. If this keeps happening, see the log folder in %LOCALAPPDATA%\\Jarvis\\Logs.</p></div></div></div>`;
  if (!boot) return html`<div class="splash"><img src="/icon-256.png" alt="" /><b>Jarvis</b></div>`;
  const toggleSidebar = async () => {
    const v = !collapsed; setCollapsed(v);
    try { const s = await get('/api/settings'); await put('/api/settings', { ...s, sidebarCollapsed: v }); } catch (_) {}
  };
  const dark = document.documentElement.dataset.theme === 'dark';
  const switchTheme = async () => {
    const theme = dark ? 'light' : 'dark';
    applyTheme(theme); setBoot({ ...boot, settings: { ...boot.settings, theme } });
    try { const s = await get('/api/settings'); await put('/api/settings', { ...s, theme }); } catch (e) { toastError(e); }
  };
  const ctx = { boot, reloadBoot: loadBoot, applyTheme, nav };
  const sec = P.in || P.id;
  last[sec] = P.id;
  const tabs = PAGES.filter((p) => p.in && p.in === P.in);
  return html`<div class=${'shell' + (collapsed ? ' collapsed' : '')}>
    <aside class="sidebar">
      <div class="brand"><img src="/icon.png" alt="" /><div class="txt"><b>Jarvis</b></div></div>
      <nav class="nav" aria-label="Main">${SECTIONS.map((p) => html`<button data-nav=${p.id} class=${sec === p.id ? 'on' : ''} aria-current=${sec === p.id ? 'page' : undefined} title=${p.label} onClick=${() => openSection(p.id)}><${Icon} n=${p.icon} /><span class="lbl">${p.label}</span>${p.id === 'tools' && pending > 0 && html`<span class="badge">${pending}</span>`}</button>`)}<${Glide} at=${sec + collapsed} /></nav>
      <div class="side-foot"><${Btn} kind="ghost" icon=${collapsed ? 'panel-left-open' : 'panel-left-close'} title=${collapsed ? 'Expand menu' : 'Collapse menu'} onClick=${toggleSidebar} /></div>
    </aside>
    <div class="main">
      <header class="topbar">
        <button class="searchbox" onClick=${() => setPalette(true)}><${Icon} n="sparkles" /><span>Ask, add or find anything</span><span class="kbd">Ctrl K</span></button>
        <div class="grow"></div>
        <${TimerChip} nav=${nav} />
        ${!boot.settings.safetyLock && html`<span class="pill warn" title="Permanent Safety Lock is off until Jarvis restarts"><${Icon} n="lock-open" cls="sm" /> Safety Lock off</span>`}
        ${boot.settings.offlineMode && html`<span class="pill info" title="Jarvis never uses the internet"><${Icon} n="shield" cls="sm" /> Offline</span>`}
        <${Add} onTask=${() => setPalette('task: ')} />
        <${Bell} />
        <${Btn} kind="ghost" icon=${dark ? 'sun' : 'moon'} title=${dark ? 'Light theme' : 'Dark theme'} onClick=${switchTheme} />
      </header>
      <main class="content">${tabs.length > 0 && html`<nav class="subnav" aria-label=${sec}>${tabs.map((p) => html`<button class=${p.id === page ? 'on' : ''} aria-current=${p.id === page ? 'page' : undefined} onClick=${() => nav(p.id)}><${Icon} n=${p.icon} cls="sm" />${p.label}${p.id === 'transfer' && pending > 0 && html`<span class="badge">${pending}</span>`}</button>`)}<${Glide} at=${page} /></nav>`}
        <div key=${page} class=${'pg ' + spot.current.dir}><${P.C} ctx=${ctx} /></div></main>
    </div>
    ${palette && html`<${Palette} start=${palette === true ? '' : palette} close=${() => setPalette(false)} />`}
    <${Modals} /><${Toasts} /><${BreakOverlay} />${!isMac && html`<${PowerOverlay} />`}
  </div>`;
}

render(html`<${App} />`, document.getElementById('root'));

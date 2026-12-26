// Jarvis desktop shell: navigation, theme, global search and routing.
import { html, render, useState, useEffect, useRef, Icon, Btn, Toasts, Modals, get, post, put, setToken, getToken, toastError, toast } from './core.js';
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

export const PAGES = [
  { id: 'dashboard', label: 'Dashboard', icon: 'layout-dashboard', C: Dashboard, grp: 'Overview' },
  { id: 'finance', label: 'Finance', icon: 'wallet', C: Finance, grp: 'Finance' },
  { id: 'organizer', label: 'File Organizer', icon: 'folder-tree', C: Organizer, grp: 'Files' },
  { id: 'renamer', label: 'Bulk Renamer', icon: 'text-cursor-input', C: Renamer, grp: 'Files' },
  { id: 'cleanup', label: 'Cleanup Center', icon: 'sparkles', C: Cleanup, grp: 'Files' },
  { id: 'storage', label: 'Storage Analyzer', icon: 'hard-drive', C: Storage, grp: 'Files' },
  { id: 'inventory', label: 'PC Inventory', icon: 'package', C: Inventory, grp: 'System' },
  { id: 'startup', label: 'Startup Manager', icon: 'rocket', C: Startup, grp: 'System' },
  { id: 'plugins', label: 'Plugin Manager', icon: 'puzzle', C: Plugins, grp: 'Creative' },
  { id: 'transfer', label: 'Wireless Transfer', icon: 'wifi', C: Transfer, grp: 'Creative' },
  { id: 'launcher', label: 'Quick Launcher', icon: 'zap', C: Launcher, grp: 'Tools' },
  { id: 'backup', label: 'Backup & Restore', icon: 'archive', C: Backup, grp: 'Tools' },
  { id: 'history', label: 'History & Undo', icon: 'history', C: History, grp: 'Tools' },
  { id: 'safety', label: 'Safety Guard', icon: 'shield-check', C: Safety, grp: 'Protection' },
  { id: 'settings', label: 'Settings', icon: 'settings', C: Settings, grp: 'Protection' },
];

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

function Palette({ close }) {
  const [q, setQ] = useState('');
  const [hits, setHits] = useState([]);
  const [i, setI] = useState(0);
  const inp = useRef(null);
  useEffect(() => { inp.current && inp.current.focus(); }, []);
  useEffect(() => {
    let live = true;
    const t = setTimeout(async () => {
      const pages = PAGES.filter((p) => !q || p.label.toLowerCase().includes(q.toLowerCase())).map((p) => ({ kind: 'page', title: p.label, page: p.id, icon: p.icon }));
      let more = [];
      if (q.length >= 2) { try { more = await get('/api/search?q=' + encodeURIComponent(q)); } catch (_) {} }
      if (live) { setHits([...pages, ...more]); setI(0); }
    }, 120);
    return () => { live = false; clearTimeout(t); };
  }, [q]);
  const go = async (h) => {
    close();
    if (h.kind === 'launcher') { try { await post(`/api/launcher/${h.id}/launch`); toast('Opened ' + h.title, 'ok'); } catch (e) { toastError(e); } return; }
    nav(h.page);
  };
  const iconFor = { page: null, launcher: 'zap', app: 'package', plugin: 'puzzle', history: 'history', recording: 'mic', invoice: 'receipt', transaction: 'banknote', contact: 'users', bill: 'file-text' };
  return html`<div class="palette" onMouseDown=${(e) => e.target === e.currentTarget && close()}>
    <div class="box"><input ref=${inp} value=${q} placeholder="Search pages, apps, plug-ins, history, recordings, shortcuts, finance…"
      onInput=${(e) => setQ(e.target.value)} onKeyDown=${(e) => {
        if (e.key === 'Escape') close();
        else if (e.key === 'ArrowDown') { e.preventDefault(); setI(Math.min(hits.length - 1, i + 1)); }
        else if (e.key === 'ArrowUp') { e.preventDefault(); setI(Math.max(0, i - 1)); }
        else if (e.key === 'Enter' && hits[i]) go(hits[i]);
      }} />
    <ul>${hits.length === 0 ? html`<li class="faint">No matches</li>` : hits.map((h, k) => html`<li class=${k === i ? 'on' : ''} onMouseEnter=${() => setI(k)} onClick=${() => go(h)}>
      <${Icon} n=${h.icon || iconFor[h.kind] || 'search'} /><div class="grow" style="min-width:0"><div class="ellip">${h.title}</div>${h.detail && html`<div class="faint tiny ellip">${h.detail}</div>`}</div><span class="k">${h.kind === 'page' ? 'go to' : h.kind === 'launcher' ? 'open' : h.kind}</span></li>`)}</ul></div></div>`;
}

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
      setBoot(b); applyTheme(b.settings.theme); setCollapsed(!!b.settings.sidebarCollapsed);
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
  useEffect(() => { document.title = P.label + ' — Jarvis'; }, [P]);
  if (err) return html`<div class="content"><div class="banner bad"><${Icon} n="octagon-x" /><div class="grow"><b>Jarvis can't reach its engine</b><p class="muted">${err.message}. Close and reopen Jarvis. If this keeps happening, see the log folder in %LOCALAPPDATA%\\Jarvis\\Logs.</p></div></div></div>`;
  if (!boot) return html`<div class="empty" style="margin-top:30vh"><${Icon} n="refresh-cw" cls="spin" /><p>Starting Jarvis…</p></div>`;
  const toggleSidebar = async () => {
    const v = !collapsed; setCollapsed(v);
    try { const s = await get('/api/settings'); await put('/api/settings', { ...s, sidebarCollapsed: v }); } catch (_) {}
  };
  const ctx = { boot, reloadBoot: loadBoot, applyTheme, nav };
  let lastGrp = '';
  return html`<div class=${'shell' + (collapsed ? ' collapsed' : '')}>
    <aside class="sidebar">
      <div class="brand"><img src="/icon.png" alt="" /><div class="txt"><b>Jarvis</b><small>PC Control Center</small></div></div>
      <nav class="nav">${PAGES.map((p) => {
        const g = p.grp !== lastGrp ? html`<div class="grp">${p.grp}</div>` : null; lastGrp = p.grp;
        return html`${g}<button class=${page === p.id ? 'on' : ''} title=${p.label} onClick=${() => nav(p.id)}><${Icon} n=${p.icon} /><span class="lbl">${p.label}</span>${p.id === 'transfer' && pending > 0 && html`<span class="badge">${pending}</span>`}</button>`;
      })}</nav>
      <div class="side-foot"><${Btn} kind="ghost" icon=${collapsed ? 'panel-left-open' : 'panel-left-close'} title=${collapsed ? 'Expand menu' : 'Collapse menu'} onClick=${toggleSidebar} /></div>
    </aside>
    <div class="main">
      <header class="topbar">
        <div class="searchbox" onClick=${() => setPalette(true)} role="button" tabindex="0"><${Icon} n="search" /><span>Search Jarvis…</span><span class="kbd">Ctrl K</span></div>
        <div class="grow"></div>
        ${!boot.settings.safetyLock && html`<span class="pill warn" title="Permanent Safety Lock is off until Jarvis restarts"><${Icon} n="lock-open" cls="sm" /> Safety Lock off</span>`}
        <${Btn} kind="ghost" icon="shield-check" title="Safety Guard" onClick=${() => nav('safety')} />
        <${Btn} kind="ghost" icon="settings" title="Settings" onClick=${() => nav('settings')} />
      </header>
      <main class="content" key=${page}><${P.C} ctx=${ctx} /></main>
    </div>
    ${palette && html`<${Palette} close=${() => setPalette(false)} />`}
    <${Modals} /><${Toasts} />
  </div>`;
}

render(html`<${App} />`, document.getElementById('root'));

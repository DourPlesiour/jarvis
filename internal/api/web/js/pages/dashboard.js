// Dashboard: the health score and what to do about it, then money, work and files.
import { html, useState, useEffect, Page, Card, Btn, Icon, Bar, Empty, Loading, ErrorBox, StatusPill, useLoad, get, post, bytes, num, ago, toast, toastError, undoOperation } from '../core.js';
import { useWork, TaskRow, QuickTask, hm } from '../work-ui.js';
import { TimerCard } from './work.js';
import { money } from './finance/fcore.js';

const hello = () => { const h = new Date().getHours(); return h < 5 ? 'Good night' : h < 12 ? 'Good morning' : h < 18 ? 'Good afternoon' : 'Good evening'; };
const tone = (p) => (p >= 0.75 ? 'var(--ok)' : p >= 0.5 ? 'var(--warn)' : 'var(--bad)');

function Ring({ r }) {
  const c = 2 * Math.PI * 44;
  return html`<div class="ring" style=${{ '--rc': tone(r.score / 100) }} role="img" aria-label=${`PC health ${r.score} of 100, ${r.grade}`}><svg viewBox="0 0 100 100"><circle class="t" cx="50" cy="50" r="44" /><circle class="v" cx="50" cy="50" r="44" stroke-dasharray=${c} stroke-dashoffset=${c * (1 - r.score / 100)} /></svg>
    <div class="n"><b>${r.score}</b><span>${r.grade}</span></div></div>`;
}

function Brief({ r, nav }) {
  const [all, setAll] = useState(false);
  const list = all ? r.actions : r.actions.slice(0, 4);
  return html`<div class="brief"><div><${Ring} r=${r} />
      <div class="parts">${r.parts.map((p) => html`<div title=${p.detail}><span>${p.label}</span><${Bar} value=${p.score} max=${p.max} kind=${p.score / p.max >= 0.75 ? 'ok' : p.score / p.max >= 0.5 ? 'warn' : 'bad'} /></div>`)}</div></div>
    <div>${list.length ? html`<ul class="todo">${list.map((a) => html`<li key=${a.key}><span class=${'ti ' + a.level}><${Icon} n=${a.icon} /></span><div class="grow"><b>${a.title}</b>${a.detail && html`<div class="d">${a.detail}</div>`}</div>${a.button && html`<${Btn} size="sm" onClick=${() => nav(a.page)}>${a.button}</${Btn}>`}</li>`)}</ul>
        ${r.actions.length > 4 && html`<a class="small" onClick=${() => setAll(!all)}>${all ? 'Show less' : `Show ${r.actions.length - 4} more`}</a>`}`
      : html`<${Empty} icon="circle-check" title="Nothing needs you">Storage, backups, memory and money all look fine.</${Empty}>`}</div></div>`;
}

function Money({ nav }) {
  const [d, setD] = useState(null);
  const load = async () => {
    try {
      const [b, f] = await Promise.all([get('/api/finance/dashboard?env=all'), get('/api/finance/forecast?env=all&days=60')]);
      setD(b.balances.length ? { k: Object.fromEntries(b.kpis.map((x) => [x.key, x])), f } : { none: true });
    } catch (e) { setD(e.status === 423 ? { locked: true } : null); }
  };
  useEffect(() => { load(); window.addEventListener('jarvis:changed', load); return () => window.removeEventListener('jarvis:changed', load); }, []);
  if (!d || d.none) return null;
  if (d.locked) return html`<div class="card row mt"><${Icon} n="lock" cls="faint" /><span class="grow muted">Finance is locked, so figures are hidden.</span><${Btn} size="sm" onClick=${() => nav('finance')}>Unlock</${Btn}></div>`;
  const { k, f } = d;
  const cell = (label, v, cur, s, page, cls) => html`<button onClick=${() => nav(page)}><span class="k">${label}</span><span class=${'v ellip ' + (cls || '')}>${money(v, cur)}</span><span class="s ellip">${s}</span></button>`;
  const vs = (x) => (x.prev ? `${x.value >= x.prev ? '+' : '−'}${Math.round(Math.abs((x.value - x.prev) / x.prev) * 100)}% on the period before` : 'This month');
  const lo = Math.min(0, ...f.points.map((p) => p.expected)), hi = Math.max(1, ...f.points.map((p) => p.expected));
  const line = f.points.map((p, i) => `${(i / (f.points.length - 1)) * 200},${38 - ((p.expected - lo) / (hi - lo)) * 34}`).join(' ');
  return html`<section class="card strip mt" aria-label="Money">
    ${cell('Cash', k.balance.value, k.balance.currency, 'In all accounts', 'finance/accounts')}
    ${cell('Received', k.income.value, k.income.currency, vs(k.income), 'finance/transactions?kind=income')}
    ${cell('Spent', k.expense.value, k.expense.currency, vs(k.expense), 'finance/transactions?kind=expense')}
    ${cell('Owed to you', k.receivables.value, k.receivables.currency, 'Unpaid invoices', 'finance/invoices?status=open')}
    <button onClick=${() => nav('finance')} title="Expected cash over the next 60 days"><span class="k">Next 60 days</span><svg viewBox="0 0 200 40" preserveAspectRatio="none" style="width:100%;height:26px;display:block" aria-hidden="true"><polyline points=${line} fill="none" stroke=${f.negativeOn ? 'var(--bad)' : 'var(--accent)'} stroke-width="2" vector-effect="non-scaling-stroke" /></svg>
      <span class=${'s ' + (f.negativeOn ? 'bad' : '')}>${f.negativeOn ? 'Runs out around ' + new Date(f.negativeOn).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' }) : 'Lowest ' + money(f.lowest, f.currency)}</span></button>
  </section>`;
}

function driveNote(x) {
  const f = x.forecast;
  if (!f || !f.known) return 'Learning how fast it fills';
  if (f.daysLeft < 0) return 'Not filling up';
  return f.daysLeft > 730 ? 'Years of room left' : `Full around ${new Date(f.fullOn).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })}`;
}

export function Dashboard({ ctx }) {
  const nav = ctx.nav;
  const { data: d, err, loading, reload } = useLoad(() => get('/api/dashboard'));
  const { data: brief, reload: reBrief } = useLoad(() => get('/api/insights'));
  const { data: projects, reload: reProj } = useLoad(() => get('/api/work/projects'));
  const { o, at } = useWork();
  const refresh = () => { reload(); reBrief(); reProj(); };
  useEffect(() => {
    const t = setInterval(() => { if (!document.hidden) { reload(); reBrief(); } }, 60000);
    const c = () => { reBrief(); reProj(); };
    window.addEventListener('jarvis:changed', c);
    return () => { clearInterval(t); window.removeEventListener('jarvis:changed', c); };
  }, []);
  if (err) return html`<${ErrorBox} err=${err} retry=${reload} />`;
  if (!d) return html`<${Loading} />`;
  const drives = (d.drives || []).filter((x) => x.ready);
  return html`<${Page} title=${hello()} sub=${new Date().toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'long' })} actions=${html`<${Btn} kind="ghost" icon="refresh-cw" busy=${loading} title="Refresh" onClick=${refresh} />`}>
    <div class="grid g3">
      <${Card} cls="span2" title="Your PC and your day">${brief ? html`<${Brief} r=${brief} nav=${nav} />` : html`<${Loading} />`}</${Card}>
      <${Card} title="Work" right=${html`<a onClick=${() => nav('work')}>Open</a>`}>
        ${o && projects ? html`<${TimerCard} o=${o} at=${at} projects=${projects} /><hr class="sep" />
          ${o.dueTasks.slice(0, 5).map((t) => html`<${TaskRow} key=${t.id} t=${t} />`)}
          ${o.dueTasks.length === 0 && html`<p class="muted small">${o.openTasks ? `Nothing due this week. ${o.openTasks} without a near date.` : 'No open tasks.'}</p>`}
          <div class="mt-s"><${QuickTask} /></div>
          ${o.weekSeconds > 0 && html`<p class="muted small mt-s">${hm(o.todaySeconds)} today, ${hm(o.weekSeconds)} this week</p>`}` : html`<${Loading} />`}
      </${Card}>
    </div>
    <${Money} nav=${nav} />
    <div class="grid g3 mt">
      <${Card} title="Drives" right=${html`<a onClick=${() => nav('storage')}>Analyse</a>`}>
        ${drives.map((x) => html`<div class="mb"><div class="row"><b>${x.root.replace(/\\$/, '')}</b><span class="muted small ellip grow">${x.label || ''}</span><span class="small">${bytes(x.free)} free</span></div>
          <${Bar} value=${x.percent} kind=${x.percent > 93 ? 'bad' : x.percent > 85 ? 'warn' : ''} /><span class="faint tiny">${driveNote(x)}</span></div>`)}
      </${Card}>
      <${Card} title="Recent file changes" right=${html`<a onClick=${() => nav('history')}>History</a>`}>
        ${d.recentOps && d.recentOps.length ? html`<ul class="list">${d.recentOps.slice(0, 6).map((op) => html`<li>
          <${Icon} n=${{ organize: 'folder-tree', rename: 'text-cursor-input', cleanup: 'sparkles', restore: 'archive', undo: 'undo-2' }[op.kind] || 'activity'} cls="sm faint" />
          <span class="grow ellip" title=${op.title}>${op.title}</span>${op.status !== 'completed' && html`<${StatusPill} status=${op.status} />`}<span class="faint small nowrap">${ago(op.createdAt)}</span>
          ${op.undoable && !op.undoneAt && op.status !== 'running' && html`<${Btn} size="sm" kind="ghost" icon="undo-2" title="Undo" onClick=${() => undoOperation(op, reload)} />`}</li>`)}</ul>`
          : html`<p class="muted">Organise, rename or clean files and every change shows here with an undo button.</p>`}
      </${Card}>
      <${Card} title="This PC">
        <ul class="list">
          <li><span class="grow">Installed apps</span><a onClick=${() => nav('inventory')}>${d.apps.lastScan ? num(d.apps.count) : 'Scan'}</a></li>
          <li><span class="grow">Creative plug-ins</span><a onClick=${() => nav('plugins')}>${d.plugins.scan ? num(d.plugins.total) + (d.plugins.scan.duplicates ? `, ${d.plugins.scan.duplicates} duplicate` : '') : 'Scan'}</a></li>
          <li><span class="grow">Recycle Bin</span><a onClick=${() => nav('cleanup')}>${d.recycleBin ? bytes(d.recycleBin.bytes) : '—'}</a></li>
          <li><span class="grow">Quarantine</span><a onClick=${() => nav('cleanup')}>${d.quarantine.batches ? bytes(d.quarantine.bytes) : 'Empty'}</a></li>
          <li><span class="grow">Last backup</span><a onClick=${() => nav('backup')}>${d.lastBackup ? ago(d.lastBackup.createdAt) : 'None yet'}</a></li>
          <li><span class="grow">From your phone this week</span><a onClick=${() => nav('transfer')}>${d.transfers.week ? num(d.transfers.week) + ' files' : 'Connect'}</a></li>
        </ul>
      </${Card}>
    </div>
    ${d.launcher && d.launcher.length > 0 && html`<${Card} cls="mt" title="Quick launch" right=${html`<a onClick=${() => nav('launcher')}>Manage</a>`}><div class="launch">${d.launcher.map((it) => html`<button class="btn" title=${it.target} onClick=${() => post(`/api/launcher/${it.id}/launch`).then(() => toast('Opened ' + it.name, 'ok', 2500)).catch(toastError)}>
      <${Icon} n=${{ app: 'rocket', folder: 'folder', project: 'video', url: 'link-2' }[it.kind] || 'file'} cls="sm" /><span class="ellip">${it.name}</span></button>`)}</div></${Card}>`}
  </${Page}>`;
}

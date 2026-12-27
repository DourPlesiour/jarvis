// Dashboard: the health score and what to do about it, then money, work and files.
import { html, os, useState, useEffect, Page, Card, Btn, Icon, Bar, Empty, Loading, Count, useFlip, useRef, ErrorBox, StatusPill, useLoad, get, post, bytes, num, ago, toast, toastError, undoOperation } from '../core.js';
import { useWork, TaskRow, QuickTask, hm } from '../work-ui.js';
import { TimerCard } from './work.js';
import { money, short, FLOW, TrendChart } from './finance/fcore.js';
import { Donut, Legend } from '../charts.js';

const hello = () => { const h = new Date().getHours(); return h < 5 ? 'Good night' : h < 12 ? 'Good morning' : h < 18 ? 'Good afternoon' : 'Good evening'; };
const tone = (p) => (p >= 0.75 ? 'var(--ok)' : p >= 0.5 ? 'var(--warn)' : 'var(--bad)');

function Ring({ r }) {
  const c = 2 * Math.PI * 44;
  return html`<div class="ring" style=${{ '--rc': tone(r.score / 100) }} role="img" aria-label=${os`PC health ${r.score} of 100, ${r.grade}`}><svg viewBox="0 0 100 100"><circle class="t" cx="50" cy="50" r="44" /><circle class="v" cx="50" cy="50" r="44" stroke-dasharray=${c} stroke-dashoffset=${c * (1 - r.score / 100)} /></svg>
    <div class="n"><b><${Count} v=${r.score} /></b><span>${r.grade}</span></div></div>`;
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

/** Finance figures for this month, or null while loading, locked or unused. */
function useMoney() {
  const [d, setD] = useState(null);
  const load = async () => {
    try {
      const [b, f] = await Promise.all([get('/api/finance/dashboard?env=all'), get('/api/finance/forecast?env=all&days=60')]);
      setD(b.balances.length ? { k: Object.fromEntries(b.kpis.map((x) => [x.key, x])), f, b } : { none: true });
    } catch (e) { setD(e.status === 423 ? { locked: true } : { none: true }); }
  };
  useEffect(() => { load(); window.addEventListener('jarvis:changed', load); return () => window.removeEventListener('jarvis:changed', load); }, []);
  return d;
}

function Kpi({ icon, label, value, note, tone: t, onClick, spark }) {
  return html`<button class="card kpi5" onClick=${onClick}><span class="k"><span class="ico"><${Icon} n=${icon} /></span>${label}</span><span class="v ellip"><${Count} v=${value} /></span><span class=${'s ellip ' + (t || '')}>${note}</span>${spark}</button>`;
}

function Kpis({ m, score, nav }) {
  const vs = (x, upGood) => { if (!x.prev) return ['This month', '']; const p = Math.round(((x.value - x.prev) / Math.abs(x.prev)) * 100); return [`${p > 0 ? '▲ ' : p < 0 ? '▼ ' : ''}${Math.abs(p)}% vs the days before`, p === 0 ? '' : (p > 0) === upGood ? 'ok' : 'bad']; };
  const cells = [html`<${Kpi} icon="gauge" label="PC health" value=${score ? score.score + ' / 100' : '…'} note=${score ? score.grade : ''} onClick=${() => nav('monitor')} />`];
  if (m && m.k) {
    const { k, f } = m, inc = vs(k.income, true), exp = vs(k.expense, false);
    const pts = f.points.map((p) => p.expected), lo = Math.min(0, ...pts), hi = Math.max(1, ...pts);
    const line = pts.map((v, i) => `${(i / (pts.length - 1)) * 200},${26 - ((v - lo) / (hi - lo)) * 24}`).join(' ');
    cells.push(html`<${Kpi} icon="wallet" label="Cash" value=${money(k.balance.value, k.balance.currency)} tone=${f.negativeOn ? 'bad' : ''} note=${f.negativeOn ? 'Runs out around ' + new Date(f.negativeOn).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' }) : 'Next 60 days, lowest ' + money(f.lowest, f.currency)} onClick=${() => nav('finance/accounts')}
        spark=${html`<svg class="kpi-s" viewBox="0 0 200 28" preserveAspectRatio="none" aria-hidden="true"><polyline points=${line} fill="none" stroke=${f.negativeOn ? 'var(--bad)' : 'var(--c1)'} stroke-width="2" vector-effect="non-scaling-stroke" /></svg>`} />`,
      html`<${Kpi} icon="arrow-down-left" label="Received" value=${money(k.income.value, k.income.currency)} note=${inc[0]} tone=${inc[1]} onClick=${() => nav('finance/transactions?kind=income')} />`,
      html`<${Kpi} icon="arrow-up-right" label="Spent" value=${money(k.expense.value, k.expense.currency)} note=${exp[0]} tone=${exp[1]} onClick=${() => nav('finance/transactions?kind=expense')} />`,
      html`<${Kpi} icon="receipt" label="Owed to you" value=${money(k.receivables.value, k.receivables.currency)} note="Unpaid invoices" onClick=${() => nav('finance/invoices?status=open')} />`);
  } else if (m) cells.push(html`<${Kpi} icon=${m.locked ? 'lock' : 'wallet'} label="Finance" value=${m.locked ? 'Locked' : 'Not set up'} note=${m.locked ? 'Unlock to see figures' : 'Add your first account'} onClick=${() => nav('finance')} />`);
  return html`<div class="kpi-row">${cells}</div>`;
}

function MoneyCharts({ m, nav }) {
  if (!m || !m.b) return null;
  const d = m.b;
  return html`<div class="grid g3 mt"><${Card} cls="span2" title="Income and expenses" sub=${'12 months, ' + d.currency} right=${html`<${Legend} series=${FLOW} />`}><${TrendChart} height=${300} data=${d.trend} cur=${d.currency} onPick=${() => nav('finance')} /></${Card}>
    <${Card} title="Where the money went" sub="this month">${d.expenseByCategory.length ? html`<${Donut} rows=${d.expenseByCategory.map((r) => ({ ...r, value: r.amount }))} label="Spent" format=${(v, big) => (big ? short(v) : money(v, d.currency))} onPick=${(r) => r.id && nav(`finance/transactions?kind=expense&category=${r.id}`)} />` : html`<p class="muted">Nothing spent yet this month.</p>`}</${Card}></div>`;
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
  const m = useMoney();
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
    <${Kpis} m=${m} score=${brief} nav=${nav} />
    <${MoneyCharts} m=${m} nav=${nav} />
    <div class="grid g3 mt">
      <${Card} cls="span2" title="Worth doing now">${brief ? html`<${Brief} r=${brief} nav=${nav} />` : html`<${Loading} rows=${5} />`}</${Card}>
      <${Card} title="Work" right=${html`<a onClick=${() => nav('work')}>Open</a>`}>
        ${o && projects ? html`<${TimerCard} o=${o} at=${at} projects=${projects} /><hr class="sep" />
          ${o.dueTasks.slice(0, 5).map((t) => html`<${TaskRow} key=${t.id} t=${t} />`)}
          ${o.dueTasks.length === 0 && html`<p class="muted small">${o.openTasks ? `Nothing due this week. ${o.openTasks} without a near date.` : 'No open tasks.'}</p>`}
          <div class="mt-s"><${QuickTask} /></div>
          ${o.weekSeconds > 0 && html`<p class="muted small mt-s">${hm(o.todaySeconds)} today, ${hm(o.weekSeconds)} this week</p>`}` : html`<${Loading} rows=${5} />`}
      </${Card}>
    </div>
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

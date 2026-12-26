import { html, useState, useEffect, Card, Btn, Icon, Banner, Empty, Seg, toastError, get, post, openModal } from '../../core.js';
import { money, amt, fmtDate, iso, PRESETS, presetRange, CURS, TrendChart, FLOW, short, ENV_LABEL, readableRate, fmtRate, quotePair } from './fcore.js';

import { InvoiceView } from './invoices.js';
import { BetweenCard } from './share.js';
import { Donut, Legend } from '../../charts.js';

/** Expected cash for the next 90 days, with the payments that move it. */
function Forecast({ F, currency }) {
  const [f, setF] = useState(null);
  const [at, setAt] = useState(null);
  useEffect(() => { let live = true; get(`/api/finance/forecast?env=${F.env}&currency=${currency}&days=90`).then((r) => live && setF(r)).catch(() => {}); return () => { live = false; }; }, [F.env, currency, F.tick]);
  if (!f) return html`<${Card} cls="span2" title="Cash forecast" />`;
  const W = 700, H = 190, L = 58, B = 22, T = 10, n = f.points.length;
  const all = f.points.flatMap((p) => [p.known, p.expected]);
  const lo = Math.min(0, ...all), hi = Math.max(1, ...all);
  const x = (i) => L + (i / (n - 1)) * (W - L - 8), y = (v) => T + (1 - (v - lo) / (hi - lo)) * (H - B - T);
  const path = (k) => f.points.map((p, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(p[k]).toFixed(1)}`).join('');
  const move = (e) => { const b = e.currentTarget.getBoundingClientRect(); const i = Math.round((((e.clientX - b.left) / b.width) * W - L) / (W - L - 8) * (n - 1)); setAt(i >= 0 && i < n ? i : null); };
  const p = at != null && f.points[at];
  const ev = p ? f.events.filter((e) => e.date === p.date) : [];
  const day = (d) => new Date(d + 'T00:00:00').toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
  return html`<${Card} cls="span2" title="Cash forecast" sub="next 90 days" right=${html`<span class="legend"><span><i style="background:var(--accent)"></i>Expected</span><span><i style="background:var(--text-3)"></i>Without everyday spending</span></span>`}>
    <p class="muted" style="margin:0 0 8px">${f.negativeOn ? html`<b class="bad">Cash may run out around ${fmtDate(f.negativeOn)}.</b>` : html`Lowest point: <b>${money(f.lowest, f.currency)}</b> on ${fmtDate(f.lowestOn)}.`} Ends at about ${money(f.end, f.currency)}.</p>
    <div class="fc" onMouseMove=${move} onMouseLeave=${() => setAt(null)}><svg viewBox=${`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label=${`Expected cash from ${money(f.start, f.currency)} to ${money(f.end, f.currency)}`}>
      ${[hi, (hi + lo) / 2].map((v) => html`<line class="gl" x1=${L} x2=${W - 8} y1=${y(v)} y2=${y(v)} vector-effect="non-scaling-stroke" />`)}<line class=${lo < 0 ? 'zero' : 'gl'} x1=${L} x2=${W - 8} y1=${y(0)} y2=${y(0)} vector-effect="non-scaling-stroke" />
      <path class="area" d=${path('expected') + `L${x(n - 1)},${y(0)}L${x(0)},${y(0)}Z`} /><path class="known" d=${path('known')} vector-effect="non-scaling-stroke" /><path class="exp" d=${path('expected')} vector-effect="non-scaling-stroke" />
      ${p && html`<line class="cur" x1=${x(at)} x2=${x(at)} y1=${T} y2=${H - B} vector-effect="non-scaling-stroke" />`}</svg>
      ${p && html`<div class="tip" style=${at < n / 2 ? { left: (x(at) / W) * 100 + 1 + '%' } : { right: (1 - x(at) / W) * 100 + 1 + '%' }}><b>${fmtDate(p.date)}</b><br />${money(p.expected, f.currency)}${ev.map((e) => html`<br /><span class=${e.amount < 0 ? 'bad' : 'ok'}>${money(e.amount, f.currency, { sign: true })}</span> ${e.title}`)}</div>`}
      <div class="row between tiny faint" style="margin:-18px 8px 0 58px"><span>Today</span><span>${day(f.points[30].date)}</span><span>${day(f.points[60].date)}</span><span>${day(f.points[n - 1].date)}</span></div></div>
    ${f.notes.map((t) => html`<p class="tiny faint" style="margin:8px 0 0">${t}</p>`)}</${Card}>`;
}

const INS_ICON = { unusual: 'trending-up', price: 'arrow-up-right', duplicate: 'copy', subscription: 'repeat', client: 'user' };
function Insights({ F, currency }) {
  const [list, setList] = useState(null);
  useEffect(() => { let live = true; get(`/api/finance/insights?env=${F.env}&currency=${currency}`).then((r) => live && setList(r)).catch(() => live && setList([])); return () => { live = false; }; }, [F.env, currency, F.tick]);
  return html`<${Card} title="Worth a look">${!list ? null : list.length ? html`<ul class="todo">${list.slice(0, 5).map((i) => html`<li><span class=${'ti ' + i.level}><${Icon} n=${INS_ICON[i.kind] || 'info'} /></span><div class="grow"><a onClick=${() => F.go(i.page || 'transactions', i.txId && i.page === 'transactions' ? { open: i.txId } : {})}><b>${i.title}</b></a><div class="d">${i.detail}</div></div></li>`)}</ul>`
    : html`<p class="muted small">Nothing unusual. Jarvis checks for double entries, price rises, forgotten subscriptions and expenses far above your normal.</p>`}</${Card}>`;
}

const KPI_ICON = { income: 'arrow-down-left', expense: 'arrow-up-right', net: 'trending-up', balance: 'wallet', receivables: 'receipt', payables: 'file-text' };

/** Every currency conversion in the period next to the market rate, so losses to Payoneer/bank/P2P rates are visible. */
function FxCard({ fx, F }) {
  const ev = (fx && fx.events) || [];
  const tot = fx ? fx.total : 0;
  return html`<${Card} cls="span2 fx-card" title="Exchange rate differences" sub="your rate vs market · this period" right=${html`<a onClick=${() => F.go('reports', { id: 'pnl' })}>Profit & Loss</a>`}>
    ${ev.length === 0 ? html`<p class="muted small">No currency conversions in this period. When you withdraw from Payoneer, sell dollars by P2P or receive foreign money into a taka account, Jarvis compares your rate with the market rate here.</p>` : html`
      <div class=${'fx-total ' + (tot < 0 ? 'bad' : tot > 0 ? 'ok' : '')}><span>${tot < 0 ? 'Lost to exchange rates' : tot > 0 ? 'Gained from exchange rates' : 'Net difference'}</span><b>${money(tot, fx.currency, { sign: true })}</b></div>
      <ul class="list">${ev.map((e) => { const [b, q] = quotePair(e.sentCurrency, e.gotCurrency); return html`<li>
        <span class="faint small nowrap" style="width:76px">${fmtDate(e.date)}</span>
        <span class=${'pill ' + (e.method === 'p2p' ? 'l4' : e.kind === 'transfer' ? 'info' : '')}>${e.method === 'p2p' ? 'P2P' : e.method === 'withdrawal' ? 'Withdrawal' : e.kind === 'transfer' ? 'Transfer' : e.kind === 'income' ? 'Income' : 'Expense'}</span>
        <span class="grow ellip small">${e.title}</span>
        <span class="small nowrap">${money(e.sent, e.sentCurrency)} → ${money(e.got, e.gotCurrency)}</span>
        <span class="tiny faint nowrap" title="Your rate · market rate">${fmtRate(readableRate(e.yourRate, e.sentCurrency, e.gotCurrency))} vs ${fmtRate(readableRate(e.marketRate, e.sentCurrency, e.gotCurrency))} ${q}/${b}</span>
        <b class=${'small nowrap ' + (e.diff < 0 ? 'bad' : e.diff > 0 ? 'ok' : '')}>${money(e.diff, e.diffCurrency, { sign: true })}</b></li>`; })}</ul>`}
  </${Card}>`;
}

function QuickActions({ F }) {
  const items = [
    ['arrow-down-left', 'Add income', () => F.actions.income(), 'ok'],
    ['arrow-up-right', 'Add expense', () => F.actions.expense(), 'bad'],
    ['file-plus', 'New invoice', () => F.actions.invoice(), 'info'],
    ['hand-coins', 'Record payment', () => F.actions.payment(), 'ok'],
    ['landmark', 'Payoneer withdrawal', () => F.actions.withdrawal(), 'info'],
    ['users', 'P2P exchange', () => F.actions.p2p(), 'l4'],
  ];
  return html`<${Card} title="Quick actions"><div class="qa-grid">${items.map(([ic, label, fn, tone]) => html`<button type="button" class=${'qa ' + tone} onClick=${fn}><span class="qa-i"><${Icon} n=${ic} cls="sm" /></span>${label}</button>`)}</div></${Card}>`;
}

// Headline KPIs follow a simple rule set: at most six figures, each compared
// with the previous period of the same length, coloured by whether the change
// is good, with the calculation method on hover and a click-through to detail.
function KpiCard({ k, F, prevLabel }) {
  const delta = k.prev != null ? k.value - k.prev : null;
  const pctChange = k.prev ? Math.round((delta / Math.abs(k.prev)) * 100) : null;
  const good = delta == null || delta === 0 ? null : (delta > 0) === (k.good === 'up');
  const go = () => { const [tab, q] = k.link.split('?'); F.go(tab, Object.fromEntries(new URLSearchParams(q || ''))); };
  return html`<div class=${'card stat kpi kpi-' + k.key} title=${k.method} onClick=${go} role="button" tabindex="0">
    <span class="k"><span class="kpi-i"><${Icon} n=${KPI_ICON[k.key] || 'circle'} cls="sm" /></span>${k.label}</span>
    <span class=${'v' + (k.key === 'net' && k.value < 0 ? ' bad' : '')}>${money(k.value, k.currency)}</span>
    ${delta != null ? html`<span class=${'s ' + (good == null ? '' : good ? 'ok' : 'bad')}>${delta === 0 ? 'No change' : (delta > 0 ? '▲ ' : '▼ ') + money(Math.abs(delta), k.currency) + (pctChange != null && isFinite(pctChange) ? ` (${pctChange > 0 ? '+' : ''}${pctChange}%)` : '')} vs ${prevLabel}</span>`
      : html`<span class="s">${k.note || 'As of today'}</span>`}
    ${delta != null && k.note && html`<span class="s warn">${k.note}</span>`}
  </div>`;
}

export function FinDashboard({ F }) {
  const [preset, setPreset] = useState('month');
  const [range, setRange] = useState(presetRange('month'));
  const [cur, setCur] = useState('');
  const [d, setD] = useState(null);
  const [err, setErr] = useState(null);
  const currency = cur || F.cur;
  useEffect(() => {
    let live = true;
    get(`/api/finance/dashboard?env=${F.env}&from=${range[0]}&to=${range[1]}&currency=${currency}`).then((r) => live && (setD(r), setErr(null))).catch((e) => live && setErr(e));
    return () => { live = false; };
  }, [F.env, range[0], range[1], currency, F.tick]);
  const pick = (id) => { setPreset(id); if (id !== 'custom') setRange(presetRange(id)); };
  if (err) return html`<${Banner} kind="bad" title="Couldn't load the dashboard">${err.message}</${Banner}>`;
  if (!d) return html`<div class="empty"><${Icon} n="refresh-cw" cls="spin" /><p>Loading…</p></div>`;
  const empty = d.balances.length === 0 && d.recent.length === 0;
  const days = Math.round((new Date(d.to) - new Date(d.from)) / 864e5) + 1;
  const prevLabel = days === 1 ? 'the day before' : 'the previous ' + days + ' days';
  return html`<div>
    <div class="row wrap mb">
      <${Seg} value=${preset} onChange=${pick} options=${PRESETS} />
      ${preset === 'custom' && html`<input class="inp" type="date" value=${range[0]} onInput=${(e) => setRange([e.target.value, range[1]])} /><span class="faint">to</span><input class="inp" type="date" value=${range[1]} onInput=${(e) => setRange([range[0], e.target.value])} />`}
      <span class="grow"></span>
      <span class="small muted">${fmtDate(d.from)} – ${fmtDate(d.to)} · ${ENV_LABEL[F.env]}</span>
      <select class="inp" value=${currency} onChange=${(e) => setCur(e.target.value)} title="Reporting currency">${CURS.map((c) => html`<option value=${c}>${c}${c === F.cur ? ' (default)' : ''}</option>`)}</select>
    </div>
    ${d.ratesStale && html`<${Banner} kind="warn" title=${d.rates.source === 'none' ? 'No exchange rates yet' : 'Using cached exchange rates'} actions=${html`<${Btn} size="sm" icon="refresh-cw" onClick=${() => F.refreshRates()}>Refresh rates</${Btn}>`}>
      ${d.rates.source === 'none' ? 'Connect to the internet once (or enter rates in Finance › Settings) so foreign amounts can be converted.' : 'Balances, receivables and payables are converted with rates from ' + new Date(d.rates.asOf).toLocaleString('en-GB') + '. Recorded income and expenses always use their own frozen rates.'}</${Banner}>`}
    ${d.missingConversions > 0 && html`<${Banner} kind="warn" title=${d.missingConversions + ' entries have no exchange rate'} actions=${html`<${Btn} size="sm" onClick=${() => F.go('settings')}>Fix</${Btn}>`}>They were recorded offline before any rate was available, so they can only be shown in their own currency.</${Banner}>`}
    ${empty ? html`<${Card}><${Empty} icon="wallet" title=${'Set up ' + (F.env === 'all' ? 'your' : ENV_LABEL[F.env]) + ' finance'} action=${html`<div class="row"><${Btn} kind="primary" icon="plus" onClick=${() => F.actions.account()}>Add an account</${Btn}><${Btn} icon="arrow-down-left" onClick=${() => F.actions.income()}>Add income</${Btn}><${Btn} icon="arrow-up-right" onClick=${() => F.actions.expense()}>Add expense</${Btn}></div>`}>
      Start by adding the places your money lives — cash, bank accounts, bKash, Nagad, PayPal, Wise — with their current balances.</${Empty}></${Card}>` : html`
    <div class=${'grid kpis ' + (d.kpis.length === 6 ? 'g6' : 'g5')}>${d.kpis.map((k) => html`<${KpiCard} k=${k} F=${F} prevLabel=${prevLabel} />`)}</div>
    <div class="grid g3 mt">
      <${Card} cls="span2" title="Income and expenses" sub=${'last 12 months · ' + d.currency} right=${html`<${Legend} series=${FLOW} />`}>
        <${TrendChart} data=${d.trend} cur=${d.currency} onPick=${(m) => { const [y, mo] = m.split('-').map(Number); setPreset('custom'); setRange([m + '-01', iso(new Date(y, mo, 0))]); }} />
        <p class="tiny faint">Click a month to look at it. Converted at each entry's own frozen rate; transfers excluded.</p>
      </${Card}>
      <${Card} title="Where the money went" sub=${d.currency} right=${html`<a onClick=${() => F.go('reports', { id: 'expense' })}>Report</a>`}>
        ${d.expenseByCategory.length ? html`<${Donut} rows=${d.expenseByCategory.map((r) => ({ ...r, value: r.amount }))} label="Spent" format=${(v, big) => (big ? short(v) : money(v, d.currency))} onPick=${(r) => r.id && F.go('transactions', { kind: 'expense', category: r.id, from: d.from, to: d.to })} />` : html`<p class="muted small">No expenses in this period.</p>`}
      </${Card}>
    </div>
    <${BetweenCard} F=${F} list=${d.between} cls="mt" />
    <div class="grid g3 mt"><${Forecast} F=${F} currency=${d.currency} /><${Insights} F=${F} currency=${d.currency} /></div>
    <div class="grid g3 mt">
      <${FxCard} fx=${d.fx} F=${F} />
      <${QuickActions} F=${F} />
    </div>
    <div class="grid g3 mt">
      <${Card} title="Accounts" right=${html`<a onClick=${() => F.go('accounts')}>Manage</a>`}>
        <ul class="list">${d.balances.map((a) => html`<li><${Icon} n=${{ cash: 'banknote', mobile: 'smartphone', card: 'wallet', online: 'globe' }[a.type] || 'landmark'} cls="sm faint" />
          <span class="grow ellip">${a.name}${F.env === 'all' ? html` <span class="faint tiny">${ENV_LABEL[a.env]}</span>` : ''}</span>
          <span class=${'small ' + (a.balance < 0 ? 'bad' : '')}>${money(a.balance, a.currency)}</span></li>`)}</ul>
        ${d.balances.length === 0 && html`<p class="muted small">No accounts yet.</p>`}
      </${Card}>
      <${Card} title="Upcoming & due" sub="next 30 days" right=${html`<a onClick=${() => F.go('planning')}>All</a>`}>
        ${d.upcoming.length ? html`<ul class="list">${d.upcoming.map((u) => html`<li><${Icon} n=${u.type === 'invoice' ? 'receipt' : u.type === 'bill' ? 'file-text' : 'repeat'} cls="sm faint" />
          <span class="grow ellip">${u.title}</span><span class=${'small nowrap ' + (u.overdue ? 'bad' : 'faint')}>${u.overdue ? 'overdue · ' : ''}${fmtDate(u.date)}</span>
          <b class=${'small ' + (u.kind === 'income' ? 'ok' : '')}>${amt(u.amount, u.currency)}</b></li>`)}</ul>` : html`<p class="muted small">Nothing due in the next 30 days.</p>`}
      </${Card}>
      <${Card} title=${F.env === 'personal' ? 'Budgets' : 'Overdue invoices'} right=${html`<a onClick=${() => F.go(F.env === 'personal' ? 'planning' : 'invoices', F.env === 'personal' ? {} : { status: 'overdue' })}>View</a>`}>
        ${F.env !== 'personal' && (d.overdue.length ? html`<ul class="list">${d.overdue.map((v) => html`<li><a class="mono small" onClick=${() => openModal(InvoiceView, { F, id: v.id })}>${v.number}</a><span class="grow ellip small">${v.customerName}</span><span class="bad small">${v.daysOverdue}d</span><b class="small">${amt(v.outstanding, v.currency)}</b></li>`)}</ul>`
          : html`<p class="muted small">No overdue invoices.</p>`)}
        ${d.budgetAlerts.length > 0 && html`<div class="section-t">Budget alerts</div><ul class="list">${d.budgetAlerts.map((b) => html`<li><${Icon} n="triangle-alert" cls=${'sm ' + (b.state === 'over' ? 'bad' : 'warn')} /><span class="grow small">${b.categoryName || 'All expenses'}</span><span class=${'small ' + (b.state === 'over' ? 'bad' : 'warn')}>${b.percent}% used</span></li>`)}</ul>`}
        ${F.env === 'personal' && d.budgetAlerts.length === 0 && html`<p class="muted small">All budgets on track${''}.</p>`}
      </${Card}>
    </div>
    <${Card} cls="mt" title="Recent transactions" right=${html`<a onClick=${() => F.go('transactions')}>All transactions</a>`}>
      ${d.recent.length ? html`<ul class="list">${d.recent.map((t) => html`<li><span class="faint small nowrap" style="width:84px">${fmtDate(t.date)}</span>
        <${Icon} n=${t.kind === 'transfer' ? 'arrow-left-right' : t.flow === 'in' ? 'arrow-down-left' : 'arrow-up-right'} cls=${'sm ' + (t.kind === 'transfer' ? 'faint' : t.flow === 'in' ? 'ok' : 'bad')} />
        <span class="grow ellip">${t.title}${t.invoiceNumber ? html` <span class="pill info">${t.invoiceNumber}</span>` : ''}</span><span class="faint small ellip">${t.categoryName || (t.kind === 'transfer' ? 'Transfer' : '')}</span><span class="faint small">${t.accountName}</span>
        <b class=${'small nowrap ' + (t.kind === 'transfer' ? '' : t.flow === 'in' ? 'ok' : '')}>${t.flow === 'in' ? '+' : '−'}${amt(t.amount, t.currency)}</b></li>`)}</ul>` : html`<p class="muted small">No transactions yet.</p>`}
    </${Card}>
    <p class="tiny faint mt">Cash basis: income counts when received, expenses when paid. Transfers between your accounts are never income or expenses. Hover a figure to see exactly how it is calculated.</p>`}
  </div>`;
}

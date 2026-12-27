// Pro tools: profit layers, ROI, a check of the books, loans and economics.
// Off unless switched on in Finance settings.
import { html, useState, useEffect, Card, Btn, Icon, Banner, Seg, Stat, Table, Loading, openModal, toastError, get, put } from '../../core.js';
import { Columns, Legend } from '../../charts.js';
import { money, fmtDate, short, SYM, PRESETS, presetRange, dl } from './fcore.js';
import { TxView } from './transactions.js';
import * as M from './promath.js';

const PARTS = [{ id: 'profit', label: 'Profit' }, { id: 'roi', label: 'ROI' }, { id: 'check', label: 'Book check' }, { id: 'loans', label: 'Loans' }, { id: 'economy', label: 'Economics' }];
const TYPES = [['goods', 'Cost of goods'], ['variable', 'Fees and delivery'], ['marketing', 'Marketing'], ['fixed', 'Fixed costs']];
const n1 = (v, d = 1) => (v == null ? '—' : v.toLocaleString('en-US', { minimumFractionDigits: d, maximumFractionDigits: d }));
const share = (v, of) => (of > 0 ? n1((v / of) * 100) + '%' : '—');

export function Pro({ F }) {
  const part = PARTS.some((p) => p.id === F.params.part) ? F.params.part : 'profit';
  const [preset, setPreset] = useState('month');
  const [range, setRange] = useState(presetRange('month'));
  const dated = part === 'profit' || part === 'check';
  const C = { profit: Profit, roi: Roi, check: Check, loans: Loans, economy: Economy }[part];
  return html`<div class="pro">
    <div class="row wrap mb"><${Seg} value=${part} onChange=${(p) => F.go('pro', { part: p })} options=${PARTS} /><span class="grow"></span>
      ${dated && html`<${Seg} value=${preset} onChange=${(p) => { setPreset(p); if (p !== 'custom') setRange(presetRange(p)); }} options=${PRESETS.filter((p) => !['today', 'week'].includes(p.id))} />
        ${preset === 'custom' && html`<input class="inp" type="date" aria-label="From" value=${range[0]} onInput=${(e) => e.target.value && setRange([e.target.value, range[1]])} /><input class="inp" type="date" aria-label="To" value=${range[1]} onInput=${(e) => e.target.value && setRange([range[0], e.target.value])} />`}`}</div>
    <${C} F=${F} q=${`env=${F.env}&currency=${F.cur}&from=${range[0]}&to=${range[1]}`} /></div>`;
}

function useData(url, F) {
  const [d, setD] = useState(null);
  useEffect(() => { let live = true; get(url).then((r) => live && setD(r)).catch((e) => live && toastError(e)); return () => { live = false; }; }, [url, F.tick]);
  return d;
}
const Files = ({ id, q }) => html`<span class="row">${['pdf', 'xlsx', 'csv'].map((x) => html`<a class="btn sm" href=${dl(`/api/finance/reports/${id}/export?${q}&format=${x}`)} download>${x === 'xlsx' ? 'Excel' : x.toUpperCase()}</a>`)}</span>`;

// ------------------------------------------------------------ profit layers

const ratioText = (r, cur) => r.value == null ? '—' : r.unit === 'money' ? money(Math.round(r.value), cur) : r.unit === 'pct' ? n1(r.value) + '%' : r.unit === 'x' ? n1(r.value, 2) + '×' : n1(r.value) + ' ' + r.unit;

function Profit({ F, q }) {
  const d = useData('/api/finance/pro?' + q, F);
  if (!d) return html`<${Loading} rows=${6} />`;
  const n = d.now, p = d.prev, cur = d.currency, at = (m, o) => new Date(m + '-01T00:00:00').toLocaleDateString('en-GB', o);
  const vs = (a, b) => (b ? `${a >= b ? '▲' : '▼'} ${n1(Math.abs((a - b) / Math.abs(b)) * 100, 0)}% vs before` : share(a, n.revenue) + ' of revenue');
  // each cost starts where the layer above it ends
  const rows = [['Revenue', n.revenue, 0, 'sum'], ['Cost of goods', -n.goods, n.cm1, ''], ['CM1', n.cm1, 0, 'sum', 'after goods'], ['Fees and delivery', -n.variable, n.cm2, ''], ['CM2', n.cm2, 0, 'sum', 'after fees'],
    ['Marketing', -n.marketing, n.cm3, ''], ['CM3', n.cm3, 0, 'sum', 'after marketing'], ['Fixed costs', -n.fixed, n.operating, ''], ['Operating profit', n.operating, 0, 'sum last']];
  const ends = rows.flatMap(([, v, from]) => [from, from + Math.abs(v), v]).filter((v) => Number.isFinite(v));
  const lo = Math.min(0, ...rows.map(([, v, from, k]) => (k ? v : from))), hi = Math.max(1, ...ends), x = (v) => ((v - lo) / (hi - lo)) * 100;
  const setType = async (id, type) => {
    try { const s = await get('/api/finance/settings'); await put('/api/finance/settings', { ...s, costTypes: { ...(s.costTypes || {}), [id]: type } }); F.refresh(); } catch (e) { toastError(e); }
  };
  const series = [{ key: 'revenue', name: 'Revenue', color: 'var(--c1)' }, { key: 'operating', name: 'Operating profit', color: 'var(--c2)' }];
  return html`<div>
    ${d.warnings.map((w) => html`<${Banner} kind="warn">${w}</${Banner}>`)}
    <div class="grid g4 mb">${[['CM1', n.cm1, p.cm1, 'layers'], ['CM2', n.cm2, p.cm2, 'layers'], ['CM3', n.cm3, p.cm3, 'layers'], ['Operating profit', n.operating, p.operating, 'trending-up']].map(([k, v, b, icon]) => html`<${Stat} k=${k} icon=${icon} v=${money(v, cur)} s=${vs(v, b)} />`)}</div>
    <div class="grid g3 mb">
      <${Card} cls="span2" title="Where the profit goes" sub=${cur} right=${html`<${Files} id="contribution" q=${q} />`}>
        <div class="fall">${rows.map(([k, v, from, kind, note]) => { const a = kind ? Math.min(0, v) : from, b = kind ? Math.max(0, v) : from + Math.abs(v); return html`<div class=${'fl ' + (kind || 'cost')}><span class="nm">${k}${note && html`<em>${note}</em>`}</span>
          <span class="tr"><i style=${{ left: x(a) + '%', width: Math.max(0.4, x(b) - x(a)) + '%' }}></i></span><b>${money(v, cur)}</b><span class="faint">${share(v, n.revenue)}</span></div>`; })}</div>
      </${Card}>
      <${Card} title="Key figures"><ul class="figs">${d.ratios.map((r) => html`<li title=${r.how}><span class="grow">${r.label}</span><b>${ratioText(r, cur)}</b></li>`)}</ul><p class="tiny faint">Hold the mouse over a line to see how it is worked out. A dash means there is not enough data.</p></${Card}>
    </div>
    <div class="grid g3">
      <${Card} cls="span2" title="Revenue and profit" sub="12 months" right=${html`<${Legend} series=${series} />`}><${Columns} label="Monthly revenue and operating profit" series=${series} height=${220} format=${(v) => money(v, cur)} tick=${short}
        data=${d.months.map((m) => ({ ...m, label: at(m.month, { month: 'short' }), title: at(m.month, { month: 'long', year: 'numeric' }) }))} /></${Card}>
      <${Card} title="Which cost goes where">${d.costs.length ? html`<ul class="list costs">${d.costs.map((c) => html`<li><span class="grow ellip" title=${c.name}>${c.name}<br /><span class="tiny faint">${money(c.amount, cur)}</span></span>
          ${c.id ? html`<select class="inp sm" aria-label=${'Type of ' + c.name} value=${c.type} onChange=${(e) => setType(c.id, e.target.value)}>${TYPES.map(([id, l]) => html`<option value=${id} selected=${id === c.type}>${l}</option>`)}</select>` : html`<span class="pill">Fixed costs</span>`}</li>`)}</ul>` : html`<p class="muted small">No expenses in this period.</p>`}
        <p class="tiny faint">Jarvis guesses from the name. Change it once and it stays.</p></${Card}>
    </div></div>`;
}

// ------------------------------------------------------------ calculators

/** A small calculator: fields on top, answers below. fields: [key, label, start value, unit]. */
function Calc({ title, sub, icon, fields, run, start = {}, cls, more, children }) {
  const [v, setV] = useState(() => Object.fromEntries(fields.map((f) => [f[0], String(start[f[0]] ?? f[2])])));
  const nums = Object.fromEntries(Object.entries(v).map(([k, s]) => { const t = String(s).replace(/,/g, '').trim(); return [k, t === '' ? 0 : Number(t)]; }));
  const bad = Object.values(nums).some((x) => !Number.isFinite(x));
  const out = bad ? null : run(nums);
  return html`<${Card} title=${title} sub=${sub} cls=${cls}>
    <div class="calc">${fields.map(([k, label, , unit]) => html`<label class="fld">${label}<span class="unit"><input class="inp" inputmode="decimal" value=${v[k]} onInput=${(e) => setV({ ...v, [k]: e.target.value })} />${unit && html`<em>${unit}</em>`}</span></label>`)}</div>
    ${out ? html`<dl class="kv ans">${out.map(([k, val, big]) => html`<dt>${k}</dt><dd>${big ? html`<b class="big-num">${val}</b>` : html`<b>${val}</b>`}</dd>`)}</dl>` : html`<p class="muted small ans">${bad ? 'Use numbers only.' : 'These numbers don\'t give an answer.'}</p>`}${out && more && more(nums)}${children}</${Card}>`;
}
const cash = (cur) => (v) => (v == null || !Number.isFinite(v) ? '—' : money(Math.round(v * 100), cur));
const pc = (v, d = 1) => (v == null || !Number.isFinite(v) ? '—' : n1(v, d) + '%');

function Roi({ F }) {
  const $ = cash(F.cur), u = SYM[F.cur];
  return html`<div class="grid g2">
    <${Calc} title="Return on investment" sub="equipment, a course, a hire" fields=${[['cost', 'You spend', 1000, u], ['back', 'You get back in total', 1500, u], ['months', 'Over', 12, 'months']]}
      run=${(v) => { const r = M.roi(v); return r && [['ROI', pc(r.roi), true], ['Profit', $(r.profit)], ['Per year', pc(r.yearly)], ['Paid back after', r.payback == null ? '—' : n1(r.payback) + ' months']]; }} />
    <${Calc} title="Ads" sub="ROAS and cost per customer" fields=${[['spend', 'Ad spend', 200, u], ['revenue', 'Sales from the ads', 900, u], ['orders', 'New customers', 12], ['margin', 'Margin before ads', 40, '%']]}
      run=${(v) => { const r = M.ads(v); return r && [['ROAS', n1(r.roas, 2) + '×', true], ['Needed to break even', r.needed == null ? '—' : n1(r.needed, 2) + '×'], ['Profit after ads', $(r.profit)], ['Cost per new customer (CAC)', $(r.cac)]]; }} />
    <${Calc} title="Customer value" sub="what a customer is worth" fields=${[['order', 'Average order', 60, u], ['perYear', 'Orders a year', 4], ['years', 'Stays', 2, 'years'], ['margin', 'Margin', 40, '%'], ['cac', 'Cost to win one', 45, u]]}
      run=${(v) => { const r = M.customer(v); return [['Lifetime value (LTV)', $(r.ltv), true], ['LTV : CAC', r.ratio == null ? '—' : n1(r.ratio, 1) + ' : 1'], ['Earned back after', r.months == null ? '—' : n1(r.months) + ' months']]; }}><p class="tiny faint">3 : 1 or more is usually healthy.</p></${Calc}>
    <${Calc} title="Break-even" sub="how much you must sell" fields=${[['fixed', 'Fixed costs a month', 800, u], ['price', 'Price', 50, u], ['unit', 'Cost of one', 20, u], ['target', 'Profit you want', 0, u]]}
      run=${(v) => { const r = M.breakeven(v); return r && [['Sell', r.units.toLocaleString('en-US') + ' a month', true], ['Revenue', $(r.revenue)], ['Each sale adds', $(r.each)]]; }} />
  </div>`;
}

function Loans({ F }) {
  const $ = cash(F.cur), u = SYM[F.cur];
  const [type, setType] = useState('flat'), [per, setPer] = useState(12), [open, setOpen] = useState(false);
  const calc = (v) => M.loan({ ...v, type, perYear: per });
  return html`<div class="grid g2">
    <${Card} title="How the lender counts"><p class="small">A <b>flat</b> rate charges interest on the whole loan until the end, also on what you already paid back. A <b>reducing</b> rate only counts what is left. The same number on paper can cost almost twice as much.</p>
      <div class="col mt"><${Seg} value=${type} onChange=${setType} options=${[{ id: 'flat', label: 'Flat rate' }, { id: 'reducing', label: 'Reducing rate' }]} />
        <${Seg} value=${per} onChange=${setPer} options=${[{ id: 52, label: 'Weekly' }, { id: 26, label: 'Every 2 weeks' }, { id: 12, label: 'Monthly' }]} /></div>
      <p class="tiny faint mt">Microfinance groups often charge a flat rate, a fee and savings that are held back. Enter them all to compare lenders by the real yearly cost.</p></${Card}>
    <${Calc} title="Loan plan" sub=${type === 'flat' ? 'flat rate' : 'reducing rate'} fields=${[['amount', 'Loan', 10000, u], ['rate', 'Interest a year', 24, '%'], ['count', 'Instalments', 12], ['fee', 'Fee', 1, '%'], ['held', 'Savings held back', 5, '%']]}
      run=${(v) => { const r = calc(v); return r && [['Each instalment', $(r.pay), true], ['Real yearly cost (APR)', pc(r.apr)], ['With compounding', pc(r.ear)], ['You really receive', $(r.received)], ['Total interest and fees', $(r.cost)], ['You pay back', $(r.paid)]]; }}
      more=${(v) => html`<${Btn} size="sm" icon="calendar" onClick=${() => setOpen(!open)}>${open ? 'Hide the plan' : 'Show the plan'}</${Btn}>
        ${open && html`<div class="plan mt"><${Table} tall rows=${calc(v).rows} rowKey=${(r) => r.n} limit=${1200} cols=${[{ key: 'n', label: 'No.' }, { key: 'pay', label: 'Pay', cls: 'num', render: (r) => $(r.pay) }, { key: 'interest', label: 'Interest', cls: 'num', render: (r) => $(r.interest) },
          { key: 'capital', label: 'Loan', cls: 'num', render: (r) => $(r.capital) }, { key: 'left', label: 'Left', cls: 'num', render: (r) => $(Math.max(0, r.left)) }]} /></div>`}`} />
  </div>`;
}

function Economy({ F, q }) {
  const d = useData('/api/finance/pro?' + q, F), $ = cash(F.cur), u = SYM[F.cur];
  const [s, setS] = useState({ sales: 0, prices: 0, fx: 0 });
  const [flows, setFlows] = useState('-5000, 1500, 1800, 2000, 1200');
  const [rate, setRate] = useState('10');
  const list = flows.split(/[;,\n]+\s*|\s+/).filter(Boolean).map(Number), good = list.length > 1 && list.length <= 200 && list.every(Number.isFinite) && Number.isFinite(Number(rate)) && Number(rate) > -100;
  const npv = good ? M.npv(Number(rate) / 100, list) : null, irr = good ? M.irr(list) : null;
  const mix = d && d.mix, w = mix && M.whatIf(mix, s), any = mix && (mix.income || mix.costs);
  return html`<div class="grid g2">
    <${Card} cls="span2" title="What if?" sub="your average month, from the last 3 full months">${!d ? html`<${Loading} rows=${2} />` : !any ? html`<p class="muted small">There are no entries in the last three full months yet.</p>` : html`<div class="grid g2"><div class="col">
        ${[['sales', 'Your sales change'], ['prices', 'Prices you pay change (inflation)'], ['fx', 'Foreign currencies against ' + F.cur]].map(([k, l]) => html`<label class="fld">${html`<span class="row"><span class="grow">${l}</span><b>${s[k] > 0 ? '+' : ''}${s[k]}%</b></span>`}<input type="range" min="-50" max="50" value=${s[k]} onInput=${(e) => setS({ ...s, [k]: Number(e.target.value) })} /></label>`)}</div>
      <dl class="kv ans"><dt>Income</dt><dd><b>${money(Math.round(w.income), F.cur)}</b></dd><dt>Costs</dt><dd><b>${money(Math.round(w.costs), F.cur)}</b></dd><dt>Left over</dt><dd><b class="big-num">${money(Math.round(w.profit), F.cur)}</b></dd><dt>Compared with now</dt><dd><b>${w.change > 0 ? '+' : ''}${money(Math.round(w.change), F.cur)}</b></dd></dl></div>`}</${Card}>
    <${Calc} title="Inflation" sub="what money loses" fields=${[['amount', 'Amount today', 1000, u], ['rate', 'Inflation a year', 9, '%'], ['years', 'Years', 5]]}
      run=${(v) => { const r = M.inflation(v); return r && [['Will buy only what', $(r.worth) + ' buys today', true], ['Lost', pc(r.lost)], ['Needed to keep up', $(r.need)]]; }} />
    <${Calc} title="Growth" sub="saving with interest" fields=${[['start', 'Start', 1000, u], ['monthly', 'Each month', 100, u], ['rate', 'Return a year', 8, '%'], ['years', 'Years', 5], ['inflation', 'Inflation', 5, '%']]}
      run=${(v) => { const r = M.grow(v); return r && [['You will have', $(r.end), true], ['Paid in', $(r.put)], ['Growth', $(r.gain)], ['In today\'s money', $(r.today)], ['Real return', pc(r.real, 2)]]; }} />
    <${Calc} title="Price elasticity" sub="should you raise your price?" fields=${[['p1', 'Old price', 50, u], ['q1', 'Sold', 100], ['p2', 'New price', 60, u], ['q2', 'Sold', 90]]}
      run=${(v) => { const r = M.elasticity(v); return r && [['Elasticity', n1(r.e, 2), true], ['Means', Math.abs(r.e) < 1 ? 'Buyers mind little' : 'Buyers react strongly'], ['Revenue', `${$(r.before)} → ${$(r.after)}`], ['Change', $(r.change)]]; }} />
    <${Card} title="Is the project worth it?" sub="NPV and IRR"><div class="calc"><label class="fld wide">Money per year, the first one is today<input class="inp" value=${flows} onInput=${(e) => setFlows(e.target.value)} /></label>
        <label class="fld">Return you want<span class="unit"><input class="inp" inputmode="decimal" value=${rate} onInput=${(e) => setRate(e.target.value)} /><em>%</em></span></label></div>
      ${good ? html`<dl class="kv ans"><dt>Value today (NPV)</dt><dd><b class="big-num">${$(npv)}</b></dd><dt>Own return (IRR)</dt><dd><b>${irr == null ? '—' : pc(irr * 100)}</b></dd><dt>Answer</dt><dd><b>${npv >= 0 ? 'Better than the return you want' : 'Less than the return you want'}</b></dd></dl>` : html`<p class="muted small ans">Write the amounts with commas, money you spend with a minus.</p>`}</${Card}>
  </div>`;
}

// ------------------------------------------------------------ check of the books

function Check({ F, q }) {
  const d = useData('/api/finance/pro/check?' + q, F);
  if (!d) return html`<${Loading} rows=${6} />`;
  const open = (r) => openModal(TxView, { F, id: r.id }).then((changed) => changed && F.refresh());
  const todo = d.checks.filter((c) => c.count > 0), fine = d.checks.filter((c) => !c.count);
  return html`<div>
    <div class="grid g3 mb"><${Stat} k="Entries read" icon="scan-search" v=${d.entries.toLocaleString('en-US')} s="in this period" /><${Stat} k="Checks passed" icon="shield-check" v=${d.passed + ' / ' + d.checks.length} s=${todo.length ? 'the rest is below' : 'nothing to fix'} />
      <${Stat} k="To look at" icon="list-checks" v=${todo.reduce((a, c) => a + c.count, 0).toLocaleString('en-US')} s="may be fine, please check" /></div>
    <${Card} title="Book check" sub="helps with tidy books, it is not an official audit" right=${html`<${Files} id="check" q=${q} />`}>
      ${todo.map((c, i) => html`<details class="fold chk" open=${i === 0}><summary><b>${c.title}</b><span class="pill">${c.count}</span><span class="small muted">${c.why}</span></summary>
        <ul class="list">${c.rows.map((r) => html`<li><span class="small faint">${fmtDate(r.date)}</span><span class="grow ellip">${r.title}${r.note && html` <span class="small muted">${r.note}</span>`}</span>${r.currency && html`<b class="small">${money(r.amount, r.currency)}</b>`}
          ${r.id > 0 && html`<${Btn} size="sm" kind="ghost" onClick=${() => open(r)}>Open</${Btn}>`}</li>`)}</ul>${c.count > c.rows.length && html`<p class="small muted">and ${c.count - c.rows.length} more</p>`}</details>`)}
      <ul class="passed">${fine.map((c) => html`<li title=${c.why}><${Icon} n="circle-check" />${c.title}</li>`)}</ul></${Card}></div>`;
}

import { html, useState, useEffect, Card, Btn, Icon, Banner, Seg, toastError, get } from '../../core.js';
import { money, fmtDate, PRESETS, presetRange, CURS, dl, ENV_LABEL, today } from './fcore.js';

function cellText(c, row, rep) {
  const v = row[c.key];
  if (v == null || v === '') return '';
  if (c.type === 'money') {
    if (typeof v === 'object') return money(v.v, v.cur);
    return money(v, row._cur || rep.currency);
  }
  if (c.type === 'pct') return (Math.round(v * 10) / 10) + '%';
  if (c.type === 'date') return /^\d{4}-\d\d-\d\d$/.test(v) ? fmtDate(v) : v;
  if (c.type === 'int') return row._style && !v ? '' : Number(v).toLocaleString();
  return String(v);
}

export function ReportView({ rep }) {
  const right = (c) => c.type === 'money' || c.type === 'int' || c.type === 'pct';
  return html`<div>
    ${rep.warnings.map((w) => html`<${Banner} kind="warn">${w}</${Banner}>`)}
    <div class="tbl-wrap tall"><table class="tbl rep"><thead><tr>${rep.columns.map((c) => html`<th class=${right(c) ? 'num' : ''}>${c.label}</th>`)}</tr></thead>
      <tbody>${rep.rows.map((r) => {
        const st = r._style || '';
        if (st === 'head') return html`<tr class="group"><td colspan=${rep.columns.length}>${cellText(rep.columns[0], r, rep)}</td></tr>`;
        if (st === 'note') {
          let k = rep.columns.findIndex((c, i) => i > 0 && r[c.key] != null && r[c.key] !== '');
          if (k < 1) k = rep.columns.length;
          return html`<tr class="r-note"><td colspan=${k}>${cellText(rep.columns[0], r, rep)}</td>${rep.columns.slice(k).map((c) => html`<td class=${right(c) ? 'num' : ''}>${cellText(c, r, rep)}</td>`)}</tr>`;
        }
        return html`<tr class=${'r-' + st}>${rep.columns.map((c) => {
          const t = cellText(c, r, rep);
          const neg = c.type === 'money' && (typeof r[c.key] === 'object' && r[c.key] ? r[c.key].v < 0 : r[c.key] < 0);
          return html`<td class=${(right(c) ? 'num ' : '') + (neg ? 'bad' : '')}>${t}</td>`;
        })}</tr>`;
      })}</tbody></table></div>
    ${rep.basis && html`<p class="small muted mt">${rep.basis}</p>`}
    ${rep.notes.map((n) => html`<p class="small muted">${n}</p>`)}
  </div>`;
}

export function Reports({ F }) {
  const list = F.meta.reports;
  const [id, setId] = useState(F.params.id || 'pnl');
  const info = list.find((r) => r.id === id) || list[0];
  const [preset, setPreset] = useState('month');
  const [range, setRange] = useState(presetRange('month'));
  const [month, setMonth] = useState(today().slice(0, 7));
  const [year, setYear] = useState(today().slice(0, 4));
  const [asOf, setAsOf] = useState(today());
  const [cur, setCur] = useState('');
  const [group, setGroup] = useState('category');
  const [rep, setRep] = useState(null);
  const [busy, setBusy] = useState(false);
  const currency = cur || F.cur;
  const params = () => {
    let from = range[0], to = range[1], g = group;
    if (id === 'monthly' || id === 'budget') { from = month + '-01'; to = from; }
    if (id === 'annual') { from = year + '-01-01'; to = year + '-12-31'; g = year; }
    if (id === 'balances') { from = asOf; to = asOf; }
    if (id === 'receivables' || id === 'outstanding' || id === 'exposure') { from = ''; to = ''; }
    return `env=${F.env}&currency=${currency}&from=${from}&to=${to}&group=${g}`;
  };
  useEffect(() => {
    let live = true; setBusy(true);
    get(`/api/finance/reports/${id}?${params()}`).then((r) => live && setRep(r)).catch((e) => live && (toastError(e), setRep(null))).finally(() => live && setBusy(false));
    return () => { live = false; };
  }, [id, F.env, currency, range[0], range[1], month, year, asOf, group, F.tick]);
  const businessOnly = id === 'receivables' || id === 'outstanding';
  return html`<div class="fin-reports">
    <div class="rep-list">${list.map((r) => html`<button class=${'rep-item' + (r.id === id ? ' on' : '')} onClick=${() => setId(r.id)}><b>${r.title.replace(' (Profit & Loss, cash basis)', '')}</b><span>${r.desc}</span></button>`)}</div>
    <div style="min-width:0">
      <${Card}>
        <div class="row wrap">
          <div class="grow" style="min-width:200px"><h2 style="margin:0">${info.title}</h2><div class="small muted">${rep ? rep.subtitle : '…'}</div></div>
          <span class="faint small">Download:</span>
          ${['pdf', 'xlsx', 'csv'].map((x) => html`<a class="btn sm" href=${dl(`/api/finance/reports/${id}/export?${params()}&format=${x}`)} download><${Icon} n=${x === 'xlsx' ? 'file-spreadsheet' : x === 'pdf' ? 'file-text' : 'download'} cls="sm" />${x === 'xlsx' ? 'Excel' : x.toUpperCase()}</a>`)}
        </div>
        <div class="row wrap mt">
          ${info.range && html`<${Seg} value=${preset} onChange=${(p) => { setPreset(p); if (p !== 'custom') setRange(presetRange(p)); }} options=${PRESETS} />
            ${preset === 'custom' && html`<input class="inp" type="date" value=${range[0]} onInput=${(e) => setRange([e.target.value, range[1]])} /><input class="inp" type="date" value=${range[1]} onInput=${(e) => setRange([range[0], e.target.value])} />`}`}
          ${(id === 'monthly' || id === 'budget') && html`<label class="row small">Month <input class="inp" type="month" value=${month} onInput=${(e) => setMonth(e.target.value || today().slice(0, 7))} /></label>`}
          ${id === 'annual' && html`<label class="row small">Year <input class="inp" type="number" min="2000" max="2100" style="width:90px" value=${year} onInput=${(e) => setYear(e.target.value)} /></label>`}
          ${id === 'balances' && html`<label class="row small">On <input class="inp" type="date" value=${asOf} onInput=${(e) => setAsOf(e.target.value || today())} /></label>`}
          ${(id === 'income' || id === 'expense') && html`<${Seg} value=${group} onChange=${setGroup} options=${[{ id: 'category', label: 'By category' }, { id: 'contact', label: id === 'income' ? 'By customer' : 'By vendor' }, { id: 'month', label: 'By month' }, { id: 'list', label: 'List' }]} />`}
          <span class="grow"></span>
          ${!['receivables', 'outstanding', 'cashflow'].includes(id) && html`<select class="inp" value=${currency} onChange=${(e) => setCur(e.target.value)} title="Report currency">${CURS.map((c) => html`<option value=${c}>${c}${c === F.cur ? ' (default)' : ''}</option>`)}</select>`}
          <span class="pill">${businessOnly ? 'Business' : ENV_LABEL[F.env]}</span>${busy && html`<${Icon} n="refresh-cw" cls="spin sm" />`}
        </div>
      </${Card}>
      <div class="mt">${rep ? html`<${ReportView} rep=${rep} />` : html`<p class="muted">Loading…</p>`}</div>
    </div>
  </div>`;
}

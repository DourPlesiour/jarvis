import { html, useState, useEffect, useRef, Card, Btn, Icon, Banner, Empty, Table, Modal, Seg, openModal, confirmBox, toast, toastError, get, post, del, useFlip } from '../../core.js';
import { money, amt, fmtDate, dl, CURS, ENV_LABEL, AccountSelect, Attachments, AuditList, readableRate, fmtRate, quotePair } from './fcore.js';
import { TxEditor, TransferEditor } from './editors.js';
import { InvoiceView } from './invoices.js';
import { SplitDialog, moveEntries, other } from './share.js';

export function TxView({ F, id, close }) {
  const [d, setD] = useState(null);
  const load = () => get('/api/finance/transactions/' + id).then(setD).catch(toastError);
  useEffect(() => { load(); }, [id]);
  if (!d) return html`<${Modal} title="Transaction" close=${close}><p class="muted">Loading…</p></${Modal}>`;
  const t = d.transaction;
  const edit = async () => { const r = await openModal(TxEditor, { F, tx: t }); if (r) { load(); } };
  const remove = async () => {
    const what = t.transferId ? 'this transfer (both sides' + (t.kind === 'expense' ? ' and its fee' : '') + ')' : `“${t.title}”`;
    if (await confirmBox({ title: 'Move to Trash?', confirmText: 'Move to Trash', body: html`<p>${what} will be moved to Trash and stop counting in balances and reports. You can restore it from Finance › Settings › Trash.</p>${t.invoiceNumber ? html`<p class="warn">Invoice ${t.invoiceNumber} will show this amount as unpaid again.</p>` : ''}` })) {
      try { await del('/api/finance/transactions/' + t.id); toast('Moved to Trash', 'info', 6000, () => post(`/api/finance/transactions/${t.id}/restore`).then(() => F.refresh()).catch(toastError)); close(true); } catch (e) { toastError(e); }
    }
  };
  const restore = async () => { try { await post(`/api/finance/transactions/${t.id}/restore`); toast('Restored', 'ok'); load(); } catch (e) { toastError(e); } };
  const free = !t.deletedAt && t.kind !== 'transfer' && !t.transferId && !t.billId;
  const move = async () => { const r = await moveEntries(F, [t.id], other(t.env)); if (r) load(); };
  const split = async () => { if (await openModal(SplitDialog, { F, t })) load(); };
  const join = async () => { try { const r = await post(`/api/finance/transactions/${t.id}/join`); toast('Joined', 'ok', 2000); if (r.id === t.id) load(); else close(true); } catch (e) { toastError(e); } };
  const conv = Object.entries(t.converted || {}).filter(([c, v]) => v != null && c !== t.currency);
  return html`<${Modal} wide title=${t.title} icon=${t.kind === 'transfer' ? 'arrow-left-right' : t.flow === 'in' ? 'arrow-down-left' : 'arrow-up-right'} close=${close} footer=${html`
      ${t.deletedAt ? html`<${Btn} icon="archive-restore" kind="primary" onClick=${restore}>Restore</${Btn}>` : html`<${Btn} kind="danger" icon="trash-2" onClick=${remove}>Delete</${Btn}>`}
      ${free && html`<${Btn} icon="arrow-left-right" onClick=${move}>Move to ${ENV_LABEL[other(t.env)]}</${Btn}>${t.splitId ? html`<${Btn} icon="merge" onClick=${join}>Join parts</${Btn}>` : html`<${Btn} icon="split" onClick=${split}>Split</${Btn}>`}`}
      <span class="grow"></span>${!t.deletedAt && t.kind !== 'transfer' && !t.transferId && html`<${Btn} icon="pencil" onClick=${edit}>Edit</${Btn}>`}<${Btn} onClick=${() => close(true)}>Close</${Btn}>`}>
    ${t.deletedAt && html`<${Banner} kind="warn">In Trash since ${new Date(t.deletedAt).toLocaleString('en-GB')}. It doesn't count anywhere until restored.</${Banner}>`}
    <div class="grid g2">
      <dl class="kv">
        <dt>Type</dt><dd>${t.kind === 'transfer' ? 'Transfer ' + (t.flow === 'in' ? 'in' : 'out') : t.kind === 'income' ? 'Income' : 'Expense'} · ${ENV_LABEL[t.env]}</dd>
        <dt>Amount</dt><dd><b>${amt(t.amount, t.currency)}</b></dd>
        ${t.currency !== t.accountCurrency && html`<dt>In the account</dt><dd>${amt(t.accountAmount, t.accountCurrency)}</dd>`}
        <dt>Date</dt><dd>${fmtDate(t.date)}</dd><dt>Account</dt><dd>${t.accountName}${t.accountEnv && t.accountEnv !== t.env ? html` <span class="pill info">${ENV_LABEL[t.accountEnv]} account</span>` : ''}</dd>
        ${t.splitId > 0 && html`<dt>Split</dt><dd>One part of a shared entry</dd>`}
        ${t.categoryName && html`<dt>Category</dt><dd>${t.categoryName}</dd>`}${t.contactName && html`<dt>${t.flow === 'in' ? 'From' : 'To'}</dt><dd>${t.contactName}</dd>`}
        ${t.invoiceNumber && html`<dt>Invoice</dt><dd><a onClick=${() => openModal(InvoiceView, { F, id: t.invoiceId })}>${t.invoiceNumber}</a> (payment)</dd>`}
        ${t.billTitle && html`<dt>Bill</dt><dd>${t.billTitle}</dd>`}
        ${t.paymentMethod && html`<dt>Method</dt><dd>${t.paymentMethod}</dd>`}${t.project && html`<dt>Project</dt><dd>${t.project}</dd>`}
        ${t.recurringId > 0 && html`<dt>Source</dt><dd>Recurring item</dd>`}
        ${t.description && html`<dt>Notes</dt><dd style="white-space:pre-line">${t.description}</dd>`}
      </dl>
      <div>
        <div class="section-t" style="margin-top:0">Exchange rates frozen with this entry</div>
        ${t.fx.usdBdt ? html`<p class="small">1 USD = ${t.fx.usdBdt} BDT = ${t.fx.usdAud} AUD <span class="pill">${t.fx.source}</span></p>
          <ul class="list">${conv.map(([c, v]) => html`<li><span class="grow small">In ${c}</span><span class="small">${money(v, c)}</span></li>`)}</ul>
          <p class="tiny faint">These values never change, even when rates move later.</p>` : html`<p class="small warn">Recorded without an exchange rate (offline). It's shown only in ${t.currency} until you fill in rates in Settings.</p>`}
        <div class="section-t">Receipts & documents</div>
        <${Attachments} owner="transaction" id=${t.id} list=${d.attachments} reload=${load} />
      </div>
    </div>
    <details class="fold mt"><summary>Change history</summary><${AuditList} rows=${d.audit} /></details>
  </${Modal}>`;
}

const KINDS = [{ id: '', label: 'All' }, { id: 'income', label: 'Income' }, { id: 'expense', label: 'Expenses' }, { id: 'transfer', label: 'Transfers' }];

export function Transactions({ F }) {
  const p = F.params;
  const [f, setF] = useState({ kind: p.kind || '', account: Number(p.account) || 0, category: Number(p.category) || 0, from: p.from || '', to: p.to || '', q: '', currency: '', sort: '', desc: true, trash: false });
  const [data, setData] = useState(null);
  const [limit, setLimit] = useState(200);
  const [sel, setSel] = useState(new Set());
  const u = (k, v) => { setF((o) => ({ ...o, [k]: v })); setLimit(200); };
  const qs = () => `env=${F.env}&kind=${f.kind}&account=${f.account || ''}&category=${f.category || ''}&from=${f.from}&to=${f.to}&q=${encodeURIComponent(f.q)}&currency=${f.currency}&sort=${f.sort}&desc=${f.desc ? 1 : ''}&trash=${f.trash ? 1 : ''}`;
  const load = () => get(`/api/finance/transactions?${qs()}&limit=${limit}`).then(setData).catch(toastError);
  useEffect(() => setSel(new Set()), [JSON.stringify(f), F.env]);
  useEffect(() => { const t = setTimeout(load, f.q ? 200 : 0); return () => clearTimeout(t); }, [JSON.stringify(f), limit, F.env, F.tick]);
  useEffect(() => { if (p.open) { const id = Number(p.open); history.replaceState(null, '', location.hash.replace(/[?&]open=\d+/, '')); openModal(TxView, { F, id }).then(load); } }, [p]);
  const view = (t) => openModal(TxView, { F, id: t.id }).then(() => { load(); F.refresh(); });
  const cats = F.meta.categories.filter((c) => (F.env === 'all' || c.env === F.env) && (!f.kind || f.kind === 'transfer' || c.kind === f.kind));
  const sortBy = (s) => setF((o) => ({ ...o, sort: s, desc: o.sort === s ? !o.desc : s !== 'title' }));
  const th = (s, l, cls = '') => html`<th class=${'sortable ' + cls} onClick=${() => sortBy(s)}>${l}${f.sort === s || (!f.sort && s === 'date') ? (f.desc ? ' ▼' : ' ▲') : ''}</th>`;
  const rows = data ? data.rows : [];
  const body = useRef(null);
  useFlip(body, data);
  const pickable = (t) => !t.deletedAt && t.kind !== 'transfer' && !t.transferId && !t.billId;
  const can = rows.filter(pickable), allOn = can.length > 0 && can.every((t) => sel.has(t.id));
  const flip = (id) => { const s = new Set(sel); if (s.has(id)) s.delete(id); else s.add(id); setSel(s); };
  const moveSel = async (env) => { const r = await moveEntries(F, [...sel], env); if (r) { setSel(new Set()); load(); F.refresh(); } };
  return html`<div>
    <div class="row wrap mb">
      <${Seg} value=${f.kind} onChange=${(k) => u('kind', k)} options=${KINDS} />
      <input class="inp" style="width:220px" placeholder="Search title, amount, invoice, notes…" value=${f.q} onInput=${(e) => u('q', e.target.value)} />
      <span style="width:180px"><${AccountSelect} accounts=${F.meta.accounts} env=${F.env} value=${f.account} placeholder="All accounts" onChange=${(id) => u('account', id)} /></span>
      <select class="inp" value=${f.category || ''} onChange=${(e) => u('category', Number(e.target.value))}><option value="">All categories</option>${cats.map((c) => html`<option value=${c.id}>${c.name}${F.env === 'all' ? ' (' + c.env + ')' : ''}</option>`)}</select>
      <select class="inp" value=${f.currency} onChange=${(e) => u('currency', e.target.value)}><option value="">Any currency</option>${CURS.map((c) => html`<option>${c}</option>`)}</select>
      <input class="inp" type="date" title="From" value=${f.from} onInput=${(e) => u('from', e.target.value)} /><input class="inp" type="date" title="To" value=${f.to} onInput=${(e) => u('to', e.target.value)} />
      ${(f.q || f.account || f.category || f.from || f.to || f.currency) && html`<${Btn} size="sm" kind="ghost" icon="x" onClick=${() => setF({ ...f, q: '', account: 0, category: 0, from: '', to: '', currency: '' })}>Clear</${Btn}>`}
    </div>
    <div class="row wrap mb small">
      ${data && html`<span class="chip">${data.total.toLocaleString()} entr${data.total === 1 ? 'y' : 'ies'}</span>
        ${f.kind !== 'expense' && f.kind !== 'transfer' && html`<span class="chip">Income <b class="ok">${money(data.sums.income, data.sumCurrency)}</b></span>`}
        ${f.kind !== 'income' && f.kind !== 'transfer' && html`<span class="chip">Expenses <b>${money(data.sums.expense, data.sumCurrency)}</b></span>`}
        ${!f.kind && html`<span class="chip">Net <b class=${data.sums.income - data.sums.expense < 0 ? 'bad' : ''}>${money(data.sums.income - data.sums.expense, data.sumCurrency)}</b></span>`}
        ${data.unconverted > 0 && html`<span class="chip warn" title="Recorded offline without a rate">${data.unconverted} not converted</span>`}`}
      <span class="grow"></span>
      <label class="chk small"><input type="checkbox" checked=${f.trash} onChange=${(e) => u('trash', e.target.checked)} /> Show Trash</label>
      <span class="faint">Export:</span>${['csv', 'xlsx', 'pdf'].map((x) => html`<a class="btn sm" href=${dl(`/api/finance/transactions/export?${qs()}&format=${x}`)} download>${x.toUpperCase()}</a>`)}
    </div>
    ${sel.size > 0 && html`<div class="bulk"><b class="grow">${sel.size} selected</b>${F.env !== 'personal' && html`<${Btn} icon="user" onClick=${() => moveSel('personal')}>Move to Personal</${Btn}>`}${F.env !== 'business' && html`<${Btn} icon="building-2" onClick=${() => moveSel('business')}>Move to Business</${Btn}>`}<${Btn} kind="ghost" onClick=${() => setSel(new Set())}>Clear</${Btn}></div>`}
    ${rows.length === 0 ? html`<${Card}><${Empty} icon="banknote" title=${data ? (f.trash ? 'Trash is empty' : 'No transactions match') : 'Loading…'} action=${!f.trash && html`<div class="row"><${Btn} icon="arrow-down-left" onClick=${() => F.actions.income()}>Add income</${Btn}><${Btn} icon="arrow-up-right" onClick=${() => F.actions.expense()}>Add expense</${Btn}><${Btn} icon="arrow-left-right" onClick=${() => F.actions.transfer()}>Transfer</${Btn}></div>`}></${Empty}></${Card}>`
      : html`<div class="tbl-wrap tall"><table class="tbl"><thead><tr><th style="width:30px"><input type="checkbox" aria-label="Select all" checked=${allOn} disabled=${!can.length} onChange=${() => setSel(allOn ? new Set() : new Set(can.map((t) => t.id)))} /></th>${th('date', 'Date')}${th('title', 'Description')}${th('category', 'Category')}${th('account', 'Account')}<th>Customer / vendor</th>${th('amount', 'Amount', 'num')}<th class="num">In ${data.sumCurrency}</th><th></th></tr></thead>
        <tbody ref=${body}>${rows.map((t) => {
          const out = t.flow === 'out';
          const conv = t.converted && t.converted[data.sumCurrency];
          return html`<tr key=${t.id} data-k=${t.id} class=${t.deletedAt ? 'faint' : ''} onDblClick=${() => view(t)}>
            <td><input type="checkbox" aria-label=${'Select ' + t.title} checked=${sel.has(t.id)} disabled=${!pickable(t)} onChange=${() => flip(t.id)} /></td>
            <td class="nowrap">${fmtDate(t.date)}</td>
            <td><a onClick=${() => view(t)}>${t.title}</a>${t.invoiceNumber && html` <span class="pill info">${t.invoiceNumber}</span>`}${t.recurringId > 0 && html` <span class="pill" title="From a recurring item">↻</span>`}${t.splitId > 0 && html` <span class="pill" title="One part of a shared entry">split</span>`}${t.attachments > 0 && html` <${Icon} n="paperclip" cls="sm faint" />`}${F.env === 'all' && html` <span class="faint tiny">${ENV_LABEL[t.env]}</span>`}</td>
            <td class="small">${t.kind === 'transfer' ? html`<span class=${'pill' + (/^P2P/.test(t.paymentMethod || '') ? ' l4' : /^Withdrawal/.test(t.paymentMethod || '') ? ' info' : '')}>${/^P2P/.test(t.paymentMethod || '') ? 'P2P' : /^Withdrawal/.test(t.paymentMethod || '') ? 'withdrawal' : 'transfer'}</span>` : t.categoryName || html`<span class="faint">—</span>`}</td>
            <td class="small">${t.accountName}${t.kind !== 'transfer' && t.accountEnv && t.accountEnv !== t.env && html` <span class="pill info" title=${`Uses your ${ENV_LABEL[t.accountEnv]} account`}>${ENV_LABEL[t.accountEnv]}</span>`}</td><td class="small">${t.contactName}</td>
            <td class=${'num ' + (t.kind === 'transfer' ? 'faint' : out ? '' : 'ok')}>${out ? '−' : '+'}${amt(t.amount, t.currency)}${t.currency !== t.accountCurrency && html`<div class="tiny faint">${amt(t.accountAmount, t.accountCurrency)} in account</div>`}</td>
            <td class="num small faint">${t.kind === 'transfer' ? '' : conv != null ? money(conv, data.sumCurrency) : '—'}</td>
            <td class="acts">${t.deletedAt ? html`<${Btn} size="sm" kind="ghost" icon="archive-restore" title="Restore" onClick=${() => post(`/api/finance/transactions/${t.id}/restore`).then(() => { toast('Restored', 'ok'); load(); }).catch(toastError)} />`
              : html`<${Btn} size="sm" kind="ghost" icon="pencil" title="Open" onClick=${() => view(t)} />`}</td></tr>`;
        })}</tbody></table>
        ${data.total > rows.length && html`<div class="more"><${Btn} size="sm" onClick=${() => setLimit(limit + 500)}>Show more (${(data.total - rows.length).toLocaleString()} more)</${Btn}></div>`}</div>`}
    ${f.kind === 'transfer' && html`<${Transfers} F=${F} reload=${load} />`}
  </div>`;
}

function Transfers({ F, reload }) {
  const [rows, setRows] = useState([]);
  const load = () => get('/api/finance/transfers?env=' + F.env).then(setRows).catch(() => {});
  useEffect(() => { load(); }, [F.env, F.tick]);
  const remove = async (t) => { if (await confirmBox({ title: 'Delete this transfer?', body: 'Both sides (and any fee) move to Trash together.', confirmText: 'Move to Trash' })) { await del('/api/finance/transfers/' + t.id).catch(toastError); load(); reload(); F.refresh(); } };
  const rq = (t) => { const [b, q] = quotePair(t.fromCurrency, t.toCurrency); return [b, q]; };
  return html`<${Card} cls="mt" title="Transfers, withdrawals & P2P" sub="each with both sides together" right=${html`<div class="row"><${Btn} size="sm" icon="users" onClick=${() => F.actions.p2p()}>P2P exchange</${Btn}><${Btn} size="sm" icon="arrow-left-right" onClick=${() => F.actions.transfer()}>New transfer</${Btn}></div>`}>
    <${Table} rows=${rows} empty=${html`<p class="muted small">No transfers.</p>`} cols=${[
      { key: 'date', label: 'Date', render: (t) => fmtDate(t.date) },
      { key: 'method', label: 'Type', render: (t) => html`<span class=${'pill' + (t.method === 'p2p' ? ' l4' : t.method === 'withdrawal' ? ' info' : '')}>${t.methodLabel || 'Transfer'}</span>${t.platform && html`<div class="tiny faint">${t.platform}</div>`}` },
      { key: 'fromName', label: 'From', render: (t) => html`${t.fromName} <span class="faint tiny">${t.fromCurrency}</span>` },
      { key: 'toName', label: 'To', render: (t) => html`${t.toName} <span class="faint tiny">${t.toCurrency}</span>` },
      { key: 'fromAmount', label: 'Sent', cls: 'num', render: (t) => amt(t.fromAmount, t.fromCurrency) },
      { key: 'toAmount', label: 'Received', cls: 'num', render: (t) => amt(t.toAmount, t.toCurrency) },
      { key: 'rate', label: 'Your rate', cls: 'num', render: (t) => (t.fromCurrency !== t.toCurrency ? html`${fmtRate(readableRate(t.rate, t.fromCurrency, t.toCurrency))}${t.marketRate && html`<div class="tiny faint">market ${fmtRate(readableRate(t.marketRate, t.fromCurrency, t.toCurrency))}</div>`}` : '') },
      { key: 'fxDiff', label: 'Rate difference', cls: 'num', render: (t) => (t.fxDiff != null && parseFloat(t.fxDiff) !== 0 ? html`<b class=${parseFloat(t.fxDiff) < 0 ? 'bad' : 'ok'}>${amt(t.fxDiff, t.toCurrency, { sign: true })}</b>` : '') },
      { key: 'fee', label: 'Fee', cls: 'num', render: (t) => (t.fee !== '0.00' ? amt(t.fee, t.fromCurrency) : '') },
      { key: 'note', label: 'Note', render: (t) => html`<span class="small muted">${t.note}${t.fromEnv !== t.toEnv ? ' (between ledgers)' : ''}</span>` },
      { label: '', cls: 'acts', render: (t) => html`<${Btn} size="sm" kind="ghost" icon="trash-2" title="Delete" onClick=${() => remove(t)} />` },
    ]} /></${Card}>`;
}

export { TxEditor, TransferEditor };

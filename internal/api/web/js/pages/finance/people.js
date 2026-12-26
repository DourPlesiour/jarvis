// Contacts, accounts & categories, bills.
import { html, useState, useEffect, useRef, Card, Btn, Icon, Banner, Empty, Table, Modal, Seg, openModal, confirmBox, toast, toastError, get, post, del } from '../../core.js';
import { money, amt, toMinor, fmtDate, ENV_LABEL, InvStatus, Attachments } from './fcore.js';
import { ContactEditor, AccountEditor, BillEditor, BillPayDialog } from './editors.js';
import { InvoiceView } from './invoices.js';
import { TxView } from './transactions.js';

// ---------------------------------------------------------------- contacts

function ContactView({ F, id, close }) {
  const [d, setD] = useState(null);
  const load = () => get('/api/finance/contacts/' + id).then(setD).catch(toastError);
  useEffect(() => { load(); }, [id]);
  if (!d) return html`<${Modal} title="Contact" close=${close}><p class="muted">Loading…</p></${Modal}>`;
  const c = d.contact;
  const edit = async () => { if (await openModal(ContactEditor, { F, contact: c })) load(); };
  const remove = async () => { if (await confirmBox({ title: 'Delete ' + c.name + '?', body: 'Only contacts with no invoices, bills or transactions can be deleted. Archive others instead.', confirmText: 'Delete', danger: true })) { try { await del('/api/finance/contacts/' + c.id); toast('Deleted', 'ok'); close(true); } catch (e) { toastError(e); } } };
  return html`<${Modal} wide title=${c.name} icon=${c.kind === 'customer' ? 'users' : 'building-2'} close=${close} footer=${html`<${Btn} kind="danger" icon="trash-2" onClick=${remove}>Delete</${Btn}><span class="grow"></span>
      ${c.kind === 'customer' && html`<${Btn} icon="receipt" onClick=${() => { close(); F.actions.invoice({ customerId: c.id }); }}>New invoice</${Btn}>`}<${Btn} icon="pencil" onClick=${edit}>Edit</${Btn}><${Btn} onClick=${() => close(true)}>Close</${Btn}>`}>
    <div class="grid g2">
      <dl class="kv"><dt>Type</dt><dd>${c.kind === 'customer' ? 'Customer' : 'Vendor'} · ${ENV_LABEL[c.env]}${c.archived ? ' · archived' : ''}</dd>
        ${c.company && html`<dt>Company</dt><dd>${c.company}</dd>`}${c.email && html`<dt>Email</dt><dd><a href=${'mailto:' + c.email}>${c.email}</a></dd>`}${c.phone && html`<dt>Phone</dt><dd>${c.phone}</dd>`}
        ${c.address && html`<dt>Address</dt><dd style="white-space:pre-line">${c.address}</dd>`}${c.currency && html`<dt>Currency</dt><dd>${c.currency}</dd>`}${c.notes && html`<dt>Notes</dt><dd>${c.notes}</dd>`}</dl>
      ${c.kind === 'customer' && html`<div class="grid g3">
        <div class="card stat"><span class="k">Billed</span><span class="v">${amt(c.billed, c.totalsCurrency || 'USD')}</span></div>
        <div class="card stat"><span class="k">Paid</span><span class="v ok">${amt(c.paid, c.totalsCurrency || 'USD')}</span></div>
        <div class="card stat"><span class="k">Outstanding</span><span class=${'v ' + (c.outstanding !== '0.00' ? 'warn' : '')}>${amt(c.outstanding, c.totalsCurrency || 'USD')}</span></div>
        ${c.mixedCurrencies && html`<p class="tiny faint" style="grid-column:span 3">Totals shown for ${c.totalsCurrency} invoices; this customer also has invoices in other currencies (see the list below).</p>`}</div>`}
    </div>
    ${c.kind === 'customer' && html`<div class="section-t">Invoice history</div>
      <${Table} rows=${d.invoices} empty=${html`<p class="muted small">No invoices yet.</p>`} cols=${[
        { key: 'number', label: 'Number', render: (v) => html`<a class="mono" onClick=${() => openModal(InvoiceView, { F, id: v.id }).then(load)}>${v.number}</a>` },
        { key: 'issueDate', label: 'Issued', render: (v) => fmtDate(v.issueDate) }, { key: 'dueDate', label: 'Due', render: (v) => fmtDate(v.dueDate) },
        { key: 'status', label: 'Status', render: (v) => html`<${InvStatus} s=${v.status} />` },
        { key: 'total', label: 'Total', cls: 'num', render: (v) => amt(v.totals.total, v.currency) }, { key: 'outstanding', label: 'Outstanding', cls: 'num', render: (v) => amt(v.outstanding, v.currency) }]} />`}
    ${c.kind === 'vendor' && d.bills.length > 0 && html`<div class="section-t">Bills</div><${Table} rows=${d.bills} cols=${[
      { key: 'title', label: 'Bill' }, { key: 'dueDate', label: 'Due', render: (b) => fmtDate(b.dueDate) }, { key: 'status', label: 'Status', render: (b) => html`<${InvStatus} s=${b.status} />` },
      { key: 'amount', label: 'Amount', cls: 'num', render: (b) => amt(b.amount, b.currency) }]} />`}
    <div class="section-t">Transactions</div>
    <${Table} rows=${d.transactions} empty=${html`<p class="muted small">None.</p>`} cols=${[
      { key: 'date', label: 'Date', render: (t) => fmtDate(t.date) }, { key: 'title', label: 'Description', render: (t) => html`<a onClick=${() => openModal(TxView, { F, id: t.id }).then(load)}>${t.title}</a>` },
      { key: 'accountName', label: 'Account' }, { key: 'amount', label: 'Amount', cls: 'num', render: (t) => (t.flow === 'in' ? '+' : '−') + amt(t.amount, t.currency) }]} />
  </${Modal}>`;
}

export function Contacts({ F }) {
  const [kind, setKind] = useState(F.params.kind || 'customer');
  const [q, setQ] = useState('');
  const [arch, setArch] = useState(false);
  const [rows, setRows] = useState(null);
  const load = () => get(`/api/finance/contacts?kind=${kind}&env=${F.env}&q=${encodeURIComponent(q)}&archived=${arch ? 1 : ''}`).then(setRows).catch(toastError);
  useEffect(() => { const t = setTimeout(load, 150); return () => clearTimeout(t); }, [kind, q, arch, F.env, F.tick]);
  useEffect(() => { if (F.params.open) { const id = Number(F.params.open); history.replaceState(null, '', location.hash.replace(/[?&]open=\d+/, '')); openModal(ContactView, { F, id }).then(load); } }, [F.params]);
  const add = async () => { if (await openModal(ContactEditor, { F, kind })) load(); };
  return html`<div>
    <div class="row wrap mb"><${Seg} value=${kind} onChange=${setKind} options=${[{ id: 'customer', label: 'Customers' }, { id: 'vendor', label: 'Vendors' }]} />
      <input class="inp" style="width:240px" placeholder="Search name, company, email, phone" value=${q} onInput=${(e) => setQ(e.target.value)} />
      <label class="chk small"><input type="checkbox" checked=${arch} onChange=${(e) => setArch(e.target.checked)} /> Include archived</label>
      <span class="grow"></span><${Btn} kind="primary" icon="plus" onClick=${add}>${kind === 'customer' ? 'New customer' : 'New vendor'}</${Btn}></div>
    <${Table} tall rows=${rows || []} empty=${html`<${Empty} icon="users" title=${rows ? 'No ' + kind + 's yet' : 'Loading…'}>${kind === 'customer' ? 'Customers are saved automatically when you create an invoice, or add them here.' : 'Vendors are the people and companies you pay.'}</${Empty}>`} cols=${[
      { key: 'name', label: 'Name', render: (c) => html`<a onClick=${() => openModal(ContactView, { F, id: c.id }).then(load)}>${c.name}</a>${c.archived ? html` <span class="pill">archived</span>` : ''}${F.env === 'all' ? html` <span class="faint tiny">${ENV_LABEL[c.env]}</span>` : ''}` },
      { key: 'company', label: 'Company' }, { key: 'email', label: 'Email', cls: 'small' }, { key: 'phone', label: 'Phone', cls: 'small' },
      ...(kind === 'customer' ? [
        { key: 'invoices', label: 'Invoices', cls: 'num' },
        { key: 'billed', label: 'Billed', cls: 'num', sortVal: (c) => toMinor(c.billed), render: (c) => (c.invoices ? amt(c.billed, c.totalsCurrency) + (c.mixedCurrencies ? ' +' : '') : '') },
        { key: 'paid', label: 'Paid', cls: 'num', sortVal: (c) => toMinor(c.paid), render: (c) => (c.invoices ? amt(c.paid, c.totalsCurrency) : '') },
        { key: 'outstanding', label: 'Outstanding', cls: 'num', sortVal: (c) => toMinor(c.outstanding), render: (c) => (c.outstanding && c.outstanding !== '0.00' ? html`<b class="warn">${amt(c.outstanding, c.totalsCurrency)}</b>` : '') },
      ] : []),
    ]} />
  </div>`;
}

// ---------------------------------------------------------------- accounts

const TYPE_ICON = { cash: 'banknote', bank: 'landmark', mobile: 'smartphone', card: 'wallet', online: 'globe', other: 'wallet' };

function Categories({ F }) {
  const env = F.env === 'all' ? 'personal' : F.env;
  const [e, setE] = useState(env);
  const [kind, setKind] = useState('expense');
  const [name, setName] = useState('');
  const list = F.meta.categories.filter((c) => c.env === e && c.kind === kind);
  const add = async () => { try { await post('/api/finance/categories', { env: e, kind, name }); setName(''); F.refresh(); } catch (er) { toastError(er); } };
  const rename = async (c) => { const n = prompt('Rename category', c.name); if (n && n.trim() && n !== c.name) { try { await post('/api/finance/categories', { ...c, name: n }); F.refresh(); } catch (er) { toastError(er); } } };
  const archive = async (c) => { try { await post('/api/finance/categories', { ...c, archived: !c.archived }); F.refresh(); } catch (er) { toastError(er); } };
  const remove = async (c) => { if (await confirmBox({ title: 'Delete “' + c.name + '”?', body: 'Only unused categories can be deleted; archive used ones so history keeps its label.', confirmText: 'Delete', danger: true })) { try { await del('/api/finance/categories/' + c.id); F.refresh(); } catch (er) { toastError(er); } } };
  return html`<${Card} cls="mt" title="Categories" right=${html`<${Seg} value=${e} onChange=${setE} options=${[{ id: 'personal', label: 'Personal' }, { id: 'business', label: 'Business' }]} /><${Seg} value=${kind} onChange=${setKind} options=${[{ id: 'income', label: 'Income' }, { id: 'expense', label: 'Expense' }]} />`}>
    <div class="chips">${list.map((c) => html`<span class=${'chip' + (c.archived ? ' faint' : '')}>${c.name}<span class="faint tiny">${c.uses || ''}</span>
      <a title="Rename" onClick=${() => rename(c)}><${Icon} n="pencil" cls="sm" /></a><a title=${c.archived ? 'Unarchive' : 'Archive'} onClick=${() => archive(c)}><${Icon} n=${c.archived ? 'archive-restore' : 'archive'} cls="sm" /></a>
      ${!c.uses && html`<a title="Delete" onClick=${() => remove(c)}><${Icon} n="x" cls="sm" /></a>`}</span>`)}</div>
    <div class="row mt"><input class="inp" style="width:240px" placeholder=${'New ' + kind + ' category'} value=${name} onInput=${(ev) => setName(ev.target.value)} onKeyDown=${(ev) => ev.key === 'Enter' && name.trim() && add()} />
      <${Btn} icon="plus" disabled=${!name.trim()} onClick=${add}>Add</${Btn}></div>
  </${Card}>`;
}

export function Accounts({ F }) {
  const [arch, setArch] = useState(false);
  const [rows, setRows] = useState(null);
  const [asOf, setAsOf] = useState('');
  const load = () => get(`/api/finance/accounts?env=${F.env}&archived=${arch ? 1 : ''}&asOf=${asOf}`).then(setRows).catch(toastError);
  useEffect(() => { load(); }, [arch, F.env, F.tick, asOf]);
  const edit = async (a) => { if (await openModal(AccountEditor, { F, account: a })) { load(); F.refresh(); } };
  const remove = async (a) => { if (await confirmBox({ title: 'Delete ' + a.name + '?', danger: true, confirmText: 'Delete', body: 'Only accounts with no transactions can be deleted. Archive an account to hide it while keeping its history.' })) { try { await del('/api/finance/accounts/' + a.id); toast('Deleted', 'ok'); load(); F.refresh(); } catch (e) { toastError(e); } } };
  const byCur = {};
  for (const a of rows || []) if (!a.archived) byCur[a.currency] = (byCur[a.currency] || 0) + toMinor(a.balance);
  return html`<div>
    <div class="row wrap mb"><span class="small muted">Balances${asOf ? ' on ' + fmtDate(asOf) : ' today'} in each account's own currency.</span>
      <input class="inp" type="date" title="Balances on a date" value=${asOf} onInput=${(e) => setAsOf(e.target.value)} />
      ${Object.entries(byCur).map(([c, v]) => html`<span class="chip">${c} total <b>${money(v, c)}</b></span>`)}
      <span class="grow"></span><label class="chk small"><input type="checkbox" checked=${arch} onChange=${(e) => setArch(e.target.checked)} /> Show archived</label>
      <${Btn} icon="arrow-left-right" onClick=${() => F.actions.transfer()}>Transfer</${Btn}><${Btn} kind="primary" icon="plus" onClick=${() => F.actions.account()}>Add account</${Btn}></div>
    ${rows && rows.length === 0 ? html`<${Card}><${Empty} icon="wallet" title="No accounts yet" action=${html`<${Btn} kind="primary" icon="plus" onClick=${() => F.actions.account()}>Add account</${Btn}>`}>Add cash, bank accounts, bKash, Nagad, Rocket, PayPal, Wise or anything else that holds money.</${Empty}></${Card}>`
      : html`<div class="tiles">${(rows || []).map((a) => html`<div class=${'tile' + (a.archived ? ' faint' : '')} onClick=${() => F.go('transactions', { account: a.id })} title="Show this account's transactions">
        <div class="row"><div class="icon-box"><${Icon} n=${TYPE_ICON[a.type] || 'wallet'} /></div><div class="grow" style="min-width:0"><div class="ttl ellip">${a.name}</div><div class="sub">${a.type} · ${a.currency} · ${ENV_LABEL[a.env]}${a.archived ? ' · archived' : ''}</div></div></div>
        <div class=${'acc-bal ' + (toMinor(a.balance) < 0 ? 'bad' : '')}>${amt(a.balance, a.currency)}</div>
        <div class="tiny faint">${a.txCount} transaction${a.txCount === 1 ? '' : 's'} · opening ${amt(a.opening, a.currency)} on ${fmtDate(a.openingDate)}</div>
        <div class="ops" onClick=${(e) => e.stopPropagation()}><${Btn} size="sm" kind="ghost" icon="pencil" title="Edit" onClick=${() => edit(a)} />${a.txCount === 0 && html`<${Btn} size="sm" kind="ghost" icon="trash-2" title="Delete" onClick=${() => remove(a)} />`}</div>
      </div>`)}</div>`}
    <${Categories} F=${F} />
  </div>`;
}

// ---------------------------------------------------------------- bills

function BillView({ F, id, close }) {
  const [d, setD] = useState(null);
  const load = () => get('/api/finance/bills/' + id).then(setD).catch(toastError);
  useEffect(() => { load(); }, [id]);
  if (!d) return html`<${Modal} title="Bill" close=${close}><p class="muted">Loading…</p></${Modal}>`;
  const b = d.bill;
  const act = async (fn, m) => { try { await fn(); toast(m, 'ok'); load(); } catch (e) { toastError(e); } };
  return html`<${Modal} wide title=${b.title} icon="receipt" close=${close} footer=${html`
      ${b.paid === '0.00' && b.status !== 'cancelled' && html`<${Btn} kind="danger" icon="ban" onClick=${() => act(() => post(`/api/finance/bills/${b.id}/cancel`), 'Cancelled')}>Cancel bill</${Btn}>`}
      ${b.paid === '0.00' && html`<${Btn} kind="danger" icon="trash-2" onClick=${async () => { if (await confirmBox({ title: 'Delete bill?', body: b.title, confirmText: 'Delete', danger: true })) { await del('/api/finance/bills/' + b.id).catch(toastError); close(true); } }}>Delete</${Btn}>`}
      <span class="grow"></span>${b.status !== 'cancelled' && html`<${Btn} icon="pencil" onClick=${async () => { if (await openModal(BillEditor, { F, bill: b })) load(); }}>Edit</${Btn}>`}
      ${b.outstanding !== '0.00' && html`<${Btn} kind="primary" icon="banknote" onClick=${async () => { if (await openModal(BillPayDialog, { F, bill: b })) load(); }}>Record payment</${Btn}>`}`}>
    <dl class="kv"><dt>Status</dt><dd><${InvStatus} s=${b.status} /></dd><dt>Vendor</dt><dd>${b.vendorName || '—'}</dd><dt>Reference</dt><dd>${b.reference || '—'}</dd>
      <dt>Category</dt><dd>${b.categoryName || '—'}</dd><dt>Dates</dt><dd>${fmtDate(b.issueDate)} · due ${fmtDate(b.dueDate)}</dd>
      <dt>Amount</dt><dd><b>${amt(b.amount, b.currency)}</b> · paid ${amt(b.paid, b.currency)} · outstanding <b>${amt(b.outstanding, b.currency)}</b></dd>${b.notes && html`<dt>Notes</dt><dd>${b.notes}</dd>`}</dl>
    <div class="section-t">Payments</div>
    ${(b.payments || []).length ? html`<ul class="list">${b.payments.map((p) => html`<li><span class="small">${fmtDate(p.date)}</span><span class="grow small muted">${p.accountName}</span><b>${amt(p.amount, p.currency)}</b></li>`)}</ul>` : html`<p class="muted small">No payments yet.</p>`}
    <div class="section-t">Attachments</div><${Attachments} owner="bill" id=${b.id} list=${d.attachments} reload=${load} />
  </${Modal}>`;
}

export function Bills({ F }) {
  const [status, setStatus] = useState('unpaid');
  const [q, setQ] = useState('');
  const [rows, setRows] = useState(null);
  const load = () => get(`/api/finance/bills?env=${F.env}&status=${status}&q=${encodeURIComponent(q)}`).then(setRows).catch(toastError);
  useEffect(() => { const t = setTimeout(load, 120); return () => clearTimeout(t); }, [status, q, F.env, F.tick]);
  useEffect(() => { if (F.params.open) { const id = Number(F.params.open); history.replaceState(null, '', location.hash.replace(/[?&]open=\d+/, '')); openModal(BillView, { F, id }).then(load); } }, [F.params]);
  const add = async () => { if (await openModal(BillEditor, { F })) load(); };
  const tot = {};
  for (const b of rows || []) tot[b.currency] = (tot[b.currency] || 0) + toMinor(b.outstanding);
  return html`<div>
    <div class="row wrap mb"><div class="chips">${[['unpaid', 'Unpaid'], ['overdue', 'Overdue'], ['paid', 'Paid'], ['cancelled', 'Cancelled'], ['', 'All']].map(([k, l]) => html`<span class=${'chip click' + (status === k ? ' on' : '')} onClick=${() => setStatus(k)}>${l}</span>`)}</div>
      <input class="inp" style="width:220px" placeholder="Search bills" value=${q} onInput=${(e) => setQ(e.target.value)} />
      ${Object.entries(tot).filter(([, v]) => v).map(([c, v]) => html`<span class="chip">You owe <b>${money(v, c)}</b></span>`)}
      <span class="grow"></span><${Btn} kind="primary" icon="plus" onClick=${add}>Add bill</${Btn}></div>
    <${Table} tall rows=${rows || []} empty=${html`<${Empty} icon="file-text" title=${rows ? 'No bills here' : 'Loading…'}>Bills are money you owe (payables) — for example a contractor's invoice or rent due. Record the payment when you pay it.</${Empty}>`} cols=${[
      { key: 'title', label: 'Bill', render: (b) => html`<a onClick=${() => openModal(BillView, { F, id: b.id }).then(load)}>${b.title}</a>${F.env === 'all' ? html` <span class="faint tiny">${ENV_LABEL[b.env]}</span>` : ''}` },
      { key: 'vendorName', label: 'Vendor' }, { key: 'dueDate', label: 'Due', render: (b) => html`<span class=${b.status === 'overdue' ? 'bad' : ''}>${fmtDate(b.dueDate)}</span>` },
      { key: 'status', label: 'Status', render: (b) => html`<${InvStatus} s=${b.status} />` },
      { key: 'amount', label: 'Amount', cls: 'num', sortVal: (b) => toMinor(b.amount), render: (b) => amt(b.amount, b.currency) },
      { key: 'outstanding', label: 'Outstanding', cls: 'num', sortVal: (b) => toMinor(b.outstanding), render: (b) => (b.outstanding !== '0.00' ? html`<b>${amt(b.outstanding, b.currency)}</b>` : '') },
      { label: '', cls: 'acts', render: (b) => b.outstanding !== '0.00' && html`<${Btn} size="sm" kind="ghost" icon="banknote" title="Record payment" onClick=${() => openModal(BillPayDialog, { F, bill: b }).then(load)} />` },
    ]} />
  </div>`;
}

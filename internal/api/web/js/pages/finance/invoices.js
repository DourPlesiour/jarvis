import { html, useState, useEffect, useRef, Card, Btn, Icon, Banner, Empty, Table, Modal, openModal, confirmBox, Toggle, toast, toastError, get, post, del } from '../../core.js';
import { amt, money, toMinor, uuid, today, fmtDate, InvStatus, dl, MoneyInput, CurSelect, AccountSelect, CategorySelect, CURS, SYM, Attachments, AuditList } from './fcore.js';
import { PaymentDialog, ContactEditor } from './editors.js';

const blankLine = () => ({ description: '', qty: '1', unitPrice: '', discount: '' });
const TAX_PRESETS = [
  { label: 'Card fee', mode: 'gateway' }, { label: 'Payment gateway fee', mode: 'gateway' }, { label: 'PayPal fee', mode: 'gateway' },
  { label: 'VAT', rate: '15', mode: 'collect' }, { label: 'VAT', rate: '5', mode: 'collect' }, { label: 'GST', rate: '10', mode: 'collect' },
];
const gwHasPct = (v) => parseFloat(v.taxRate) > 0;

/** "Card fee (2.9% + $ 0.30)" from the editor's values. */
export function taxDesc(label, rate, fixed, cur) {
  const parts = [];
  if (parseFloat(rate) > 0) parts.push(String(parseFloat(rate)) + '%');
  if (parseFloat(fixed) > 0) parts.push(amt(fixed, cur));
  return (label || 'Tax') + (parts.length ? ' (' + parts.join(' + ') + ')' : '');
}

/**
 * Tax or payment fee on top of the invoice: a percentage plus a fixed amount
 * (cards usually charge e.g. 2.9% + 0.30). A fee the gateway keeps is paid by
 * the client but is not counted as your income.
 */
function TaxBox({ v, u, T, cur }) {
  const [on, setOn] = useState(() => parseFloat(v.taxRate) > 0 || parseFloat(v.taxFixed) > 0);
  const toggle = (x) => {
    setOn(x);
    if (!x) { u('taxRate', ''); u('taxFixed', ''); u('taxGrossUp', false); } else if (!v.taxLabel) u('taxLabel', 'Card fee');
  };
  const pick = (p) => { u('taxLabel', p.label); u('taxMode', p.mode); if (p.rate) { u('taxRate', p.rate); u('taxFixed', ''); u('taxGrossUp', false); } };
  const gw = v.taxMode === 'gateway';
  return html`<div class=${'tax-box' + (on ? ' on' : '')}>
    <div class="row"><${Toggle} checked=${on} onChange=${toggle} /><b class="grow">Add tax or card fee</b>
      ${on && T && T.tax !== '0.00' && html`<span class="pill info">${v.taxLabel || 'Tax'} ${amt(T.tax, cur)}</span>`}</div>
    ${!on ? html`<span class="tiny faint">For a card / gateway fee (e.g. 2.9% + 0.30) the client pays on top, or VAT / GST. A fee the gateway keeps is not counted as your income.</span>` : html`
      <div class="chips">${TAX_PRESETS.map((p) => html`<button type="button" class=${'chip-b' + (v.taxLabel === p.label && (!p.rate || v.taxRate === p.rate) ? ' on' : '')} onClick=${() => pick(p)}>${p.label}${p.rate ? ' ' + p.rate + '%' : ''}</button>`)}</div>
      <div class="grid g3">
        <label class="fld">Name<input class="inp" value=${v.taxLabel} placeholder="Card fee" onInput=${(e) => u('taxLabel', e.target.value)} /></label>
        <label class="fld">Percent %<input class="inp" inputmode="decimal" value=${v.taxRate} placeholder="e.g. 2.9" onInput=${(e) => u('taxRate', e.target.value)} /></label>
        <label class="fld">+ Fixed (${cur})<${MoneyInput} value=${v.taxFixed} cur=${cur} placeholder="e.g. 0.30" onChange=${(x) => u('taxFixed', x)} /></label>
      </div>
      <div class="fld"><span class="small">Who keeps it?</span>
        <div class="mode-tabs two">
          <button type="button" class=${'mode-tab' + (gw ? ' on' : '')} onClick=${() => u('taxMode', 'gateway')}><${Icon} n="credit-card" cls="sm" />Card company / gateway</button>
          <button type="button" class=${'mode-tab' + (!gw ? ' on' : '')} onClick=${() => { u('taxMode', 'collect'); u('taxGrossUp', false); }}><${Icon} n="wallet" cls="sm" />I receive it (VAT/GST)</button>
        </div></div>
      ${gw && gwHasPct(v) && html`<label class="chk"><input type="checkbox" checked=${!!v.taxGrossUp} onChange=${(e) => u('taxGrossUp', e.target.checked)} />
        <span><b class="small">Charge the % on the fee too</b><span class="tiny faint"> — gateways take their % of everything the client pays, so this makes sure the full amount reaches you</span></span></label>`}
      ${T && T.tax !== '0.00' && html`<div class=${'fee-sum' + (gw ? ' gw' : '')}>
        <span>Client pays <b>${amt(T.total, cur)}</b></span>
        ${gw ? html`<span>Gateway keeps <b>${amt(T.tax, cur)}</b></span><span>You receive <b class="ok">${amt(T.receivable, cur)}</b></span>` : html`<span>incl. ${v.taxLabel || 'tax'} <b>${amt(T.tax, cur)}</b></span>`}
      </div>`}
      <span class="tiny faint">${gw ? 'The fee is printed on the invoice and paid by the client, but only what reaches you is recorded as income. The invoice counts as paid when you have received ' + (T ? amt(T.receivable, cur) : 'the amount before the fee') + '.' : 'Added on top and part of what the client pays you; recorded as income when paid.'}</span>`}
  </div>`;
}

const addDays = (d, n) => { const t = new Date(d + 'T00:00:00'); t.setDate(t.getDate() + n); return t.toISOString().slice(0, 10); };

export function InvoiceEditor({ F, invoice, preset, close }) {
  const st = F.meta.settings;
  const issued = invoice && invoice.storedStatus === 'sent';
  const [v, setV] = useState(() => invoice ? {
    id: invoice.id, number: invoice.number, customerId: invoice.customerId, customerName: invoice.customerName, customerCompany: invoice.customerCompany,
    customerAddress: invoice.customerAddress, customerEmail: invoice.customerEmail, customerPhone: invoice.customerPhone, issueDate: invoice.issueDate, dueDate: invoice.dueDate,
    currency: invoice.currency, lines: invoice.lines.map((l) => ({ description: l.description, qty: l.qty, unitPrice: l.unitPrice, discount: l.discount === '0' ? '' : l.discount })),
    discountType: invoice.discountType, discountValue: invoice.discountValue, taxLabel: invoice.taxLabel, taxRate: invoice.taxRate === '0' ? '' : invoice.taxRate,
    taxFixed: invoice.taxFixed && invoice.taxFixed !== '0.00' ? invoice.taxFixed : '', taxMode: invoice.taxMode || 'collect', taxGrossUp: !!invoice.taxGrossUp,
    notes: invoice.notes, terms: invoice.terms, paymentInstructions: invoice.paymentInstructions, depositAccountId: invoice.depositAccountId, incomeCategoryId: invoice.incomeCategoryId, revisionReason: '',
  } : {
    number: '', customerId: 0, customerName: '', customerCompany: '', customerAddress: '', customerEmail: '', customerPhone: '', saveCustomer: true,
    issueDate: today(), dueDate: addDays(today(), st.defaultDueDays || 14), currency: st.defaultInvoiceCurrency || 'USD', lines: [blankLine()],
    discountType: 'none', discountValue: '', taxLabel: st.defaultTaxLabel || 'Card fee', taxRate: st.defaultTaxRate && st.defaultTaxRate !== '0' ? st.defaultTaxRate : '',
    taxFixed: st.defaultTaxFixed && parseFloat(st.defaultTaxFixed) > 0 ? st.defaultTaxFixed : '', taxMode: st.defaultTaxMode || 'gateway', taxGrossUp: false,
    notes: '', terms: st.defaultTerms || '', paymentInstructions: st.defaultPaymentInstructions || '', depositAccountId: st.defaultDepositAccount || 0, incomeCategoryId: 0,
  });
  const [customers, setCustomers] = useState([]);
  const [calc, setCalc] = useState(null);
  const [calcErr, setCalcErr] = useState('');
  const [busy, setBusy] = useState(false);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const setLine = (i, k, x) => setV((o) => ({ ...o, lines: o.lines.map((l, j) => (j === i ? { ...l, [k]: x } : l)) }));
  useEffect(() => { get('/api/finance/contacts?kind=customer&env=business').then(setCustomers).catch(() => {}); }, []);
  useEffect(() => { if (preset && preset.customerId && !v.customerId && customers.length) pickCustomer(preset.customerId); }, [customers]);
  // live totals, calculated by the same code that saves (no rounding surprises)
  useEffect(() => {
    const t = setTimeout(() => {
      post('/api/finance/invoices/preview', v).then((r) => { setCalc(r); setCalcErr(''); }).catch((e) => setCalcErr(e.message));
    }, 250);
    return () => clearTimeout(t);
  }, [JSON.stringify([v.lines, v.discountType, v.discountValue, v.taxRate, v.taxFixed, v.taxMode, v.taxGrossUp, v.currency])]);
  const pickCustomer = (id) => {
    const c = customers.find((x) => x.id === id);
    if (!c) { setV({ ...v, customerId: 0 }); return; }
    setV({ ...v, customerId: c.id, customerName: c.name, customerCompany: c.company, customerAddress: c.address, customerEmail: c.email, customerPhone: c.phone, currency: (!invoice && c.currency) || v.currency });
  };
  const newCustomer = async () => { const c = await openModal(ContactEditor, { F, kind: 'customer' }); if (c) { setCustomers([...customers, c]); pickCustomer(c.id); setV((o) => ({ ...o, customerId: c.id, customerName: c.name, customerCompany: c.company, customerAddress: c.address, customerEmail: c.email, customerPhone: c.phone })); } };
  const save = async () => {
    setBusy(true);
    try { const r = await post('/api/finance/invoices', v); toast(`Invoice ${r.number} saved`, 'ok', 2500); close(r); }
    catch (e) { toastError(e); } finally { setBusy(false); }
  };
  const T = calc && calc.totals;
  const bangla = /[\u0980-\u09FF]/.test([v.customerName, v.customerCompany, v.customerAddress, v.notes, v.terms, v.paymentInstructions, ...v.lines.map((l) => l.description)].join(' '));
  const lineTotals = (calc && calc.lines) || [];
  const cur = v.currency;
  let li = 0;
  return html`<${Modal} wide title=${invoice ? (issued ? 'Revise invoice ' : 'Edit invoice ') + invoice.number : 'New invoice'} icon="receipt" close=${close}
    footer=${html`<span class="grow tiny faint">${issued ? 'The current version is kept in the invoice history.' : 'Saved as a draft. Mark it as sent when you issue it.'}</span>
      <${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>${issued ? 'Save revision' : 'Save invoice'}</${Btn}>`}>
    ${bangla && html`<${Banner} kind="warn" title="Bangla text won't print correctly in the PDF">The PDF engine can't join Bengali vowel signs yet, so Bangla words look broken on the invoice. Use English (or transliteration) for names and descriptions. Amounts in Taka (৳) print correctly.</${Banner}>`}
    ${issued && html`<${Banner} kind="warn" title="This invoice has been issued">Changing its amounts creates a new revision. Give a reason; the previous version is kept and shown in the invoice's history.</${Banner}>`}
    <div class="inv-ed">
      <div class="col">
        <div class="section-t" style="margin-top:0">Customer</div>
        <div class="row"><select class="inp grow" value=${v.customerId || ''} onChange=${(e) => pickCustomer(Number(e.target.value))}>
          <option value="">New / one-off customer</option>${customers.map((c) => html`<option value=${c.id}>${c.name}${c.company ? ' — ' + c.company : ''}</option>`)}</select>
          <${Btn} icon="plus" title="Save a new customer" onClick=${newCustomer} /></div>
        <div class="grid g2">
          <label class="fld">Name<input class="inp" value=${v.customerName} onInput=${(e) => u('customerName', e.target.value)} /></label>
          <label class="fld">Company<input class="inp" value=${v.customerCompany} onInput=${(e) => u('customerCompany', e.target.value)} /></label>
          <label class="fld">Email<input class="inp" value=${v.customerEmail} onInput=${(e) => u('customerEmail', e.target.value)} /></label>
          <label class="fld">Phone<input class="inp" value=${v.customerPhone} onInput=${(e) => u('customerPhone', e.target.value)} /></label>
        </div>
        <label class="fld">Address<textarea class="inp" rows="2" value=${v.customerAddress} onInput=${(e) => u('customerAddress', e.target.value)}></textarea></label>
        ${!invoice && !v.customerId && html`<${Toggle} label="Save as a customer for next time" checked=${v.saveCustomer} onChange=${(x) => u('saveCustomer', x)} />`}
      </div>
      <div class="col">
        <div class="section-t" style="margin-top:0">Invoice</div>
        <div class="grid g2">
          <label class="fld">Number<input class="inp mono" value=${v.number} placeholder=${F.meta.nextInvoiceNumber || 'automatic'} disabled=${issued} onInput=${(e) => u('number', e.target.value)} /></label>
          <label class="fld">Currency<${CurSelect} value=${v.currency} onChange=${(c) => u('currency', c)} disabled=${invoice && invoice.paid !== '0.00'} /></label>
          <label class="fld">Invoice date<input class="inp" type="date" value=${v.issueDate} onInput=${(e) => u('issueDate', e.target.value)} /></label>
          <label class="fld">Due date<input class="inp" type="date" value=${v.dueDate} onInput=${(e) => u('dueDate', e.target.value)} /></label>
          <label class="fld">Payments go to (default)<${AccountSelect} accounts=${F.meta.accounts} env="business" both value=${v.depositAccountId} placeholder="Ask when recording" onChange=${(id) => u('depositAccountId', id)} /></label>
          <label class="fld">Income category<${CategorySelect} categories=${F.meta.categories} env="business" kind="income" value=${v.incomeCategoryId} label="Service Income (default)" onChange=${(id) => u('incomeCategoryId', id)} /></label>
        </div>
        <div class="row tiny faint"><${Icon} n="calendar" cls="sm" />Due in: ${[7, 14, 30].map((n) => html`<a onClick=${() => u('dueDate', addDays(v.issueDate, n))}>${n} days</a>`)}</div>
      </div>
    </div>
    <div class="section-t">Items</div>
    <table class="tbl inv-lines"><thead><tr><th>Description</th><th class="num" style="width:80px">Qty</th><th class="num" style="width:130px">Unit price (${SYM[cur]})</th><th class="num" style="width:80px">Disc. %</th><th class="num" style="width:130px">Amount</th><th style="width:34px"></th></tr></thead>
      <tbody>${v.lines.map((l, i) => {
        const has = (l.description || '').trim() || l.unitPrice;
        const lt = has ? lineTotals[li++] : null;
        return html`<tr>
          <td><textarea class="inp w100" rows="1" value=${l.description} placeholder="Service or product" onInput=${(e) => setLine(i, 'description', e.target.value)}></textarea></td>
          <td><input class="inp w100 num-in" inputmode="decimal" value=${l.qty} onInput=${(e) => setLine(i, 'qty', e.target.value)} /></td>
          <td><input class="inp w100 num-in" inputmode="decimal" value=${l.unitPrice} placeholder="0.00" onInput=${(e) => setLine(i, 'unitPrice', e.target.value)} /></td>
          <td><input class="inp w100 num-in" inputmode="decimal" value=${l.discount} placeholder="0" onInput=${(e) => setLine(i, 'discount', e.target.value)} /></td>
          <td class="num">${lt ? amt(lt.total, cur) : ''}</td>
          <td><${Btn} size="sm" kind="ghost" icon="x" title="Remove line" onClick=${() => u('lines', v.lines.length > 1 ? v.lines.filter((_, j) => j !== i) : [blankLine()])} /></td></tr>`;
      })}</tbody></table>
    <div class="row mt-s"><${Btn} size="sm" icon="plus" onClick=${() => u('lines', [...v.lines, blankLine()])}>Add line</${Btn}></div>
    <div class="inv-ed mt">
      <div class="col">
        <label class="fld">Payment instructions<textarea class="inp" rows="3" value=${v.paymentInstructions} placeholder="e.g. Bank, account name and number, SWIFT, or a PayPal/Wise link" onInput=${(e) => u('paymentInstructions', e.target.value)}></textarea></label>
        <label class="fld">Notes (shown on the invoice)<textarea class="inp" rows="2" value=${v.notes} onInput=${(e) => u('notes', e.target.value)}></textarea></label>
        <label class="fld">Terms<textarea class="inp" rows="2" value=${v.terms} onInput=${(e) => u('terms', e.target.value)}></textarea></label>
        ${issued && html`<label class="fld"><b>Reason for this revision</b><input class="inp" value=${v.revisionReason} placeholder="e.g. Client asked to add the subtitle work" onInput=${(e) => u('revisionReason', e.target.value)} /></label>`}
      </div>
      <div class="col">
        <div class="grid g2">
          <label class="fld">Discount<select class="inp" value=${v.discountType} onChange=${(e) => u('discountType', e.target.value)}><option value="none">None</option><option value="percent">Percent</option><option value="amount">Fixed amount</option></select></label>
          ${v.discountType !== 'none' ? html`<label class="fld">${v.discountType === 'percent' ? 'Discount %' : 'Discount (' + cur + ')'}<input class="inp" inputmode="decimal" value=${v.discountValue} onInput=${(e) => u('discountValue', e.target.value)} /></label>` : html`<span></span>`}
        </div>
        <${TaxBox} v=${v} u=${u} T=${T} cur=${cur} />
        <div class="totals card">
          ${calcErr ? html`<p class="small bad">${calcErr}</p>` : T ? html`<dl class="kv">
            <dt>Subtotal</dt><dd class="right">${amt(T.subtotal, cur)}</dd>
            ${T.lineDiscount !== '0.00' && html`<dt>Line discounts</dt><dd class="right">−${amt(T.lineDiscount, cur)}</dd>`}
            ${T.discount !== '0.00' && html`<dt>Discount</dt><dd class="right">−${amt(T.discount, cur)}</dd>`}
            ${T.tax !== '0.00' && html`<dt>${taxDesc(v.taxLabel, v.taxRate, v.taxFixed, cur)}</dt><dd class="right">+${amt(T.tax, cur)}</dd>`}
            <dt><b>Total (${cur})</b></dt><dd class="right"><b class="big-num">${amt(T.total, cur)}</b></dd>
            ${T.receivable !== T.total && html`<dt class="ok">You receive</dt><dd class="right ok"><b>${amt(T.receivable, cur)}</b></dd>`}
            ${invoice && invoice.paid !== '0.00' && html`<dt>Already paid</dt><dd class="right">${amt(invoice.paid, cur)}</dd>`}</dl>` : html`<p class="muted small">Add a line to see the total.</p>`}
        </div>
      </div>
    </div>
  </${Modal}>`;
}

/** Delete any invoice after confirming; payments go to Trash or stay as ordinary income. */
async function confirmDeleteInvoice(v) {
  const hasPay = v.paid && v.paid !== '0.00';
  let delPays = true;
  const ok = await confirmBox({ title: `Delete ${v.number}?`, danger: true, confirmText: 'Delete invoice',
    body: html`<div class="col"><p style="margin:0">${v.storedStatus === 'draft' ? 'This draft' : `This ${v.status} invoice (${amt(v.totals.total, v.currency)}, ${v.customerName})`} will be deleted permanently. The number ${v.number} is not reused; a copy stays in the History log.</p>
      ${hasPay && html`<div class="col" style="gap:6px"><b class="small">${amt(v.paid, v.currency)} has been recorded as received for it:</b>
        <label class="chk"><input type="radio" name="dp" checked onChange=${() => { delPays = true; }} /><span class="small">Move those payments to Trash too <span class="faint">(they stop counting as income; restorable)</span></span></label>
        <label class="chk"><input type="radio" name="dp" onChange=${() => { delPays = false; }} /><span class="small">Keep them as ordinary income <span class="faint">(the money did arrive)</span></span></label></div>`}</div>` });
  if (!ok) return false;
  try { await del('/api/finance/invoices/' + v.id + (hasPay && delPays ? '?payments=delete' : '')); toast(`${v.number} deleted`, 'ok'); return true; } catch (e) { toastError(e); return false; }
}

export function InvoiceView({ F, id, close }) {
  const [d, setD] = useState(null);
  const load = () => get('/api/finance/invoices/' + id).then(setD).catch(toastError);
  useEffect(() => { load(); }, [id]);
  if (!d) return html`<${Modal} title="Invoice" close=${close}><p class="muted">Loading…</p></${Modal}>`;
  const v = d.invoice;
  const act = async (fn, msg) => { try { await fn(); if (msg) toast(msg, 'ok', 2500); load(); } catch (e) { toastError(e); } };
  const edit = async () => { if (await openModal(InvoiceEditor, { F, invoice: v })) load(); };
  const pay = async () => { if (await openModal(PaymentDialog, { F, invoice: v })) load(); };
  const send = () => act(() => post(`/api/finance/invoices/${v.id}/send`), `${v.number} marked as sent`);
  const dup = async () => { try { const n = await post(`/api/finance/invoices/${v.id}/duplicate`); toast(`Copied to ${n.number} (draft)`, 'ok'); close(n); } catch (e) { toastError(e); } };
  const cancel = async () => {
    let reason = '';
    const ok = await confirmBox({ title: `Cancel ${v.number}?`, danger: true, confirmText: 'Cancel invoice', cancelText: 'Keep it',
      body: html`<p>The invoice stays in your records marked <b>Cancelled</b> and stops counting as money owed to you.</p><label class="fld">Reason<input class="inp" onInput=${(e) => { reason = e.target.value; }} /></label>` });
    if (ok) act(() => post(`/api/finance/invoices/${v.id}/cancel`, { reason: reason || 'Cancelled' }), 'Invoice cancelled');
  };
  const remove = async () => { if (await confirmDeleteInvoice(v)) close(true); };
  const openPdf = async () => {
    try { const r = await post(`/api/finance/invoices/${v.id}/save-pdf`, { open: true }); toast(r.openError ? 'Saved to ' + r.path : 'Opened ' + r.path.split(/[\\/]/).pop() + ' — use your PDF viewer to print.', 'ok', 6000); }
    catch (e) { toastError(e); }
  };
  const cur = v.currency;
  return html`<${Modal} wide title=${'Invoice ' + v.number} icon="receipt" close=${close} footer=${html`
      <${Btn} kind="danger" icon="trash-2" onClick=${remove}>${v.storedStatus === 'draft' ? 'Delete draft' : 'Delete'}</${Btn}>
      ${v.storedStatus !== 'cancelled' && v.storedStatus !== 'draft' && v.paid === '0.00' && html`<${Btn} kind="danger" icon="ban" onClick=${cancel}>Cancel invoice</${Btn}>`}
      <span class="grow"></span>
      <${Btn} icon="copy" onClick=${dup}>Duplicate</${Btn}>
      <a class="btn" href=${dl(`/api/finance/invoices/${v.id}/pdf`)} download><${Icon} n="download" cls="sm" />Download PDF</a>
      <${Btn} icon="printer" onClick=${openPdf}>Open / Print</${Btn}>
      ${v.storedStatus !== 'cancelled' && html`<${Btn} icon="pencil" onClick=${edit}>${v.storedStatus === 'sent' ? 'Revise' : 'Edit'}</${Btn}>`}
      ${v.storedStatus === 'draft' && html`<${Btn} kind="primary" icon="send" onClick=${send}>Mark as sent</${Btn}>`}
      ${v.storedStatus === 'sent' && v.outstanding !== '0.00' && html`<${Btn} kind="primary" icon="hand-coins" onClick=${pay}>Record payment</${Btn}>`}`}>
    <div class="inv-head">
      <div><div class="row"><${InvStatus} s=${v.status} />${v.revision > 0 && html`<span class="pill">revision ${v.revision}</span>`}${v.status === 'overdue' && html`<span class="small bad">${v.daysOverdue} days overdue</span>`}</div>
        <h2 style="margin:6px 0 2px">${v.customerName}</h2><div class="muted small" style="white-space:pre-line">${[v.customerCompany, v.customerEmail, v.customerPhone, v.customerAddress].filter(Boolean).join('\n')}</div></div>
      <dl class="kv"><dt>Issued</dt><dd>${fmtDate(v.issueDate)}</dd><dt>Due</dt><dd>${fmtDate(v.dueDate)}</dd><dt>Currency</dt><dd>${cur}</dd>
        <dt>Total</dt><dd><b>${amt(v.totals.total, cur)}</b></dd>${v.totals.receivable !== v.totals.total && html`<dt>You receive</dt><dd>${amt(v.totals.receivable, cur)}</dd>`}<dt>${v.totals.receivable !== v.totals.total ? 'Received' : 'Paid'}</dt><dd>${amt(v.paid, cur)}</dd><dt>Outstanding</dt><dd><b class=${v.outstanding !== '0.00' ? 'warn' : 'ok'}>${amt(v.outstanding, cur)}</b></dd></dl>
    </div>
    ${v.storedStatus === 'draft' && html`<${Banner} kind="info">This is a draft. It isn't owed to you yet and can be changed freely. Click <b>Mark as sent</b> when you issue it.</${Banner}>`}
    ${v.storedStatus === 'cancelled' && html`<${Banner} kind="bad" title="Cancelled">${v.cancelReason}</${Banner}>`}
    <${Table} rows=${v.lines.map((l, i) => ({ ...l, id: i }))} cols=${[
      { key: 'description', label: 'Description', render: (l) => html`<span style="white-space:pre-line">${l.description}</span>` },
      { key: 'qty', label: 'Qty', cls: 'num' },
      { key: 'unitPrice', label: 'Unit price', cls: 'num', render: (l) => amt(l.unitPrice, cur) },
      { key: 'discount', label: 'Disc.', cls: 'num', render: (l) => (l.discount !== '0' ? l.discount + '%' : '') },
      { key: 'total', label: 'Amount', cls: 'num', render: (l) => amt(l.total, cur) },
    ]} />
    <div class="inv-sum"><div class="totals card"><dl class="kv">
      <dt>Subtotal</dt><dd class="right">${amt(v.totals.subtotal, cur)}</dd>
      ${v.totals.lineDiscount !== '0.00' && html`<dt>Line discounts</dt><dd class="right">−${amt(v.totals.lineDiscount, cur)}</dd>`}
      ${v.totals.discount !== '0.00' && html`<dt>Discount</dt><dd class="right">−${amt(v.totals.discount, cur)}</dd>`}
      ${v.totals.tax !== '0.00' && html`<dt>${v.taxDescription}${v.taxMode === 'gateway' ? html` <span class="pill">kept by gateway</span>` : ''}</dt><dd class="right">+${amt(v.totals.tax, cur)}</dd>`}
      <dt><b>Total (${cur})</b></dt><dd class="right"><b class="big-num">${amt(v.totals.total, cur)}</b></dd>
      ${v.totals.receivable !== v.totals.total && html`<dt class="ok">You receive</dt><dd class="right ok"><b>${amt(v.totals.receivable, cur)}</b></dd>`}
      ${v.paid !== '0.00' && html`<dt>Received so far</dt><dd class="right">${amt(v.paid, cur)}</dd>`}
      ${v.outstanding !== '0.00' && v.paid !== '0.00' && html`<dt><b>Still due to you</b></dt><dd class="right"><b>${amt(v.outstanding, cur)}</b></dd>`}</dl></div></div>
    <div class="grid g2 mt">
      <${Card} title="Payments" sub=${v.payments && v.payments.length ? v.payments.length + ' recorded' : ''}>
        ${v.payments && v.payments.length ? html`<ul class="list">${v.payments.map((p) => html`<li><span class="small">${fmtDate(p.date)}</span><span class="grow muted small ellip">${p.accountName}${p.paymentMethod ? ' · ' + p.paymentMethod : ''}${p.currency !== p.accountCurrency ? ' · ' + amt(p.accountAmount, p.accountCurrency) + ' arrived' : ''}</span><b>${amt(p.amount, p.currency)}</b></li>`)}</ul>`
          : html`<p class="muted small">No payments yet.</p>`}
      </${Card}>
      <${Card} title="Attachments"><${Attachments} owner="invoice" id=${v.id} list=${d.attachments} reload=${load} /></${Card}>
    </div>
    ${(v.revisions || []).length > 0 && html`<${Card} cls="mt" title="Revision history"><ul class="list">${v.revisions.map((r) => {
      let snap = {}; try { snap = JSON.parse(r.snapshot); } catch (_) {}
      return html`<li><span class="pill">rev ${r.revision}</span><span class="grow small">${r.reason}</span><span class="small">was ${snap.totals ? amt(snap.totals.total, snap.currency) : '—'}</span><span class="faint tiny">${new Date(r.createdAt).toLocaleString('en-GB')}</span></li>`;
    })}</ul></${Card}>`}
    <details class="fold mt"><summary>Change history</summary><${AuditList} rows=${d.audit} /></details>
  </${Modal}>`;
}

const FILTERS = [['', 'All'], ['draft', 'Draft'], ['sent', 'Sent'], ['partial', 'Partially paid'], ['overdue', 'Overdue'], ['paid', 'Paid'], ['cancelled', 'Cancelled']];

export function Invoices({ F }) {
  const [status, setStatus] = useState(F.params.status === 'open' ? 'open' : F.params.status || '');
  const [q, setQ] = useState('');
  const [currency, setCurrency] = useState('');
  const [customer, setCustomer] = useState(0);
  const [range, setRange] = useState(['', '']);
  const [rows, setRows] = useState(null);
  const [customers, setCustomers] = useState([]);
  const load = () => get(`/api/finance/invoices?status=${status}&q=${encodeURIComponent(q)}&currency=${currency}&customer=${customer || ''}&from=${range[0]}&to=${range[1]}`).then(setRows).catch(toastError);
  useEffect(() => { const t = setTimeout(load, 150); return () => clearTimeout(t); }, [status, q, currency, customer, range[0], range[1], F.tick]);
  useEffect(() => { get('/api/finance/contacts?kind=customer').then(setCustomers).catch(() => {}); }, []);
  useEffect(() => { if (F.params.open) { const id = Number(F.params.open); history.replaceState(null, '', location.hash.replace(/[?&]open=\d+/, '')); openModal(InvoiceView, { F, id }).then(load); } }, [F.params]);
  const view = (inv) => openModal(InvoiceView, { F, id: inv.id }).then((r) => { load(); if (r && r.id && r.id !== inv.id) openModal(InvoiceView, { F, id: r.id }).then(load); });
  const totals = {};
  for (const r of rows || []) { if (r.status !== 'draft' && r.status !== 'cancelled') { const t = (totals[r.currency] ||= [0, 0]); t[0] += toMinor(r.totals.receivable || r.totals.total); t[1] += toMinor(r.outstanding); } }
  return html`<div>
    ${F.env === 'personal' && html`<${Banner} kind="info">Invoices belong to Business Finance. Switch to Business to create them.</${Banner}>`}
    <div class="row wrap mb">
      <div class="chips">${[...FILTERS, ['open', 'All unpaid']].map(([k, l]) => html`<span class=${'chip click' + (status === k ? ' on' : '')} onClick=${() => setStatus(k)}>${l}</span>`)}</div>
      <span class="grow"></span>
      <input class="inp" style="width:200px" placeholder="Search number, customer, item…" value=${q} onInput=${(e) => setQ(e.target.value)} />
      <select class="inp" value=${customer || ''} onChange=${(e) => setCustomer(Number(e.target.value))}><option value="">All customers</option>${customers.map((c) => html`<option value=${c.id}>${c.name}</option>`)}</select>
      <select class="inp" value=${currency} onChange=${(e) => setCurrency(e.target.value)}><option value="">All currencies</option>${CURS.map((c) => html`<option>${c}</option>`)}</select>
      <input class="inp" type="date" title="Issued from" value=${range[0]} onInput=${(e) => setRange([e.target.value, range[1]])} /><input class="inp" type="date" title="Issued to" value=${range[1]} onInput=${(e) => setRange([range[0], e.target.value])} />
    </div>
    ${Object.keys(totals).length > 0 && html`<div class="row wrap small mb">${Object.entries(totals).map(([c, t]) => html`<span class="chip">${c}: billed <b>${money(t[0], c)}</b> · outstanding <b class=${t[1] ? 'warn' : ''}>${money(t[1], c)}</b></span>`)}</div>`}
    <${Table} tall rows=${rows || []} empty=${html`<${Empty} icon="receipt" title=${rows ? 'No invoices here' : 'Loading…'} action=${html`<${Btn} kind="primary" icon="plus" onClick=${() => F.actions.invoice()}>Create invoice</${Btn}>`}>Create professional PDF invoices in BDT, USD or AUD and track what's been paid.</${Empty}>`} cols=${[
      { key: 'number', label: 'Number', render: (r) => html`<a class="mono" onClick=${() => view(r)}>${r.number}</a>` },
      { key: 'customerName', label: 'Customer', render: (r) => html`<span>${r.customerName}${r.customerCompany ? html` <span class="faint small">${r.customerCompany}</span>` : ''}</span>` },
      { key: 'issueDate', label: 'Issued', render: (r) => fmtDate(r.issueDate) },
      { key: 'dueDate', label: 'Due', render: (r) => html`<span class=${r.status === 'overdue' ? 'bad' : ''}>${fmtDate(r.dueDate)}${r.status === 'overdue' ? ` (${r.daysOverdue}d)` : ''}</span>` },
      { key: 'status', label: 'Status', render: (r) => html`<${InvStatus} s=${r.status} />` },
      { key: 'total', label: 'Total', cls: 'num', sortVal: (r) => toMinor(r.totals.total), render: (r) => amt(r.totals.total, r.currency) },
      { key: 'paid', label: 'Paid', cls: 'num', sortVal: (r) => toMinor(r.paid), render: (r) => amt(r.paid, r.currency) },
      { key: 'outstanding', label: 'Outstanding', cls: 'num', sortVal: (r) => toMinor(r.outstanding), render: (r) => (r.outstanding !== '0.00' ? html`<b>${amt(r.outstanding, r.currency)}</b>` : '') },
      { label: '', cls: 'acts', render: (r) => html`<a class="btn sm ghost" title="Download PDF" href=${dl(`/api/finance/invoices/${r.id}/pdf`)} download><${Icon} n="download" cls="sm" /></a>
        ${(r.status === 'sent' || r.status === 'partial' || r.status === 'overdue') && html`<${Btn} size="sm" kind="ghost" icon="hand-coins" title="Record payment" onClick=${() => openModal(PaymentDialog, { F, invoice: r }).then(load)} />`}
        <${Btn} size="sm" kind="ghost" icon="trash-2" title="Delete invoice" onClick=${async () => { if (await confirmDeleteInvoice(r)) load(); }} />` },
    ]} />
  </div>`;
}

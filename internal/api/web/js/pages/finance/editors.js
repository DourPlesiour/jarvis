// Finance dialogs: income/expense, transfer, payments, bills, contacts, accounts.
import { html, useState, useEffect, useMemo, Icon, Btn, Banner, Modal, Toggle, Seg, toast, toastError, get, post } from '../../core.js';
import { SYM, CURS, money, amt, toMinor, plain, uuid, today, ENV_LABEL, saveConfirm, MoneyInput, CurSelect, AccountSelect, CategorySelect, ContactSelect, MethodInput, convert, InvStatus, Help, RateBox, quotePair, marketRate, fmtRate, readableRate } from './fcore.js';

function Rates({ F }) {
  const r = F.meta.rates.current || {};
  if (!r.usdBdt) return html`<span class="tiny warn">No exchange rate yet — foreign amounts need the amount in the account's currency.</span>`;
  return html`<span class="tiny faint">Rates frozen with this entry: 1 USD = ${r.usdBdt} BDT = ${r.usdAud} AUD (${r.source})</span>`;
}

/** Income or expense editor. */
export function TxEditor({ F, kind = 'expense', tx, preset = {}, close }) {
  const env0 = tx ? tx.env : (F.env === 'all' ? 'business' : F.env);
  const [ref] = useState(uuid());
  const [v, setV] = useState(() => tx ? {
    env: tx.env, kind: tx.kind, title: tx.title, date: tx.date, accountId: tx.accountId, amount: tx.amount, currency: tx.currency,
    accountAmount: tx.currency !== tx.accountCurrency ? tx.accountAmount : '', categoryId: tx.categoryId, contactId: tx.contactId, invoiceId: tx.invoiceId, billId: tx.billId,
    paymentMethod: tx.paymentMethod, description: tx.description, project: tx.project,
  } : { env: env0, kind, title: '', date: today(), accountId: 0, amount: '', currency: '', accountAmount: '', categoryId: 0, contactId: 0, invoiceId: 0,
    paymentMethod: '', description: '', project: '', ...preset });
  const [rates, setRates] = useState(false);
  const [fx, setFx] = useState({ usdBdt: '', usdAud: '' });
  const [busy, setBusy] = useState(false);
  const [invoices, setInvoices] = useState([]);
  const [share, setShare] = useState(0);
  const them = v.env === 'personal' ? 'business' : 'personal';
  const u = (k, val) => setV((o) => ({ ...o, [k]: val }));
  const acc = F.meta.accounts.find((a) => a.id === v.accountId);
  const cur = v.currency || (acc && acc.currency) || F.cur;
  useEffect(() => { if (!v.currency && acc) u('currency', acc.currency); }, [v.accountId]);
  useEffect(() => {
    if (v.kind === 'income' && v.env === 'business') get('/api/finance/invoices?status=open').then(setInvoices).catch(() => {});
  }, [v.kind, v.env]);
  const cross = acc && cur !== acc.currency;
  const est = cross ? convert(toMinor(v.amount), cur, acc.currency, F.meta.rates.current) : null;
  const linked = invoices.find((i) => i.id === v.invoiceId);
  const save = async () => {
    setBusy(true);
    try {
      const body = { ...v, id: tx ? tx.id : 0, currency: cur, clientRef: ref, accountAmount: cross ? v.accountAmount : '' };
      if (rates && (fx.usdBdt || fx.usdAud)) body.fx = fx;
      const r = await saveConfirm('/api/finance/transactions', body);
      if (!tx && share > 0 && r.id) {
        try { await post(`/api/finance/transactions/${r.id}/split`, { amount: plain(Math.round((toMinor(r.amount) * share) / 100)) }); }
        catch (e) { toast('Saved, but not split: ' + e.message, 'warn', 8000); close(r); return; }
      }
      toast((v.kind === 'income' ? 'Income' : 'Expense') + (tx ? ' updated' : ' saved'), 'ok', 2500);
      close(r);
    } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  const isPayment = v.invoiceId > 0;
  // fill account, category and method from the last entry with this title; never overwrites a choice
  const [hint, setHint] = useState('');
  const suggest = async () => {
    if (tx || v.title.trim().length < 3 || (v.accountId && v.categoryId)) return;
    try {
      const s = await get(`/api/finance/suggest?kind=${v.kind}&env=${v.env}&title=${encodeURIComponent(v.title.trim())}`);
      if (!s.known) return;
      setV((o) => ({ ...o, accountId: o.accountId || s.accountId, categoryId: o.categoryId || s.categoryId, paymentMethod: o.paymentMethod || s.paymentMethod }));
      setHint('Filled in from your last “' + v.title.trim() + '” entry. Change anything you like.');
    } catch (_) { /* only a convenience */ }
  };
  return html`<${Modal} title=${(tx ? 'Edit ' : 'Add ') + (v.kind === 'income' ? 'income' : 'expense')} icon=${v.kind === 'income' ? 'arrow-down-left' : 'arrow-up-right'} close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>${tx ? 'Save changes' : 'Save'}</${Btn}>`}>
    <div class="col">
      ${!tx && html`<div class="row"><${Seg} value=${v.kind} onChange=${(k) => setV({ ...v, kind: k, categoryId: 0, contactId: 0, invoiceId: 0 })} options=${[{ id: 'income', label: 'Income' }, { id: 'expense', label: 'Expense' }]} />
        <span class="grow"></span><${Seg} value=${v.env} onChange=${(e) => setV({ ...v, env: e, categoryId: 0, contactId: 0, invoiceId: 0 })} options=${[{ id: 'personal', label: 'Personal' }, { id: 'business', label: 'Business' }]} /></div>`}
      <label class="fld">Title<input class="inp" autofocus value=${v.title} placeholder=${v.kind === 'income' ? 'e.g. Client payment — March video' : 'e.g. Adobe Creative Cloud'} onInput=${(e) => u('title', e.target.value)} onBlur=${suggest} />${hint && html`<span class="tiny faint">${hint}</span>`}</label>
      <div class="grid g2">
        <label class="fld">Amount<div class="row"><${MoneyInput} value=${v.amount} cur=${cur} onChange=${(x) => u('amount', x)} /><span style="width:120px"><${CurSelect} value=${cur} onChange=${(c) => u('currency', c)} disabled=${isPayment} /></span></div></label>
        <label class="fld">Date<input class="inp" type="date" value=${v.date} onInput=${(e) => u('date', e.target.value)} /></label>
        <label class="fld">${v.kind === 'income' ? 'Account credited' : 'Paid from'}<${AccountSelect} accounts=${F.meta.accounts} env=${v.env} both value=${v.accountId} onChange=${(id) => u('accountId', id)} /></label>
        <label class="fld">Category<${CategorySelect} categories=${F.meta.categories} env=${v.env} kind=${v.kind} value=${v.categoryId} onChange=${(id) => u('categoryId', id)} /></label>
      </div>
      ${acc && acc.env !== v.env && html`<p class="hint"><${Icon} n="arrow-left-right" cls="sm" /> ${v.kind === 'income' ? 'Arrives in' : 'Paid from'} your ${ENV_LABEL[acc.env]} account, counts as ${ENV_LABEL[v.env]}. Jarvis tracks what one side owes the other.</p>`}
      ${!tx && html`<div class="row wrap small"><span class="muted">Share with ${ENV_LABEL[them]}</span><div class="chips">${[0, 20, 50, 80].map((p) => html`<button type="button" class=${'chip-b' + (share === p ? ' on' : '')} onClick=${() => setShare(p)}>${p ? p + '%' : 'No'}</button>`)}</div>${share > 0 && toMinor(v.amount) > 0 && html`<span class="faint">${money(Math.round((toMinor(v.amount) * share) / 100), cur)} counts as ${ENV_LABEL[them]}</span>`}</div>`}
      ${cross && html`<div class="fx-sec"><div class="fx-sec-h"><${Icon} n="arrow-left-right" cls="sm" /> Currency conversion <span class="faint small">${cur} → ${acc.currency}</span></div>
        <${RateBox} amount=${v.amount} cur=${cur} accCur=${acc.currency} accName=${acc.name} value=${v.accountAmount} onChange=${(x) => u('accountAmount', x)}
          rates=${fx.usdBdt && fx.usdAud ? fx : (tx && tx.fx && tx.fx.usdBdt ? tx.fx : F.meta.rates.current)} dir=${v.kind === 'income' ? 'in' : 'out'} /></div>`}
      <div class="grid g2">
        <label class="fld">${v.kind === 'income' ? 'Customer / payer' : 'Vendor / recipient'}<${ContactSelect} env=${v.env} kind=${v.kind === 'income' ? 'customer' : 'vendor'} value=${v.contactId} onChange=${(id) => u('contactId', id)} /></label>
        <label class="fld">Payment method<${MethodInput} value=${v.paymentMethod} onChange=${(x) => u('paymentMethod', x)} /></label>
      </div>
      ${v.kind === 'income' && v.env === 'business' && html`<label class="fld">Related invoice <span class="faint">(records this as a payment of that invoice)</span>
        <select class="inp" value=${v.invoiceId || ''} disabled=${tx && tx.invoiceId} onChange=${(e) => { const id = Number(e.target.value) || 0; const inv = invoices.find((i) => i.id === id); setV({ ...v, invoiceId: id, currency: inv ? inv.currency : v.currency, contactId: inv ? inv.customerId : v.contactId, amount: inv && !v.amount ? inv.outstanding : v.amount }); }}>
          <option value="">Not an invoice payment</option>
          ${(tx && tx.invoiceId && !invoices.some((i) => i.id === tx.invoiceId)) && html`<option value=${tx.invoiceId}>${tx.invoiceNumber}</option>`}
          ${invoices.map((i) => html`<option value=${i.id}>${i.number} — ${i.customerName} · ${amt(i.outstanding, i.currency)} outstanding</option>`)}</select>
        ${linked && html`<span class="tiny faint">Invoice currency is ${linked.currency}; outstanding ${amt(linked.outstanding, linked.currency)}.</span>`}</label>`}
      <label class="fld">${v.env === 'business' ? 'Project / client job (optional)' : 'Tag (optional)'}<input class="inp" value=${v.project} onInput=${(e) => u('project', e.target.value)} /></label>
      <label class="fld">Notes<textarea class="inp" rows="2" value=${v.description} onInput=${(e) => u('description', e.target.value)}></textarea></label>
      <details class="fold" open=${rates} onToggle=${(e) => setRates(e.target.open)}><summary>Market exchange rate ${tx ? '(this entry keeps its original rates unless you enter new ones)' : '(optional)'}</summary>
        <div class="col mt-s">${tx ? html`<span class="tiny faint">Recorded with 1 USD = ${tx.fx.usdBdt || '—'} BDT = ${tx.fx.usdAud || '—'} AUD (${tx.fx.source}).</span>` : html`<${Rates} F=${F} />`}
          <div class="grid g2"><label class="fld">1 USD = BDT<input class="inp" inputmode="decimal" value=${fx.usdBdt} placeholder=${F.meta.rates.current.usdBdt || ''} onInput=${(e) => setFx({ ...fx, usdBdt: e.target.value })} /></label>
          <label class="fld">1 USD = AUD<input class="inp" inputmode="decimal" value=${fx.usdAud} placeholder=${F.meta.rates.current.usdAud || ''} onInput=${(e) => setFx({ ...fx, usdAud: e.target.value })} /></label></div>
          <span class="tiny faint">The market rate values this entry in reports. Leave empty to use today's live rate. The rate Payoneer, your bank or a P2P buyer actually gave you goes in <b>Rate you got</b> above. Both are needed.</span></div></details>
    </div></${Modal}>`;
}

const T_MODES = [
  { id: 'transfer', label: 'Transfer', icon: 'arrow-left-right' },
  { id: 'withdrawal', label: 'Withdrawal', icon: 'landmark' },
  { id: 'p2p', label: 'P2P exchange', icon: 'users' },
];
const PLATFORMS = {
  withdrawal: ['Payoneer', 'PayPal', 'Wise', 'Upwork', 'Fiverr', 'Deel'],
  p2p: ['Binance P2P', 'Bybit P2P', 'OKX P2P', 'Bitget P2P', 'KuCoin P2P', 'Direct (person to person)'],
};
const T_TEXT = {
  transfer: { from: 'From', to: 'To', sent: 'Amount sent', fee: 'Fee charged', rate: 'Rate used', btn: 'Record transfer',
    info: 'A transfer moves your own money between accounts. It is never counted as income or an expense. A fee you enter is recorded as a separate expense.' },
  withdrawal: { from: 'Withdraw from', to: 'Into', sent: 'Amount withdrawn', fee: 'Withdrawal fee', rate: 'Rate they gave you', btn: 'Record withdrawal',
    info: 'Moving money out of Payoneer, PayPal, Wise etc. into your bank or wallet. Enter the rate they gave you — Jarvis compares it with the live market rate and records the difference as an exchange gain or loss.' },
  p2p: { from: 'Sold from', to: 'Payment received in', sent: 'Amount sold', fee: 'Platform fee', rate: 'P2P price', btn: 'Record P2P exchange',
    info: 'Selling dollars (USD / USDT) to a buyer who pays you in taka by bank, bKash or Nagad. Enter the P2P price — Jarvis compares it with the market rate and records the gain or loss. It is not income: the money was already yours.' },
};

/** Transfer, withdrawal (Payoneer → bank) or P2P exchange between two of your accounts. */
export function TransferEditor({ F, close, preset = {} }) {
  const [ref] = useState(uuid());
  const [v, setV] = useState({ date: today(), method: 'transfer', platform: '', fromAccountId: 0, toAccountId: 0, fromAmount: '', toAmount: '', fee: '', note: '', ...preset });
  const [busy, setBusy] = useState(false);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const from = F.meta.accounts.find((a) => a.id === v.fromAccountId);
  const to = F.meta.accounts.find((a) => a.id === v.toAccountId);
  const cross = from && to && from.currency !== to.currency;
  const T = T_TEXT[v.method] || T_TEXT.transfer;
  const setMode = (m) => setV((o) => ({ ...o, method: m, platform: m === 'transfer' ? '' : (o.method === m ? o.platform : (m === 'withdrawal' ? 'Payoneer' : 'Binance P2P')) }));
  const save = async () => {
    setBusy(true);
    try {
      const r = await post('/api/finance/transfers', { ...v, method: v.method === 'transfer' ? '' : v.method, clientRef: ref, toAmount: cross ? v.toAmount : '' });
      const d = r.fxDiff != null ? parseFloat(r.fxDiff) : 0;
      toast(T.btn.replace('Record ', '').replace(/^./, (c) => c.toUpperCase()) + ' recorded' + (cross && d ? ` · ${d < 0 ? 'exchange loss' : 'exchange gain'} ${amt(Math.abs(d), r.toCurrency)}` : ''), d < 0 ? 'warn' : 'ok', 4000);
      close(r);
    } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  return html`<${Modal} title=${v.method === 'p2p' ? 'P2P exchange' : v.method === 'withdrawal' ? 'Withdrawal' : 'Transfer between accounts'} icon=${(T_MODES.find((m) => m.id === v.method) || T_MODES[0]).icon} close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>${T.btn}</${Btn}>`}>
    <div class="col">
      <div class="mode-tabs">${T_MODES.map((m) => html`<button type="button" class=${'mode-tab' + (v.method === m.id ? ' on' : '')} onClick=${() => setMode(m.id)}><${Icon} n=${m.icon} cls="sm" />${m.label}</button>`)}</div>
      <p class="small muted" style="margin:0">${T.info}</p>
      <div class="grid g2">
        <label class="fld">${T.from}<${AccountSelect} accounts=${F.meta.accounts} env="all" value=${v.fromAccountId} exclude=${v.toAccountId} onChange=${(id) => u('fromAccountId', id)} /></label>
        <label class="fld">${T.to}<${AccountSelect} accounts=${F.meta.accounts} env="all" value=${v.toAccountId} exclude=${v.fromAccountId} onChange=${(id) => u('toAccountId', id)} /></label>
        <label class="fld">${T.sent}${from ? ' (' + from.currency + ')' : ''}<${MoneyInput} value=${v.fromAmount} cur=${from && from.currency} onChange=${(x) => u('fromAmount', x)} /></label>
        <label class="fld">Date<input class="inp" type="date" value=${v.date} onInput=${(e) => u('date', e.target.value)} /></label>
        ${v.method !== 'transfer' && html`<label class="fld">${v.method === 'p2p' ? 'Platform' : 'Service'}<span><input class="inp w100" list=${'plat-' + v.method} value=${v.platform} placeholder=${PLATFORMS[v.method][0]} onInput=${(e) => u('platform', e.target.value)} />
          <datalist id=${'plat-' + v.method}>${PLATFORMS[v.method].map((p) => html`<option value=${p} />`)}</datalist></span></label>`}
        <label class="fld">${T.fee}${from ? ' (' + from.currency + ', optional)' : ''}<${MoneyInput} value=${v.fee} cur=${from && from.currency} onChange=${(x) => u('fee', x)} /></label>
      </div>
      ${cross && html`<div class="fx-sec"><div class="fx-sec-h"><${Icon} n="arrow-left-right" cls="sm" /> ${v.method === 'p2p' ? 'P2P price vs market' : 'Your rate vs market'} <span class="faint small">${from.currency} → ${to.currency}</span></div>
        <${RateBox} amount=${v.fromAmount} cur=${from.currency} accCur=${to.currency} accName=${to.name} value=${v.toAmount} onChange=${(x) => u('toAmount', x)} rates=${F.meta.rates.current} dir="in"
          rateLabel=${T.rate} amountLabel=${v.method === 'p2p' ? `Taka received in ${to.name}` : `Amount received in ${to.name}`} /></div>`}
      ${v.method === 'p2p' && from && to && !cross && html`<${Banner} kind="info">Both accounts use ${from.currency}. For a P2P sale, pick your USD wallet (e.g. Binance) as <b>Sold from</b> and the BDT bank or bKash account as <b>Payment received in</b>.</${Banner}>`}
      ${from && to && from.env !== to.env && html`<${Banner} kind="warn">This moves money between your Personal and Business ledgers (for example paying yourself). It stays a transfer in both.</${Banner}>`}
      <label class="fld">${v.method === 'p2p' ? 'Note (buyer, order number…)' : 'Note'}<input class="inp" value=${v.note} onInput=${(e) => u('note', e.target.value)} /></label>
    </div></${Modal}>`;
}

/** Record a payment against an invoice (choose the invoice if not given). */
export function PaymentDialog({ F, invoice, close }) {
  const [ref] = useState(uuid());
  const [list, setList] = useState(invoice ? [invoice] : null);
  const [inv, setInv] = useState(invoice || null);
  const [v, setV] = useState({ date: today(), amount: invoice ? invoice.outstanding : '', accountId: (invoice && invoice.depositAccountId) || F.meta.settings.defaultDepositAccount || 0, accountAmount: '', method: '', note: '' });
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (!invoice) get('/api/finance/invoices?status=open').then(setList).catch(toastError); }, []);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const acc = F.meta.accounts.find((a) => a.id === v.accountId);
  const cross = inv && acc && inv.currency !== acc.currency;
  const est = cross ? convert(toMinor(v.amount), inv.currency, acc.currency, F.meta.rates.current) : null;
  const save = async () => {
    setBusy(true);
    try { const r = await post(`/api/finance/invoices/${inv.id}/payments`, { ...v, accountAmount: cross ? v.accountAmount : '', clientRef: ref }); toast('Payment recorded — ' + r.invoiceNumber, 'ok'); close(r); }
    catch (e) { toastError(e); } finally { setBusy(false); }
  };
  return html`<${Modal} title="Record payment" icon="hand-coins" close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} disabled=${!inv} onClick=${save}>Record payment</${Btn}>`}>
    <div class="col">
      ${!invoice && html`<label class="fld">Invoice<select class="inp" value=${inv ? inv.id : ''} onChange=${(e) => { const i = (list || []).find((x) => x.id === Number(e.target.value)); setInv(i || null); if (i) setV({ ...v, amount: i.outstanding, accountId: i.depositAccountId || v.accountId }); }}>
        <option value="">${list ? (list.length ? 'Choose an unpaid invoice…' : 'No unpaid invoices') : 'Loading…'}</option>
        ${(list || []).map((i) => html`<option value=${i.id}>${i.number} — ${i.customerName} · ${amt(i.outstanding, i.currency)} outstanding</option>`)}</select></label>`}
      ${inv && html`<div class="row small"><b>${inv.number}</b><span class="muted grow">${inv.customerName}</span><${InvStatus} s=${inv.status} /><span>Total ${amt(inv.totals.total, inv.currency)} · paid ${amt(inv.paid, inv.currency)}</span></div>`}
      ${inv && inv.taxMode === 'gateway' && inv.totals.tax !== '0.00' && html`<${Banner} kind="info">The client pays ${amt(inv.totals.total, inv.currency)}, which includes the ${inv.taxDescription} of ${amt(inv.totals.tax, inv.currency)} kept by the gateway. Record only what reached you — <b>${amt(inv.totals.receivable, inv.currency)}</b> settles this invoice in full.</${Banner}>`}
      <div class="grid g2">
        <label class="fld">${inv && inv.taxMode === 'gateway' && inv.totals.tax !== '0.00' ? 'Amount that reached you, after the fee' : 'Amount received'} (${inv ? inv.currency : '…'})<${MoneyInput} value=${v.amount} cur=${inv && inv.currency} onChange=${(x) => u('amount', x)} /></label>
        <label class="fld">Date received<input class="inp" type="date" value=${v.date} onInput=${(e) => u('date', e.target.value)} /></label>
        <label class="fld">Paid into<${AccountSelect} accounts=${F.meta.accounts} env="business" both value=${v.accountId} onChange=${(id) => u('accountId', id)} /></label>
        <label class="fld">Method<${MethodInput} value=${v.method} onChange=${(x) => u('method', x)} /></label>
      </div>
      ${cross && html`<div class="fx-sec"><div class="fx-sec-h"><${Icon} n="arrow-left-right" cls="sm" /> Currency conversion <span class="faint small">${inv.currency} → ${acc.currency}</span></div>
        <${RateBox} amount=${v.amount} cur=${inv.currency} accCur=${acc.currency} accName=${acc.name} value=${v.accountAmount} onChange=${(x) => u('accountAmount', x)} rates=${F.meta.rates.current} dir="in"
          hint=${`The invoice is paid in ${inv.currency}; ${acc.name} received ${acc.currency}. Enter the rate Payoneer / your bank gave you, or the exact amount that arrived.`} /></div>`}
      <label class="fld">Note<input class="inp" value=${v.note} onInput=${(e) => u('note', e.target.value)} /></label>
      <p class="tiny faint">This creates one income entry linked to the invoice (category: ${inv ? 'the invoice category or Service Income' : '—'}). Partial payments are fine; Jarvis won't accept more than is outstanding.</p>
    </div></${Modal}>`;
}

/** Bill (money you owe) editor. */
export function BillEditor({ F, bill, close }) {
  const [v, setV] = useState(bill ? { ...bill } : { env: F.env === 'all' ? 'business' : F.env, title: '', vendorId: 0, vendorName: '', reference: '', categoryId: 0, issueDate: today(), dueDate: today(), amount: '', currency: F.cur, notes: '' });
  const [busy, setBusy] = useState(false);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const save = async () => { setBusy(true); try { close(await post('/api/finance/bills', v)); toast('Bill saved', 'ok', 2000); } catch (e) { toastError(e); } finally { setBusy(false); } };
  return html`<${Modal} title=${bill ? 'Edit bill' : 'Add a bill to pay'} icon="receipt" close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Save</${Btn}>`}>
    <div class="col">
      ${!bill && html`<${Seg} value=${v.env} onChange=${(e) => setV({ ...v, env: e, categoryId: 0, vendorId: 0 })} options=${[{ id: 'personal', label: 'Personal' }, { id: 'business', label: 'Business' }]} />`}
      <label class="fld">What is it for?<input class="inp" autofocus value=${v.title} placeholder="e.g. Office rent — December" onInput=${(e) => u('title', e.target.value)} /></label>
      <div class="grid g2">
        <label class="fld">Vendor<${ContactSelect} env=${v.env} kind="vendor" value=${v.vendorId} onChange=${(id) => u('vendorId', id)} /></label>
        <label class="fld">Reference / bill no.<input class="inp" value=${v.reference} onInput=${(e) => u('reference', e.target.value)} /></label>
        <label class="fld">Amount<div class="row"><${MoneyInput} value=${v.amount} cur=${v.currency} onChange=${(x) => u('amount', x)} /><span style="width:120px"><${CurSelect} value=${v.currency} onChange=${(c) => u('currency', c)} /></span></div></label>
        <label class="fld">Category<${CategorySelect} categories=${F.meta.categories} env=${v.env} kind="expense" value=${v.categoryId} onChange=${(id) => u('categoryId', id)} /></label>
        <label class="fld">Bill date<input class="inp" type="date" value=${v.issueDate} onInput=${(e) => u('issueDate', e.target.value)} /></label>
        <label class="fld">Due date<input class="inp" type="date" value=${v.dueDate} onInput=${(e) => u('dueDate', e.target.value)} /></label>
      </div>
      <label class="fld">Notes<textarea class="inp" rows="2" value=${v.notes} onInput=${(e) => u('notes', e.target.value)}></textarea></label>
      <p class="tiny faint">A bill is money you owe (a payable). It becomes an expense only when you record its payment.</p>
    </div></${Modal}>`;
}

export function BillPayDialog({ F, bill, close }) {
  const [ref] = useState(uuid());
  const [v, setV] = useState({ date: today(), amount: bill.outstanding, accountId: 0, accountAmount: '', method: '', note: '' });
  const [busy, setBusy] = useState(false);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const acc = F.meta.accounts.find((a) => a.id === v.accountId);
  const cross = acc && acc.currency !== bill.currency;
  const save = async () => { setBusy(true); try { close(await post(`/api/finance/bills/${bill.id}/pay`, { ...v, accountAmount: cross ? v.accountAmount : '', clientRef: ref })); toast('Payment recorded', 'ok'); } catch (e) { toastError(e); } finally { setBusy(false); } };
  return html`<${Modal} title=${'Pay: ' + bill.title} icon="banknote" close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Record payment</${Btn}>`}>
    <div class="col"><p class="small muted">Outstanding ${amt(bill.outstanding, bill.currency)} of ${amt(bill.amount, bill.currency)} · due ${bill.dueDate}</p>
      <div class="grid g2">
        <label class="fld">Amount paid (${bill.currency})<${MoneyInput} value=${v.amount} cur=${bill.currency} onChange=${(x) => u('amount', x)} /></label>
        <label class="fld">Date<input class="inp" type="date" value=${v.date} onInput=${(e) => u('date', e.target.value)} /></label>
        <label class="fld">Paid from<${AccountSelect} accounts=${F.meta.accounts} env=${bill.env} both value=${v.accountId} onChange=${(id) => u('accountId', id)} /></label>
        <label class="fld">Method<${MethodInput} value=${v.method} onChange=${(x) => u('method', x)} /></label>
      </div>
      ${cross && html`<div class="fx-sec"><div class="fx-sec-h"><${Icon} n="arrow-left-right" cls="sm" /> Currency conversion <span class="faint small">${bill.currency} → ${acc.currency}</span></div>
        <${RateBox} amount=${v.amount} cur=${bill.currency} accCur=${acc.currency} accName=${acc.name} value=${v.accountAmount} onChange=${(x) => u('accountAmount', x)} rates=${F.meta.rates.current} dir="out" /></div>`}
    </div></${Modal}>`;
}

/** Customer or vendor editor. */
export function ContactEditor({ F, contact, kind = 'customer', close }) {
  const [v, setV] = useState(contact ? { ...contact } : { env: F.env === 'all' ? 'business' : F.env, kind, name: '', company: '', email: '', phone: '', address: '', currency: '', notes: '' });
  const [busy, setBusy] = useState(false);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const save = async () => { setBusy(true); try { close(await post('/api/finance/contacts', v)); toast('Saved', 'ok', 2000); } catch (e) { toastError(e); } finally { setBusy(false); } };
  return html`<${Modal} title=${(contact ? 'Edit ' : 'New ') + (v.kind === 'customer' ? 'customer' : 'vendor')} icon=${v.kind === 'customer' ? 'users' : 'building-2'} close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Save</${Btn}>`}>
    <div class="col">
      <div class="row"><${Seg} value=${v.kind} onChange=${(k) => u('kind', k)} options=${[{ id: 'customer', label: 'Customer' }, { id: 'vendor', label: 'Vendor' }]} /><span class="grow"></span>
        <${Seg} value=${v.env} onChange=${(e) => u('env', e)} options=${[{ id: 'personal', label: 'Personal' }, { id: 'business', label: 'Business' }]} /></div>
      <div class="grid g2">
        <label class="fld">Name<input class="inp" autofocus value=${v.name} onInput=${(e) => u('name', e.target.value)} /></label>
        <label class="fld">Company<input class="inp" value=${v.company} onInput=${(e) => u('company', e.target.value)} /></label>
        <label class="fld">Email<input class="inp" type="email" value=${v.email} onInput=${(e) => u('email', e.target.value)} /></label>
        <label class="fld">Phone<input class="inp" value=${v.phone} onInput=${(e) => u('phone', e.target.value)} /></label>
      </div>
      <label class="fld">Address<textarea class="inp" rows="3" value=${v.address} onInput=${(e) => u('address', e.target.value)}></textarea></label>
      <label class="fld">Preferred currency<select class="inp" value=${v.currency} onChange=${(e) => u('currency', e.target.value)}><option value="">None</option>${CURS.map((c) => html`<option value=${c}>${c}</option>`)}</select></label>
      <label class="fld">Notes<textarea class="inp" rows="2" value=${v.notes} onInput=${(e) => u('notes', e.target.value)}></textarea></label>
      ${contact && html`<${Toggle} label="Archived (hidden from lists, history kept)" checked=${v.archived} onChange=${(x) => u('archived', x)} />`}
    </div></${Modal}>`;
}

const TYPES = [['cash', 'Cash'], ['bank', 'Bank account'], ['mobile', 'Mobile money (bKash, Nagad, Rocket)'], ['online', 'Online wallet (PayPal, Wise, Payoneer)'], ['card', 'Card'], ['other', 'Other']];

/** Account editor. */
export function AccountEditor({ F, account, close }) {
  const [v, setV] = useState(account ? { ...account } : { env: F.env === 'all' ? 'personal' : F.env, name: '', type: 'bank', currency: 'BDT', opening: '', openingDate: today(), notes: '' });
  const [busy, setBusy] = useState(false);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const locked = account && account.txCount > 0;
  const save = async () => { setBusy(true); try { close(await post('/api/finance/accounts', v)); toast('Account saved', 'ok', 2000); } catch (e) { toastError(e); } finally { setBusy(false); } };
  return html`<${Modal} title=${account ? 'Edit account' : 'Add an account or wallet'} icon="wallet" close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Save</${Btn}>`}>
    <div class="col">
      <${Seg} value=${v.env} onChange=${(e) => !locked && u('env', e)} options=${[{ id: 'personal', label: 'Personal' }, { id: 'business', label: 'Business' }]} />
      <div class="grid g2">
        <label class="fld">Name<input class="inp" autofocus value=${v.name} placeholder="e.g. bKash, City Bank, Wise USD" onInput=${(e) => u('name', e.target.value)} /></label>
        <label class="fld">Type<select class="inp" value=${v.type} onChange=${(e) => u('type', e.target.value)}>${TYPES.map(([k, l]) => html`<option value=${k}>${l}</option>`)}</select></label>
        <label class="fld">Currency<${CurSelect} value=${v.currency} disabled=${locked} onChange=${(c) => u('currency', c)} /></label>
        <label class="fld">Opening balance<${MoneyInput} value=${v.opening} cur=${v.currency} onChange=${(x) => u('opening', x)} /></label>
        <label class="fld">Balance on date<input class="inp" type="date" value=${v.openingDate} onInput=${(e) => u('openingDate', e.target.value)} /></label>
      </div>
      ${locked && html`<p class="tiny faint">The currency and ledger can't change because this account has transactions.</p>`}
      <label class="fld">Notes<input class="inp" value=${v.notes} placeholder="e.g. last 4 digits, branch" onInput=${(e) => u('notes', e.target.value)} /></label>
      ${account && html`<${Toggle} label="Archived (hidden, history kept)" checked=${v.archived} onChange=${(x) => u('archived', x)} />`}
      <p class="tiny faint">The current balance is always calculated from the opening balance and the transactions recorded — it can't drift.</p>
    </div></${Modal}>`;
}

export { Rates, Help, ENV_LABEL, SYM };

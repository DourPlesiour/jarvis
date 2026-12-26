import { html, useState, useEffect, Card, Btn, Icon, Banner, Empty, Table, Modal, Seg, Toggle, Bar, openModal, confirmBox, toast, toastError, get, post, del } from '../../core.js';
import { money, amt, fmtDate, today, ENV_LABEL, CURS, MoneyInput, CurSelect, AccountSelect, CategorySelect, ContactSelect, MethodInput } from './fcore.js';
import { PaymentDialog, BillPayDialog } from './editors.js';

const FREQ = [['daily', 'Daily'], ['weekly', 'Weekly'], ['monthly', 'Monthly'], ['yearly', 'Yearly'], ['custom', 'Every N days']];
const freqLabel = (r) => (r.freq === 'custom' ? `Every ${r.every} days` : r.every > 1 ? `Every ${r.every} ${{ daily: 'days', weekly: 'weeks', monthly: 'months', yearly: 'years' }[r.freq]}` : FREQ.find((f) => f[0] === r.freq)[1]);

function RecurringEditor({ F, item, close }) {
  const [v, setV] = useState(item ? { ...item } : { env: F.env === 'all' ? 'personal' : F.env, kind: 'expense', title: '', amount: '', currency: F.cur, accountId: 0, categoryId: 0, contactId: 0,
    paymentMethod: '', description: '', freq: 'monthly', every: 1, startDate: today(), endDate: '', mode: 'remind', active: true });
  const [busy, setBusy] = useState(false);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const save = async () => { setBusy(true); try { close(await post('/api/finance/recurring', { ...v, every: Number(v.every) || 1 })); toast('Saved', 'ok', 2000); } catch (e) { toastError(e); } finally { setBusy(false); } };
  return html`<${Modal} title=${item ? 'Edit recurring item' : 'New recurring income or expense'} icon="repeat" close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Save</${Btn}>`}>
    <div class="col">
      <div class="row"><${Seg} value=${v.kind} onChange=${(k) => setV({ ...v, kind: k, categoryId: 0, contactId: 0 })} options=${[{ id: 'income', label: 'Income' }, { id: 'expense', label: 'Expense' }]} /><span class="grow"></span>
        <${Seg} value=${v.env} onChange=${(e) => setV({ ...v, env: e, accountId: 0, categoryId: 0, contactId: 0 })} options=${[{ id: 'personal', label: 'Personal' }, { id: 'business', label: 'Business' }]} /></div>
      <label class="fld">Title<input class="inp" autofocus value=${v.title} placeholder="e.g. Rent, Salary, Netflix, Retainer — Acme" onInput=${(e) => u('title', e.target.value)} /></label>
      <div class="grid g2">
        <label class="fld">Amount<div class="row"><${MoneyInput} value=${v.amount} cur=${v.currency} onChange=${(x) => u('amount', x)} /><span style="width:120px"><${CurSelect} value=${v.currency} onChange=${(c) => u('currency', c)} /></span></div></label>
        <label class="fld">Account<${AccountSelect} accounts=${F.meta.accounts} env=${v.env} both value=${v.accountId} placeholder="Choose when recording" onChange=${(id) => u('accountId', id)} /></label>
        <label class="fld">Repeats<select class="inp" value=${v.freq} onChange=${(e) => u('freq', e.target.value)}>${FREQ.map(([k, l]) => html`<option value=${k}>${l}</option>`)}</select></label>
        <label class="fld">${v.freq === 'custom' ? 'Every how many days' : 'Every'}<input class="inp" type="number" min="1" value=${v.every} onInput=${(e) => u('every', e.target.value)} /></label>
        <label class="fld">First date<input class="inp" type="date" value=${v.startDate} onInput=${(e) => u('startDate', e.target.value)} /></label>
        <label class="fld">End date (optional)<input class="inp" type="date" value=${v.endDate} onInput=${(e) => u('endDate', e.target.value)} /></label>
        <label class="fld">Category<${CategorySelect} categories=${F.meta.categories} env=${v.env} kind=${v.kind} value=${v.categoryId} onChange=${(id) => u('categoryId', id)} /></label>
        <label class="fld">${v.kind === 'income' ? 'Customer / payer' : 'Vendor'}<${ContactSelect} env=${v.env} kind=${v.kind === 'income' ? 'customer' : 'vendor'} value=${v.contactId} onChange=${(id) => u('contactId', id)} /></label>
      </div>
      <label class="fld">Payment method<${MethodInput} value=${v.paymentMethod} onChange=${(x) => u('paymentMethod', x)} /></label>
      <div class="col"><label class="chk"><input type="radio" checked=${v.mode === 'remind'} onChange=${() => u('mode', 'remind')} /> <span><b>Remind me</b> — it appears under Upcoming and I record it (amounts like bills can vary)</span></label>
        <label class="chk"><input type="radio" checked=${v.mode === 'auto'} onChange=${() => u('mode', 'auto')} /> <span><b>Record automatically</b> on the due date (needs an account)</span></label></div>
      <p class="tiny faint">Each date is recorded at most once — even if Jarvis was closed on the day, it catches up exactly once and tells you. Dates before today's setup are not back-filled. Deleting a recorded entry skips that date.</p>
      ${item && html`<${Toggle} label="Active" checked=${v.active} onChange=${(x) => u('active', x)} />`}
    </div></${Modal}>`;
}

function PostDialog({ F, item, date, close }) {
  const [v, setV] = useState({ date, amount: item.amount, accountId: item.accountId });
  const [busy, setBusy] = useState(false);
  const save = async () => { setBusy(true); try { close(await post(`/api/finance/recurring/${item.id}/post`, v)); toast('Recorded', 'ok', 2000); } catch (e) { toastError(e); } finally { setBusy(false); } };
  return html`<${Modal} title=${'Record: ' + item.title} icon="repeat" close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Record</${Btn}>`}>
    <div class="grid g2"><label class="fld">Amount (${item.currency})<${MoneyInput} value=${v.amount} cur=${item.currency} onChange=${(x) => setV({ ...v, amount: x })} /></label>
      <label class="fld">Due date<input class="inp" value=${fmtDate(date)} disabled /></label>
      <label class="fld">Account<${AccountSelect} accounts=${F.meta.accounts} env=${item.env} both value=${v.accountId} onChange=${(id) => setV({ ...v, accountId: id })} /></label></div>
    <p class="tiny faint">It is recorded with the due date. Change the amount if this one was different (for example a utility bill).</p>
  </${Modal}>`;
}

function BudgetEditor({ F, budget, close }) {
  const [v, setV] = useState(budget ? { ...budget } : { env: F.env === 'all' ? 'personal' : F.env, name: '', categoryId: 0, period: 'monthly', startDate: '', endDate: '', amount: '', currency: F.cur, warnPct: F.meta.settings.budgetWarnPct || 80, active: true });
  const [busy, setBusy] = useState(false);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const save = async () => { setBusy(true); try { close(await post('/api/finance/budgets', { ...v, warnPct: Number(v.warnPct) })); toast('Budget saved', 'ok', 2000); } catch (e) { toastError(e); } finally { setBusy(false); } };
  return html`<${Modal} title=${budget ? 'Edit budget' : 'New budget'} icon="piggy-bank" close=${close}
    footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Save</${Btn}>`}>
    <div class="col">
      ${!budget && html`<${Seg} value=${v.env} onChange=${(e) => setV({ ...v, env: e, categoryId: 0 })} options=${[{ id: 'personal', label: 'Personal' }, { id: 'business', label: 'Business' }]} />`}
      <div class="grid g2">
        <label class="fld">Category<${CategorySelect} categories=${F.meta.categories} env=${v.env} kind="expense" value=${v.categoryId} label="All expenses" onChange=${(id) => u('categoryId', id)} /></label>
        <label class="fld">Name (optional)<input class="inp" value=${v.name} onInput=${(e) => u('name', e.target.value)} /></label>
        <label class="fld">Limit<div class="row"><${MoneyInput} value=${v.amount} cur=${v.currency} onChange=${(x) => u('amount', x)} /><span style="width:120px"><${CurSelect} value=${v.currency} onChange=${(c) => u('currency', c)} /></span></div></label>
        <label class="fld">Warn me at (% used)<input class="inp" type="number" min="1" max="100" value=${v.warnPct} onInput=${(e) => u('warnPct', e.target.value)} /></label>
        <label class="fld">Period<select class="inp" value=${v.period} onChange=${(e) => u('period', e.target.value)}><option value="monthly">Every month</option><option value="custom">Custom dates</option></select></label>
      </div>
      ${v.period === 'custom' && html`<div class="grid g2"><label class="fld">From<input class="inp" type="date" value=${v.startDate} onInput=${(e) => u('startDate', e.target.value)} /></label><label class="fld">To<input class="inp" type="date" value=${v.endDate} onInput=${(e) => u('endDate', e.target.value)} /></label></div>`}
      ${budget && html`<${Toggle} label="Active" checked=${v.active} onChange=${(x) => u('active', x)} />`}
      <p class="tiny faint">Spending in other currencies is converted to the budget's currency at each expense's own frozen rate.</p>
    </div></${Modal}>`;
}

export function Planning({ F }) {
  const [up, setUp] = useState(null);
  const [recs, setRecs] = useState(null);
  const [buds, setBuds] = useState(null);
  const [month, setMonth] = useState(today().slice(0, 7));
  const load = () => {
    get(`/api/finance/upcoming?env=${F.env}&days=45`).then(setUp).catch(toastError);
    get(`/api/finance/recurring?env=${F.env}`).then(setRecs).catch(toastError);
    get(`/api/finance/budgets?env=${F.env}&ref=${month}-01`).then(setBuds).catch(toastError);
  };
  useEffect(load, [F.env, F.tick, month]);
  const editRec = async (r) => { if (await openModal(RecurringEditor, { F, item: r })) load(); };
  const delRec = async (r) => { if (await confirmBox({ title: 'Delete “' + r.title + '”?', body: 'Future reminders stop. Entries already recorded stay.', confirmText: 'Delete' })) { await del('/api/finance/recurring/' + r.id).catch(toastError); load(); } };
  const recordUp = async (u) => {
    if (u.type === 'recurring') { const r = (recs || []).find((x) => x.id === u.id); if (r && await openModal(PostDialog, { F, item: r, date: u.date })) { load(); F.refresh(); } }
    else if (u.type === 'invoice') { const inv = await get('/api/finance/invoices/' + u.id); if (await openModal(PaymentDialog, { F, invoice: inv.invoice })) load(); }
    else { const b = await get('/api/finance/bills/' + u.id); if (await openModal(BillPayDialog, { F, bill: b.bill })) load(); }
  };
  const skip = async (u) => { if (await confirmBox({ title: 'Skip ' + fmtDate(u.date) + '?', body: `“${u.title}” won't be recorded for this date.`, confirmText: 'Skip' })) { await post(`/api/finance/recurring/${u.id}/skip`, { date: u.date }).catch(toastError); load(); } };
  const editBud = async (b) => { if (await openModal(BudgetEditor, { F, budget: b })) load(); };
  const delBud = async (b) => { if (await confirmBox({ title: 'Delete budget?', body: 'Spending records are not affected.', confirmText: 'Delete' })) { await del('/api/finance/budgets/' + b.id).catch(toastError); load(); } };
  return html`<div class="grid g2">
    <${Card} title="Upcoming & due" sub="next 45 days, plus anything overdue">
      ${up && up.length ? html`<ul class="list">${up.map((u) => html`<li>
        <${Icon} n=${u.type === 'invoice' ? 'receipt' : u.type === 'bill' ? 'file-text' : 'repeat'} cls="sm faint" />
        <div class="grow" style="min-width:0"><div class="ellip">${u.title}</div><div class="tiny faint">${u.type === 'invoice' ? 'Invoice due — money owed to you' : u.type === 'bill' ? 'Bill due' : (u.mode === 'auto' ? 'Records automatically' : 'Reminder') + (u.account ? ' · ' + u.account : '')}</div></div>
        <span class=${'small nowrap ' + (u.overdue ? 'bad' : 'faint')}>${u.overdue ? 'overdue · ' : ''}${fmtDate(u.date)}</span>
        <b class=${'small nowrap ' + (u.kind === 'income' ? 'ok' : '')}>${amt(u.amount, u.currency)}</b>
        <${Btn} size="sm" onClick=${() => recordUp(u)}>${u.type === 'invoice' ? 'Payment' : u.type === 'bill' ? 'Pay' : 'Record'}</${Btn}>
        ${u.type === 'recurring' && html`<${Btn} size="sm" kind="ghost" title="Skip this date" onClick=${() => skip(u)}>Skip</${Btn}>`}</li>`)}</ul>`
        : html`<p class="muted small">${up ? 'Nothing due.' : 'Loading…'}</p>`}
    </${Card}>
    <${Card} title="Budgets" right=${html`<input class="inp" type="month" value=${month} onInput=${(e) => setMonth(e.target.value || today().slice(0, 7))} /><${Btn} size="sm" icon="plus" onClick=${() => openModal(BudgetEditor, { F }).then((r) => r && load())}>Budget</${Btn}>`}>
      ${buds && buds.length ? buds.map((b) => html`<div class="mb budget">
        <div class="row small"><b class="grow ellip">${b.name || b.categoryName || 'All expenses'}${F.env === 'all' ? html` <span class="faint tiny">${ENV_LABEL[b.env]}</span>` : ''}${!b.active ? html` <span class="pill">paused</span>` : ''}</b>
          <span class=${b.state === 'over' ? 'bad' : b.state === 'warn' ? 'warn' : 'muted'}>${amt(b.spent, b.currency)} of ${amt(b.amount, b.currency)}</span>
          <${Btn} size="sm" kind="ghost" icon="pencil" onClick=${() => editBud(b)} /><${Btn} size="sm" kind="ghost" icon="x" onClick=${() => delBud(b)} /></div>
        <${Bar} value=${Math.min(b.percent, 100)} kind=${b.state === 'over' ? 'bad' : b.state === 'warn' ? 'warn' : 'ok'} thick />
        <div class="tiny faint">${b.percent}% used · ${b.state === 'over' ? html`<span class="bad">${amt(String(-parseFloat(b.remaining)), b.currency)} over</span>` : amt(b.remaining, b.currency) + ' left'} · ${fmtDate(b.periodFrom)} – ${fmtDate(b.periodTo)}</div></div>`)
        : html`<${Empty} icon="piggy-bank" title=${buds ? 'No budgets' : 'Loading…'}>Set a monthly limit for a category (or all spending) and Jarvis warns you as you get close.</${Empty}>`}
    </${Card}>
    <${Card} cls="span2" title="Recurring income & expenses" right=${html`<${Btn} size="sm" kind="primary" icon="plus" onClick=${() => openModal(RecurringEditor, { F }).then((r) => r && load())}>New recurring item</${Btn}>`}>
      <${Table} rows=${recs || []} empty=${html`<p class="muted small">Add rent, salaries, subscriptions or regular client payments.</p>`} cols=${[
        { key: 'title', label: 'Title', render: (r) => html`<a onClick=${() => editRec(r)}>${r.title}</a>${!r.active ? html` <span class="pill">paused</span>` : ''}${F.env === 'all' ? html` <span class="faint tiny">${ENV_LABEL[r.env]}</span>` : ''}` },
        { key: 'kind', label: 'Type', render: (r) => html`<span class=${'pill ' + (r.kind === 'income' ? 'ok' : '')}>${r.kind}</span>` },
        { key: 'amount', label: 'Amount', cls: 'num', render: (r) => amt(r.amount, r.currency) },
        { key: 'freq', label: 'Repeats', render: freqLabel },
        { key: 'nextDate', label: 'Next', render: (r) => (r.nextDate ? fmtDate(r.nextDate) : html`<span class="faint">—</span>`) },
        { key: 'mode', label: 'Mode', render: (r) => (r.mode === 'auto' ? html`<span class="pill info">automatic</span>` : html`<span class="pill">reminder</span>`) },
        { key: 'accountName', label: 'Account' }, { key: 'posted', label: 'Recorded', cls: 'num' },
        { label: '', cls: 'acts', render: (r) => html`<${Btn} size="sm" kind="ghost" icon="pencil" onClick=${() => editRec(r)} /><${Btn} size="sm" kind="ghost" icon="trash-2" onClick=${() => delRec(r)} />` },
      ]} />
    </${Card}>
  </div>`;
}

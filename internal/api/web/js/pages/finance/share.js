// Personal and Business sharing: who owes whom, settling up, moving and splitting entries.
import { html, useState, Card, Btn, Icon, Modal, openModal, toast, toastError, post } from '../../core.js';
import { amt, money, plain, toMinor, today, uuid, ENV_LABEL, AccountSelect, CategorySelect, MoneyInput, RateBox } from './fcore.js';

export const other = (env) => (env === 'personal' ? 'business' : 'personal');

/** "Business owes Personal" with one button to pay it back. Hidden when settled. */
export function BetweenCard({ F, list, cls = '' }) {
  if (!list || !list.length) return null;
  return html`<${Card} cls=${'between ' + cls} title="Between Personal and Business" sub="paid by one, counted in the other">${list.map((o) => html`<div class="set"><span class="ico"><${Icon} n="arrow-left-right" /></span>
      <div class="grow"><b>${ENV_LABEL[o.from]} owes ${ENV_LABEL[o.to]} ${amt(o.amount, o.currency)}</b><span class="muted small">From ${o.entries} entr${o.entries === 1 ? 'y' : 'ies'}. A payment between your accounts clears it.</span></div>
      <${Btn} onClick=${() => openModal(SettleDialog, { F, o }).then((r) => r && F.refresh())}>Settle up</${Btn}></div>`)}</${Card}>`;
}

function SettleDialog({ F, o, close }) {
  const [ref] = useState(uuid());
  const accs = F.meta.accounts.filter((a) => !a.archived);
  const best = (env) => (accs.find((a) => a.env === env && a.currency === o.currency) || accs.find((a) => a.env === env) || {}).id || 0;
  const [v, setV] = useState({ from: best(o.from), to: best(o.to), amount: o.amount, otherAmount: '', date: today() });
  const [busy, setBusy] = useState(false);
  const from = accs.find((a) => a.id === v.from), to = accs.find((a) => a.id === v.to);
  const cross = from && to && from.currency !== to.currency;
  const fits = from && to && (from.currency === o.currency || to.currency === o.currency);
  const inFrom = from && from.currency === o.currency; // the debt is in the sending account's currency
  const save = async () => {
    setBusy(true);
    try {
      const body = { method: 'settle', platform: o.currency, fromAccountId: v.from, toAccountId: v.to, date: v.date, clientRef: ref, note: 'Settle up',
        fromAmount: !cross || inFrom ? v.amount : v.otherAmount, toAmount: cross ? (inFrom ? v.otherAmount : v.amount) : '' };
      close(await post('/api/finance/transfers', body)); toast('Settled', 'ok', 2500);
    } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  const foreign = cross && (inFrom ? to : from);
  return html`<${Modal} title="Settle up" icon="arrow-left-right" close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} disabled=${!fits} onClick=${save}>Record payment</${Btn}>`}>
    <div class="col"><p class="muted" style="margin:0">Move the money in your bank or wallet first, then record it here. It is a transfer, so it never counts as income or an expense.</p>
      <div class="grid g2"><label class="fld">${ENV_LABEL[o.from]} pays from<${AccountSelect} accounts=${accs} env=${o.from} value=${v.from} onChange=${(id) => setV({ ...v, from: id })} /></label>
        <label class="fld">${ENV_LABEL[o.to]} receives in<${AccountSelect} accounts=${accs} env=${o.to} value=${v.to} onChange=${(id) => setV({ ...v, to: id })} /></label>
        <label class="fld">Amount cleared (${o.currency})<${MoneyInput} value=${v.amount} cur=${o.currency} onChange=${(x) => setV({ ...v, amount: x })} /></label>
        <label class="fld">Date<input class="inp" type="date" value=${v.date} onInput=${(e) => setV({ ...v, date: e.target.value })} /></label></div>
      ${from && to && !fits && html`<p class="warn small">One of the accounts must use ${o.currency}.</p>`}
      ${cross && fits && html`<div class="fx-sec"><${RateBox} amount=${v.amount} cur=${o.currency} accCur=${foreign.currency} accName=${foreign.name} value=${v.otherAmount} onChange=${(x) => setV((s) => ({ ...s, otherAmount: x }))} rates=${F.meta.rates.current} dir=${inFrom ? 'in' : 'out'} /></div>`}
    </div></${Modal}>`;
}

/** Gives part of an entry to the other ledger. */
export function SplitDialog({ F, t, close }) {
  const env = other(t.env), total = toMinor(t.amount);
  const [amount, setAmount] = useState(plain(Math.round(total / 2)));
  const [category, setCategory] = useState(0);
  const [busy, setBusy] = useState(false);
  const share = toMinor(amount), ok = share > 0 && share < total;
  const save = async () => { setBusy(true); try { close(await post(`/api/finance/transactions/${t.id}/split`, { amount, categoryId: category })); toast('Split', 'ok', 2000); } catch (e) { toastError(e); } finally { setBusy(false); } };
  return html`<${Modal} title=${`Split “${t.title}”`} icon="split" close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} disabled=${!ok} onClick=${save}>Split</${Btn}>`}>
    <div class="col gap"><div class="split-b"><div style=${{ flex: Math.max(0.12, 1 - share / total) }}><span>${ENV_LABEL[t.env]}</span><b>${money(total - share, t.currency)}</b></div><div class="o" style=${{ flex: Math.max(0.12, share / total) }}><span>${ENV_LABEL[env]}</span><b>${money(share, t.currency)}</b></div></div>
      <div class="chips">${[20, 30, 50, 60, 80].map((p) => html`<button type="button" class=${'chip-b' + (Math.round((share / total) * 100) === p ? ' on' : '')} onClick=${() => setAmount(plain(Math.round((total * p) / 100)))}>${p}% ${ENV_LABEL[env]}</button>`)}</div>
      <div class="grid g2"><label class="fld">${ENV_LABEL[env]} share<${MoneyInput} value=${amount} cur=${t.currency} onChange=${setAmount} /></label>
        <label class="fld">${ENV_LABEL[env]} category<${CategorySelect} categories=${F.meta.categories} env=${env} kind=${t.kind} value=${category} onChange=${setCategory} label="Same as now, if there is one" /></label></div>
      <p class="faint small">Account balances don't change. You can join the two parts again.</p></div></${Modal}>`;
}

export async function moveEntries(F, ids, env) {
  try {
    const r = await post('/api/finance/transactions/move', { ids, env });
    toast(`${r.moved} moved to ${ENV_LABEL[env]}${r.uncategorised ? `, ${r.uncategorised} need a category` : ''}${r.skipped.length ? `. Skipped: ${r.skipped.slice(0, 2).join('; ')}` : ''}`, r.skipped.length ? 'warn' : 'ok', r.skipped.length ? 8000 : 3000);
    return r;
  } catch (e) { toastError(e); return null; }
}

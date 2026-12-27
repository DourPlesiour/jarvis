// Finance & Accounting module : personal and business ledgers,
// invoices, bills, recurring items, budgets, reports and backups.
import { html, useState, useEffect, useCallback, Page, Btn, Icon, Banner, Tabs, Seg, Menu, openModal, toast, toastError, get, post, Loading, useRef, fly } from '../core.js';
import { ENV_LABEL } from './finance/fcore.js';
import { FinDashboard } from './finance/dashboard.js';
import { Transactions, TxEditor, TransferEditor } from './finance/transactions.js';
import { Invoices, InvoiceEditor, InvoiceView } from './finance/invoices.js';
import { Contacts, Accounts, Bills } from './finance/people.js';
import { Planning } from './finance/planning.js';
import { Reports } from './finance/reports.js';
import { Pro } from './finance/pro.js';
import { FinSettings, LockScreen } from './finance/fsettings.js';
import { PaymentDialog, AccountEditor } from './finance/editors.js';

const TABS = [
  { id: 'dashboard', label: 'Overview', icon: 'layout-dashboard', C: FinDashboard },
  { id: 'transactions', label: 'Transactions', icon: 'banknote', C: Transactions },
  { id: 'invoices', label: 'Invoices', icon: 'receipt', C: Invoices },
  { id: 'bills', label: 'Bills', icon: 'file-text', C: Bills, top: 'Bills & plans' },
  { id: 'planning', label: 'Recurring and budgets', icon: 'repeat', C: Planning, in: 'bills' },
  { id: 'accounts', label: 'Accounts', icon: 'wallet', C: Accounts, top: 'Accounts & people' },
  { id: 'contacts', label: 'Customers and vendors', icon: 'users', C: Contacts, in: 'accounts' },
  { id: 'reports', label: 'Reports', icon: 'chart-column', C: Reports },
  { id: 'pro', label: 'Pro', icon: 'calculator', C: Pro, pro: true },
  { id: 'settings', label: 'Settings', icon: 'settings', C: FinSettings },
];

function parseRoute() {
  const m = location.hash.match(/^#\/finance(?:\/([a-z]+))?(?:\?(.*))?$/);
  const tab = m && m[1] && TABS.some((t) => t.id === m[1]) ? m[1] : 'dashboard';
  return { tab, params: Object.fromEntries(new URLSearchParams((m && m[2]) || '')) };
}

const store = { get: (k, d) => { try { return localStorage.getItem(k) || d; } catch (_) { return d; } }, set: (k, v) => { try { localStorage.setItem(k, v); } catch (_) { /* ignore */ } } };

export function Finance({ ctx }) {
  const [route, setRoute] = useState(parseRoute());
  const [env, setEnvState] = useState(store.get('jarvis.finance.env', 'business'));
  const [meta, setMeta] = useState(null);
  const [locked, setLocked] = useState(false);
  const [err, setErr] = useState(null);
  const [tick, setTick] = useState(0);
  const asked = useRef(null), spot = useRef({ pos: 0, dir: '' });
  const loadMeta = useCallback(async () => {
    try { const m = await get('/api/finance/meta'); setMeta(m); setLocked(false); setErr(null); }
    catch (e) { if (e.status === 423) setLocked(true); else setErr(e); }
  }, []);
  useEffect(() => { loadMeta(); }, []);
  useEffect(() => {
    const f = () => setRoute(parseRoute());
    window.addEventListener('hashchange', f);
    return () => window.removeEventListener('hashchange', f);
  }, []);
  // something was added from the command bar
  useEffect(() => { const f = () => { loadMeta(); setTick((t) => t + 1); }; window.addEventListener('jarvis:changed', f); return () => window.removeEventListener('jarvis:changed', f); }, []);
  // if the server locks Finance (idle timeout), show the lock screen
  useEffect(() => {
    const t = setInterval(async () => { try { const s = await get('/api/finance/lock'); if (s.pinSet && !s.unlocked) setLocked(true); } catch (_) { /* ignore */ } }, 30000);
    return () => clearInterval(t);
  }, []);
  const setEnv = (e) => { setEnvState(e); store.set('jarvis.finance.env', e); };
  const go = (tab, params = {}) => {
    const q = new URLSearchParams(Object.entries(params).filter(([, v]) => v != null && v !== '')).toString();
    location.hash = '#/finance/' + tab + (q ? '?' + q : '');
  };
  const refresh = () => { loadMeta(); setTick((t) => t + 1); };
  if (locked) return html`<${Page} title="Finance"><${LockScreen} onUnlock=${() => { loadMeta(); setTick((t) => t + 1); }} /></${Page}>`;
  if (err) return html`<${Page} title="Finance"><${Banner} kind="bad" title="Finance couldn't load" actions=${html`<${Btn} onClick=${loadMeta}>Retry</${Btn}>`}>${err.message}</${Banner}></${Page}>`;
  if (!meta) return html`<${Loading} />`;
  const cur = env === 'all' ? meta.settings.reportingCurrency.business : meta.settings.reportingCurrency[env];
  const refreshRates = async () => {
    try { await post('/api/finance/rates/refresh'); toast('Exchange rates updated', 'ok', 2500); refresh(); } catch (e) { toastError(e); }
  };
  const F = { meta, env, cur, tick, params: route.params, go, refresh, refreshRates, ctx };
  const after = (r) => { if (r) { fly('finance', 'banknote'); refresh(); } return r; };
  F.actions = {
    income: (preset) => openModal(TxEditor, { F, kind: 'income', preset }).then(after),
    expense: (preset) => openModal(TxEditor, { F, kind: 'expense', preset }).then(after),
    transfer: (preset) => openModal(TransferEditor, { F, preset }).then(after),
    p2p: () => openModal(TransferEditor, { F, preset: { method: 'p2p', platform: 'Binance P2P' } }).then(after),
    withdrawal: () => openModal(TransferEditor, { F, preset: { method: 'withdrawal', platform: 'Payoneer' } }).then(after),
    account: () => openModal(AccountEditor, { F }).then(after),
    payment: () => openModal(PaymentDialog, { F }).then(after),
    invoice: async (preset) => {
      const r = await openModal(InvoiceEditor, { F, invoice: null, preset });
      if (r) { refresh(); openModal(InvoiceView, { F, id: r.id }).then(refresh); }
      return r;
    },
  };
  // the + button in the top bar opens Finance with ?add=expense
  if (route.params.add && F.actions[route.params.add] && asked.current !== route) {
    asked.current = route; const what = route.params.add;
    history.replaceState(null, '', '#/finance/' + route.tab);
    setTimeout(() => F.actions[what]());
  }
  const tabs = TABS.filter((t) => !t.pro || meta.settings.proTools);
  const tab = tabs.find((t) => t.id === route.tab) || TABS[0];
  const pos = TABS.indexOf(tab);
  if (spot.current.pos !== pos) spot.current = { pos, dir: pos > spot.current.pos ? 'fwd' : 'back' };
  const pair = TABS.filter((t) => (t.in || t.id) === (tab.in || tab.id));
  const lockNow = async () => { await post('/api/finance/lock/lock').catch(toastError); setLocked(true); };
  return html`<${Page} title="Finance" 
    actions=${html`<${Seg} value=${env} onChange=${setEnv} options=${[{ id: 'personal', label: 'Personal' }, { id: 'business', label: 'Business' }, { id: 'all', label: 'Both' }]} />
      <${Btn} icon="arrow-down-left" onClick=${() => F.actions.income()}>Income</${Btn}>
      <${Btn} icon="arrow-up-right" onClick=${() => F.actions.expense()}>Expense</${Btn}>
      <${Menu} kind="primary" icon="plus" label="More" items=${[{ icon: 'file-plus', label: 'New invoice', do: () => F.actions.invoice() }, { icon: 'hand-coins', label: 'Invoice payment', do: () => F.actions.payment() },
        { icon: 'arrow-left-right', label: 'Transfer', do: () => F.actions.transfer() }, { icon: 'landmark', label: 'Payoneer withdrawal', do: () => F.actions.withdrawal() }, { icon: 'users', label: 'P2P exchange', do: () => F.actions.p2p() }]} />
      ${meta.settings.pinSet && html`<${Btn} kind="ghost" icon="lock" title="Lock Finance" onClick=${lockNow} />`}`}>
    <${Tabs} value=${tab.in || tab.id} onChange=${(id) => go(id)} tabs=${tabs.filter((t) => !t.in).map((t) => ({ id: t.id, label: t.top || t.label, icon: t.icon }))} />
    ${pair.length > 1 && html`<div class="mb"><${Seg} value=${tab.id} onChange=${(id) => go(id)} options=${pair} /></div>`}
    <div class=${'fin pg ' + spot.current.dir} key=${tab.id}><${tab.C} F=${F} /></div>
  </${Page}>`;
}

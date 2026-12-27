// Work timer pieces shared by the top bar, dashboard and Work page.
import { html, useState, useEffect, useRef, useCallback, Btn, Icon, get, post, toast, toastError, fly } from './core.js';

export const hm = (s) => { const m = Math.floor((s || 0) / 60); return m < 60 ? `${m} min` : `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, '0')} min`; };
export const clock = (s) => [Math.floor(s / 3600), Math.floor(s / 60) % 60, Math.floor(s) % 60].map((x) => String(x).padStart(2, '0')).join(':');
export const changed = () => window.dispatchEvent(new Event('jarvis:changed'));

/** Work overview that refreshes every 30 s and whenever something changes. */
export function useWork() {
  const [o, setO] = useState(null);
  const at = useRef(0);
  const load = useCallback(async () => { try { const r = await get('/api/work'); at.current = Date.now(); setO(r); } catch (_) { /* try again later */ } }, []);
  useEffect(() => {
    load();
    const t = setInterval(load, 30000);
    window.addEventListener('jarvis:changed', load);
    return () => { clearInterval(t); window.removeEventListener('jarvis:changed', load); };
  }, []);
  return { o, load, at };
}

/** Seconds of the running timer, ticking once a second. */
export function useTick(running, at) {
  const [, set] = useState(0);
  useEffect(() => { if (!running) return undefined; const t = setInterval(() => set((x) => x + 1), 1000); return () => clearInterval(t); }, [!!running]);
  return running ? running.seconds + Math.max(0, (Date.now() - at.current) / 1000) : 0;
}

export async function stopTimer() {
  try { const r = await post('/api/work/timer/stop'); if (r.entry) toast(`${hm(r.entry.seconds)} saved on ${r.entry.projectName}`, 'ok'); changed(); } catch (e) { toastError(e); }
}

export function TimerChip({ nav }) {
  const { o, at } = useWork();
  const run = o && o.running;
  const s = useTick(run, at);
  if (!run) return null;
  return html`<span class="timer-chip" title=${run.projectName + (run.note ? ' — ' + run.note : '')} onClick=${() => nav('work')}><i class="live"></i><b>${clock(s)}</b><span class="ellip muted">${run.projectName}</span>
    <${Btn} size="sm" kind="ghost" icon="square" title="Stop timer" onClick=${(e) => { e.stopPropagation(); stopTimer(); }} /></span>`;
}

export const dueText = (t) => {
  if (!t.dueDate) return '';
  const d = new Date(t.dueDate + 'T00:00:00'), n = new Date(); n.setHours(0, 0, 0, 0);
  const days = Math.round((d - n) / 864e5);
  if (days === 0) return 'Today';
  if (days === 1) return 'Tomorrow';
  if (days === -1) return 'Yesterday';
  if (days < 0) return `${-days} days late`;
  return days < 7 ? d.toLocaleDateString('en-GB', { weekday: 'long' }) : d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: d.getFullYear() === n.getFullYear() ? undefined : 'numeric' });
};

export function TaskRow({ t, onEdit, onDelete, onStart }) {
  const toggle = async () => { try { await post(`/api/work/tasks/${t.id}/done`, { done: !t.done }); changed(); } catch (e) { toastError(e); } };
  const late = t.overdue, today = dueText(t) === 'Today';
  return html`<div data-k=${t.id} class=${'task' + (t.done ? ' done' : '')}><input type="checkbox" checked=${t.done} onChange=${toggle} aria-label=${'Done: ' + t.title} />
    <span class="grow t ellip" title=${t.notes || t.title}>${t.priority > 0 && !t.done && html`<${Icon} n="star" cls="sm warn" title="Important" /> `}${t.title}</span>
    ${t.projectName && html`<span class="faint small ellip">${t.projectName}</span>`}
    ${t.dueDate && !t.done && html`<span class=${'small nowrap ' + (late ? 'bad' : today ? 'warn' : 'muted')}>${dueText(t)}</span>`}
    ${(onEdit || onDelete || onStart) && html`<span class="ops">${onStart && t.projectId > 0 && !t.done && html`<${Btn} size="sm" kind="ghost" icon="play" title="Start timer" onClick=${() => onStart(t)} />`}
      ${onEdit && html`<${Btn} size="sm" kind="ghost" icon="pencil" title="Edit" onClick=${() => onEdit(t)} />`}${onDelete && html`<${Btn} size="sm" kind="ghost" icon="trash-2" title="Delete" onClick=${() => onDelete(t)} />`}</span>`}</div>`;
}

/** Quick add: understands "send invoice friday". */
export function QuickTask({ projectId }) {
  const [v, setV] = useState('');
  const add = async (e) => {
    e.preventDefault();
    const text = v.trim();
    if (!text) return;
    try {
      let body = { title: text };
      const a = await get('/api/ask?q=' + encodeURIComponent('task: ' + text)).catch(() => null);
      if (a && a.kind === 'task' && a.do) body = a.do.body;
      await post('/api/work/tasks', { ...body, projectId: projectId || 0 });
      setV(''); fly('work', 'list-checks'); changed();
    } catch (er) { toastError(er); }
  };
  return html`<form class="task-in" onSubmit=${add}><input class="inp" value=${v} maxlength="250" aria-label="New task" placeholder="Send the invoice friday" onInput=${(e) => setV(e.target.value)} /><${Btn} type="submit" icon="plus" disabled=${!v.trim()}>Add</${Btn}></form>`;
}

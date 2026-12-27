// Work: tasks, time tracking and turning hours into invoices.
import { html, useState, useEffect, Page, Card, Btn, Icon, Empty, Tabs, Modal, Table, Toggle, openModal, confirmBox, useLoad, get, post, del, toast, toastError, later, useFlip, useRef, Loading } from '../core.js';
import { useWork, useTick, clock, hm, stopTimer, TaskRow, QuickTask, changed } from '../work-ui.js';
import { amt, money, CURS, MoneyInput, today, fmtDate, iso } from './finance/fcore.js';

function ProjectEditor({ p, close }) {
  const [v, setV] = useState(p || { name: '', clientId: 0, clientName: '', rate: '', currency: 'USD' });
  const [contacts, setContacts] = useState([]);
  const [busy, setBusy] = useState(false);
  useEffect(() => { get('/api/finance/meta').then((m) => setContacts((m.contacts || []).filter((c) => c.kind !== 'vendor'))).catch(() => {}); }, []);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const save = async () => {
    setBusy(true);
    try { const r = await post('/api/work/projects', { ...v, rate: v.rate || '0' }); changed(); close(r); } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  const client = (name) => { const c = contacts.find((x) => x.name === name); setV((o) => ({ ...o, clientName: name, clientId: c ? c.id : 0 })); };
  return html`<${Modal} title=${p ? 'Edit project' : 'New project'} icon="folder" close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>${p ? 'Save changes' : 'Create project'}</${Btn}>`}>
    <div class="col"><label class="fld">Name<input class="inp" autofocus value=${v.name} onInput=${(e) => u('name', e.target.value)} /></label>
      <label class="fld">Client<input class="inp" list="wk-clients" value=${v.clientName} placeholder="Leave empty for your own work" onInput=${(e) => client(e.target.value)} /><datalist id="wk-clients">${contacts.map((c) => html`<option value=${c.name} />`)}</datalist></label>
      <div class="grid g2"><label class="fld">Hourly rate<${MoneyInput} value=${v.rate} cur=${v.currency} onChange=${(x) => u('rate', x)} /></label>
        <label class="fld">Currency<select class="inp" value=${v.currency} onChange=${(e) => u('currency', e.target.value)}>${CURS.map((c) => html`<option>${c}</option>`)}</select></label></div>
      ${p && html`<${Toggle} label="Archived (hidden from lists)" checked=${v.archived} onChange=${(x) => u('archived', x)} />`}</div></${Modal}>`;
}

function TaskEditor({ t, projects, close }) {
  const [v, setV] = useState(t);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const save = async () => { try { await post('/api/work/tasks', v); changed(); close(true); } catch (e) { toastError(e); } };
  return html`<${Modal} title="Edit task" icon="list-checks" close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" onClick=${save}>Save changes</${Btn}>`}>
    <div class="col"><label class="fld">Task<input class="inp" autofocus value=${v.title} onInput=${(e) => u('title', e.target.value)} /></label>
      <div class="grid g2"><label class="fld">Due<input class="inp" type="date" value=${v.dueDate} onInput=${(e) => u('dueDate', e.target.value)} /></label>
        <label class="fld">Project<select class="inp" value=${v.projectId} onChange=${(e) => u('projectId', Number(e.target.value))}><option value="0">None</option>${projects.filter((p) => !p.archived || p.id === v.projectId).map((p) => html`<option value=${p.id}>${p.name}</option>`)}</select></label></div>
      <${Toggle} label="Important" checked=${v.priority > 0} onChange=${(x) => u('priority', x ? 1 : 0)} />
      <label class="fld">Notes<textarea class="inp" rows="3" value=${v.notes} onInput=${(e) => u('notes', e.target.value)}></textarea></label></div></${Modal}>`;
}

function TimeEditor({ e: entry, projects, close }) {
  const secs = entry ? entry.seconds : 3600;
  const [v, setV] = useState({ projectId: entry ? entry.projectId : (projects[0] || {}).id, day: entry ? entry.day : today(), note: entry ? entry.note : '', billable: entry ? entry.billable : true,
    h: String(Math.floor(secs / 3600)), m: String(Math.floor(secs / 60) % 60) });
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const save = async () => {
    // keep the exact seconds when the time itself wasn't changed
    let seconds = (Number(v.h) || 0) * 3600 + (Number(v.m) || 0) * 60;
    if (entry && Math.floor(secs / 60) * 60 === seconds) seconds = secs;
    try { await post('/api/work/time', { id: entry ? entry.id : 0, projectId: v.projectId, day: v.day, note: v.note, billable: v.billable, seconds }); changed(); close(true); } catch (e) { toastError(e); }
  };
  return html`<${Modal} title=${entry ? 'Edit time' : 'Add time'} icon="clock" close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" onClick=${save}>${entry ? 'Save changes' : 'Add time'}</${Btn}>`}>
    <div class="col"><label class="fld">Project<select class="inp" value=${v.projectId} onChange=${(e) => u('projectId', Number(e.target.value))}>${projects.filter((p) => !p.archived || p.id === v.projectId).map((p) => html`<option value=${p.id}>${p.name}</option>`)}</select></label>
      <label class="fld">What you did<input class="inp" value=${v.note} placeholder="Becomes the line on the invoice" onInput=${(e) => u('note', e.target.value)} /></label>
      <div class="grid g3"><label class="fld">Day<input class="inp" type="date" value=${v.day} onInput=${(e) => u('day', e.target.value)} /></label>
        <label class="fld">Hours<input class="inp" type="number" min="0" max="24" value=${v.h} onInput=${(e) => u('h', e.target.value)} /></label>
        <label class="fld">Minutes<input class="inp" type="number" min="0" max="59" value=${v.m} onInput=${(e) => u('m', e.target.value)} /></label></div>
      <${Toggle} label="Billable" checked=${v.billable} onChange=${(x) => u('billable', x)} /></div></${Modal}>`;
}

export const newProject = () => openModal(ProjectEditor, {});

/** Running timer, or the form to start one. */
export function TimerCard({ o, at, projects }) {
  const s = useTick(o.running, at);
  const active = projects.filter((p) => !p.archived);
  const [pid, setPid] = useState(0);
  const [note, setNote] = useState('');
  const start = async () => {
    try { await post('/api/work/timer/start', { projectId: pid || active[0].id, note }); setNote(''); changed(); } catch (e) { toastError(e); }
  };
  if (o.running) return html`<div class="timer"><i class="live"></i><div class="grow" style="min-width:0"><div class="clock">${clock(s)}</div><div class="muted ellip">${o.running.projectName}${o.running.note ? ' · ' + o.running.note : ''}</div></div><${Btn} kind="primary" icon="square" onClick=${stopTimer}>Stop</${Btn}></div>`;
  if (!active.length) return html`<div class="row"><span class="grow muted">Create a project to start tracking time.</span><${Btn} kind="primary" icon="plus" onClick=${newProject}>New project</${Btn}></div>`;
  return html`<div class="row wrap timer-form"><select class="inp grow" aria-label="Project" value=${pid || active[0].id} onChange=${(e) => setPid(Number(e.target.value))}>${active.map((p) => html`<option value=${p.id}>${p.name}</option>`)}</select>
    <input class="inp grow" aria-label="What you're doing" value=${note} placeholder="What you're doing" onInput=${(e) => setNote(e.target.value)} onKeyDown=${(e) => e.key === 'Enter' && start()} /><${Btn} kind="primary" icon="play" onClick=${start}>Start</${Btn}></div>`;
}

export function Days({ days }) {
  const max = Math.max(3600, ...days.map((d) => d.seconds));
  return html`<div class="days" role="img" aria-label="Hours in the last 14 days">${days.map((d) => { const t = new Date(d.day + 'T00:00:00'); return html`<div class=${d.seconds ? '' : 'z'} title=${fmtDate(d.day) + ': ' + hm(d.seconds)}><i style=${{ height: Math.max(2, (d.seconds / max) * 54) + 'px' }}></i>${t.toLocaleDateString('en-GB', { weekday: 'narrow' })}</div>`; })}</div>`;
}

export function Work({ ctx }) {
  const [tab, setTab] = useState('tasks');
  const { o, at } = useWork();
  const { data, err, reload } = useLoad(async () => {
    const from = iso(new Date(Date.now() - 60 * 864e5));
    const [projects, open, done, time] = await Promise.all([get('/api/work/projects'), get('/api/work/tasks'), get('/api/work/tasks?done=1&limit=50'), get('/api/work/time?from=' + from)]);
    return { projects, open, done, time };
  });
  useEffect(() => { window.addEventListener('jarvis:changed', reload); return () => window.removeEventListener('jarvis:changed', reload); }, [reload]);
  const [gone, setGone] = useState([]); // deleted, but Undo is still possible
  const list = useRef(null);
  useFlip(list, data && gone.join() + data.open.map((t) => t.id + t.dueDate).join());
  if (err) return html`<${Page} title="Work"><p class="bad">${err.message}</p><${Btn} onClick=${reload}>Retry</${Btn}></${Page}>`;
  if (!o || !data) return html`<${Loading} />`;
  const { projects, done, time } = data, open = data.open.filter((t) => !gone.includes(t.id));
  const unbilled = Object.entries(o.unbilled).map(([c, v]) => money(v, c)).join(' + ');
  const bill = async (p) => {
    if (!(await confirmBox({ title: `Bill ${p.name}?`, body: `${hm(p.unbilledSeconds)} at ${amt(p.rate, p.currency)} an hour makes a draft invoice of about ${amt(p.unbilled, p.currency)} for ${p.clientName || 'this client'}. You can edit it before sending.`, confirmText: 'Create draft invoice' }))) return;
    try { const v = await post(`/api/work/projects/${p.id}/bill`); toast(`Draft ${v.number} created`, 'ok'); changed(); ctx.nav('finance/invoices?open=' + v.id); } catch (e) { toastError(e); }
  };
  const start = (t) => post('/api/work/timer/start', { projectId: t.projectId, taskId: t.id, note: t.title }).then(changed).catch(toastError);
  const remove = async (url, title, body) => { if (await confirmBox({ title, body, confirmText: 'Delete', danger: true })) { try { await del(url); changed(); } catch (e) { toastError(e); } } };
  const dropTask = (x) => { setGone((g) => [...g, x.id]); later(`Deleted “${x.title}”`, async () => { await del('/api/work/tasks/' + x.id); changed(); }, () => setGone((g) => g.filter((i) => i !== x.id))); };
  const today0 = today();
  const groups = [['Overdue', open.filter((t) => t.overdue)], ['Today', open.filter((t) => t.dueDate === today0)], ['Coming up', open.filter((t) => t.dueDate > today0)], ['No date', open.filter((t) => !t.dueDate)]].filter((g) => g[1].length);
  return html`<${Page} title="Work" sub="Tasks, time and unbilled hours in one place." actions=${html`<${Btn} icon="clock" disabled=${!projects.length} onClick=${() => openModal(TimeEditor, { projects })}>Add time</${Btn}><${Btn} icon="plus" onClick=${newProject}>New project</${Btn}>`}>
    <div class="grid g3">
      <${Card} cls="span2" title="Timer"><${TimerCard} o=${o} at=${at} projects=${projects} /></${Card}>
      <${Card} title="Last 14 days" right=${html`<span class="muted small">${hm(o.weekSeconds)} this week</span>`}><${Days} days=${o.days} /></${Card}>
    </div>
    <div class="mt"><${Tabs} value=${tab} onChange=${setTab} tabs=${[{ id: 'tasks', label: 'Tasks', icon: 'list-checks', count: open.length }, { id: 'projects', label: 'Projects', icon: 'folder', count: projects.filter((p) => !p.archived).length }, { id: 'time', label: 'Time log', icon: 'clock' }]} /></div>
    ${tab === 'tasks' && html`<div class="grid g3" ref=${list}><${Card} cls="span2"><${QuickTask} />
        ${groups.length ? groups.map(([n, list]) => html`<div class="section-t">${n}</div>${list.map((t) => html`<${TaskRow} key=${t.id} t=${t} onStart=${start} onEdit=${(x) => openModal(TaskEditor, { t: x, projects })} onDelete=${dropTask} />`)}`)
          : html`<${Empty} icon="circle-check" title="All clear">Type a task above. Dates like “friday” or “in 2 weeks” are understood.</${Empty}>`}</${Card}>
      <${Card} title="Done" sub="latest 50">${done.length ? done.map((t) => html`<${TaskRow} key=${t.id} t=${t} />`) : html`<p class="muted small">Finished tasks appear here.</p>`}</${Card}></div>`}
    ${tab === 'projects' && html`<${Table} rows=${projects} limit=${200} empty=${html`<${Card}><${Empty} icon="folder" title="No projects yet" action=${html`<${Btn} kind="primary" icon="plus" onClick=${newProject}>New project</${Btn}>`}>Track time per project. Give it an hourly rate to turn hours into invoices.</${Empty}></${Card}>`}
      cols=${[{ key: 'name', label: 'Project', render: (p) => html`<b>${p.name}</b>${p.archived ? html` <span class="pill">archived</span>` : ''}` }, { key: 'clientName', label: 'Client' },
        { key: 'rate', label: 'Rate', cls: 'num', sortVal: (p) => parseFloat(p.rate), render: (p) => (parseFloat(p.rate) ? amt(p.rate, p.currency) + '/h' : '—') }, { key: 'seconds', label: 'Total', cls: 'num', render: (p) => hm(p.seconds) },
        { key: 'unbilled', label: 'Unbilled', cls: 'num', sortVal: (p) => parseFloat(p.unbilled), render: (p) => (parseFloat(p.unbilled) ? html`<b>${amt(p.unbilled, p.currency)}</b> <span class="faint">${hm(p.unbilledSeconds)}</span>` : '—') }, { key: 'openTasks', label: 'Open tasks', cls: 'num' },
        { label: '', cls: 'acts', render: (p) => html`${parseFloat(p.unbilled) > 0 && html`<${Btn} size="sm" kind="primary" icon="receipt" onClick=${() => bill(p)}>Bill hours</${Btn}>`} <${Btn} size="sm" kind="ghost" icon="pencil" title="Edit" onClick=${() => openModal(ProjectEditor, { p })} />
          ${p.seconds === 0 && html`<${Btn} size="sm" kind="ghost" icon="trash-2" title="Delete" onClick=${() => remove('/api/work/projects/' + p.id, 'Delete this project?', p.name + ' has no recorded time. Its tasks are kept.')} />`}` }]} />
      ${unbilled && html`<p class="muted small mt-s">Not billed yet: <b>${unbilled}</b></p>`}`}
    ${tab === 'time' && html`<${Table} rows=${time.filter((e) => !e.running)} group=${(e) => fmtDate(e.day)} empty=${html`<${Card}><${Empty} icon="clock" title="No time in the last 60 days">Start the timer above or add time by hand.</${Empty}></${Card}>`}
      cols=${[{ label: 'Project', render: (e) => html`<b>${e.projectName}</b>` }, { label: 'What', render: (e) => e.note || html`<span class="faint">—</span>` }, { label: 'Time', cls: 'num', render: (e) => hm(e.seconds) },
        { label: 'Billing', render: (e) => (e.billed ? html`<a class="pill info" onClick=${() => ctx.nav('finance/invoices?open=' + e.invoiceId)}>${e.invoiceNumber}</a>` : e.billable ? html`<span class="pill warn">unbilled</span>` : html`<span class="pill">not billable</span>`) },
        { label: '', cls: 'acts', render: (e) => !e.billed && html`<${Btn} size="sm" kind="ghost" icon="pencil" title="Edit" onClick=${() => openModal(TimeEditor, { e, projects })} /><${Btn} size="sm" kind="ghost" icon="trash-2" title="Delete" onClick=${() => remove('/api/work/time/' + e.id, 'Delete this time?', `${hm(e.seconds)} on ${e.projectName}`)} />` }]} />`}
  </${Page}>`;
}

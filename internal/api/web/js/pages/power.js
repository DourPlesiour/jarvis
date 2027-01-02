// Power: shut down, restart, sleep and wake this computer, now or on a schedule.
import { html, useState, useKept, useEffect, Page, Card, Btn, Icon, Toggle, Seg, Modal, Loading, ErrorBox, Banner, Empty, get, post, put, del, openModal, confirmBox, toast, toastError } from '../core.js';

const ACTIONS = [
  { id: 'shutdown', label: 'Shut down', icon: 'power', ask: 'Windows closes your apps and turns the computer off. Save your work first.' },
  { id: 'restart', label: 'Restart', icon: 'rotate-ccw', ask: 'Windows closes your apps and starts again. Save your work first.' },
  { id: 'sleep', label: 'Sleep', icon: 'moon' }, { id: 'hibernate', label: 'Hibernate', icon: 'save' },
  { id: 'lock', label: 'Lock', icon: 'lock' }, { id: 'screenoff', label: 'Screen off', icon: 'monitor' },
  { id: 'signout', label: 'Sign out', icon: 'log-out', ask: 'Windows closes your apps and shows the sign-in screen. Save your work first.' },
  { id: 'bios', label: 'BIOS settings', icon: 'cpu', ask: 'The computer restarts and opens its BIOS settings. Save your work first. Windows asks for permission.' },
];
const PLAN = [{ id: 'shutdown', label: 'Shut down' }, { id: 'restart', label: 'Restart' }, { id: 'sleep', label: 'Sleep' }, { id: 'hibernate', label: 'Hibernate' }, { id: 'wake', label: 'Wake up' }, { id: 'lock', label: 'Lock' }, { id: 'screenoff', label: 'Screen off' }, { id: 'signout', label: 'Sign out' }];
const name = (a) => (PLAN.find((x) => x.id === a) || {}).label || a;
const icon = (a) => (a === 'wake' ? 'sun' : (ACTIONS.find((x) => x.id === a) || {}).icon || 'power');
const WEEK = [[1, 'Mon'], [2, 'Tue'], [3, 'Wed'], [4, 'Thu'], [5, 'Fri'], [6, 'Sat'], [0, 'Sun']];
const pad = (n) => String(n).padStart(2, '0');
const local = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
const clock = (t) => new Date(t).toLocaleString('en-GB', { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
const days = (l) => (l.length === 7 ? 'Every day' : l.length === 5 && !l.includes(0) && !l.includes(6) ? 'Monday to Friday' : WEEK.filter(([n]) => l.includes(n)).map(([, t]) => t).join(', '));

/** The countdown before a planned shutdown. It covers the page so it can't be missed. */
export function PowerOverlay() {
  const [p, setP] = useState(null);
  const load = () => get('/api/power/pending').then((r) => setP(r.pending)).catch(() => {});
  useEffect(() => { const t = setInterval(load, 1000); return () => clearInterval(t); }, []);
  if (!p) return null;
  const cancel = async () => { try { await post('/api/power/cancel'); toast('Cancelled', 'ok'); } catch (e) { toastError(e); } load(); };
  const later = async () => { try { await post('/api/power/snooze?minutes=30'); toast(`${p.label} moved 30 minutes later`, 'ok'); } catch (e) { toastError(e); } load(); };
  return html`<div class="break-o" role="alertdialog" aria-label=${p.label}><span>${p.label}</span><h1>Save your work</h1><p>${p.label} starts when this reaches zero.</p><b>${p.secondsLeft}</b><div class="row"><button autofocus onClick=${cancel}>Cancel</button><button onClick=${later}>30 minutes later</button></div></div>`;
}

function Edit({ x, can, close }) {
  const soon = new Date(Date.now() + 3600e3); soon.setMinutes(0);
  const [s, setS] = useState({ action: 'shutdown', repeat: 'weekly', time: '23:00', days: [0, 1, 2, 3, 4, 5, 6], force: false, enabled: true, ...x, at: local(x && x.at ? new Date(x.at) : soon) });
  const [busy, setBusy] = useState(false);
  const u = (n) => setS({ ...s, ...n });
  const save = async () => {
    setBusy(true);
    try { close(await post('/api/power/schedules', { ...s, enabled: true, at: s.repeat === 'once' && s.at ? new Date(s.at).toISOString() : '', days: s.days || [] })); } catch (e) { toastError(e); setBusy(false); }
  };
  const acts = PLAN.filter((a) => (a.id !== 'sleep' || can.sleep) && (a.id !== 'hibernate' || can.hibernate));
  const closes = ['shutdown', 'restart', 'signout'].includes(s.action);
  return html`<${Modal} title=${x && x.id ? 'Change schedule' : 'New schedule'} icon="calendar-clock" close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Save</${Btn}>`}><div class="col gap">
    <label class="fld">What happens</label><div class="chips">${acts.map((a) => html`<button class=${'chip-b' + (s.action === a.id ? ' on' : '')} onClick=${() => u({ action: a.id })}>${a.label}</button>`)}</div>
    <label class="fld">When</label><div><${Seg} value=${s.repeat} onChange=${(v) => u({ repeat: v })} options=${[{ id: 'weekly', label: 'Every week' }, { id: 'once', label: 'Once' }]} /></div>
    ${s.repeat === 'once' ? html`<input class="inp" type="datetime-local" aria-label="Day and time" value=${s.at} onChange=${(e) => u({ at: e.target.value })} />`
      : html`<input class="inp" type="time" aria-label="Time" value=${s.time} onChange=${(e) => u({ time: e.target.value })} /><div class="chips">${WEEK.map(([n, l]) => html`<button class=${'chip-b' + ((s.days || []).includes(n) ? ' on' : '')} aria-pressed=${(s.days || []).includes(n)} onClick=${() => u({ days: (s.days || []).includes(n) ? s.days.filter((d) => d !== n) : [...(s.days || []), n] })}>${l}</button>`)}</div>`}
    ${closes && html`<${Toggle} label="Close apps even if they have unsaved work" checked=${s.force} onChange=${(v) => u({ force: v })} /><p class="muted small">${s.force ? 'Unsaved work is lost.' : 'If an app has unsaved work, Windows waits for you and the computer may stay on.'}</p>`}
    ${s.action === 'wake' && html`<p class="muted small">This wakes the computer from sleep or hibernation. It can't switch on a computer that is fully shut down.</p>`}</div></${Modal}>`;
}

export function Power({ ctx }) {
  const [st, setSt] = useKept('power.st');
  const [err, setErr] = useState(null);
  const [timer, setTimer] = useState('shutdown');
  const load = () => get('/api/power').then((r) => { setSt(r); setErr(null); }).catch(setErr);
  useEffect(() => { load(); const t = setInterval(load, 5000); return () => clearInterval(t); }, []);
  if (!st) return err ? html`<${ErrorBox} err=${err} retry=${load} />` : html`<${Loading} />`;
  const now = async (a) => {
    if (a.ask && !(await confirmBox({ title: a.label + (a.id === 'bios' ? '?' : ' now?'), body: a.ask, confirmText: a.id === 'bios' ? 'Restart' : a.label }))) return;
    try { await post('/api/power/now', { action: a.id }); } catch (e) { toastError(e); }
  };
  const edit = async (x) => { const r = await openModal(Edit, { x, can: st.can }); if (r) { setSt(r); toast('Saved', 'ok', 2500); } };
  const on = async (x, v) => { try { setSt(await post('/api/power/schedules', { ...x, enabled: v })); } catch (e) { toastError(e); if (v && x.repeat === 'once') edit(x); } };
  const remove = async (x) => { try { setSt(await del('/api/power/schedules/' + x.id)); toast('Deleted', 'ok', 2500); } catch (e) { toastError(e); } };
  const after = async (m) => { try { setSt(await post('/api/power/schedules', { action: timer, repeat: 'once', at: new Date(Date.now() + m * 60e3).toISOString(), enabled: true })); toast(`${name(timer)} in ${m < 60 ? m + ' minutes' : m / 60 + (m === 60 ? ' hour' : ' hours')}`, 'ok'); } catch (e) { toastError(e); } };
  const setting = async (k, v) => { try { const s = await get('/api/settings'); await put('/api/settings', { ...s, [k]: v }); await load(); ctx.reloadBoot(); } catch (e) { toastError(e); } };
  const has = (a) => (a !== 'sleep' || st.can.sleep) && (a !== 'hibernate' || st.can.hibernate) && (a !== 'bios' || st.can.uefi);
  const wakes = st.schedules.some((x) => x.enabled && x.action === 'wake');
  const note = { missed: 'Skipped last time: the computer or Jarvis was off', cancelled: 'Cancelled last time' };
  return html`<${Page} title="Power" sub="Turn this computer off, restart it or wake it, now or on a schedule." actions=${html`<${Btn} kind="primary" icon="plus" onClick=${() => edit()}>New schedule</${Btn}>`}>
    ${wakes && (st.can.wakeTimers === 'off' || st.can.wakeTimers === 'important') && html`<${Banner} kind="warn" title="Windows blocks planned wake-ups" actions=${html`<${Btn} onClick=${() => post('/api/power/allow-wake').then(setSt).catch(toastError)}>Allow</${Btn}>`}>Your power plan has wake timers turned off.</${Banner}>`}
    ${wakes && st.wakeError && html`<${Banner} kind="warn" title="Wake-up isn't possible">${st.wakeError}</${Banner}>`}
    <${Card} title="Now"><div class="pw">${ACTIONS.filter((a) => has(a.id)).map((a) => html`<button type="button" onClick=${() => now(a)}><span class="ico"><${Icon} n=${a.icon} /></span>${a.label}</button>`)}</div></${Card}>
    <div class="grid g3 mt">
      <${Card} cls="span2" title="Schedules">${st.schedules.length ? st.schedules.map((x) => html`<div class="set" key=${x.id}><span class="ico"><${Icon} n=${icon(x.action)} /></span><div class="grow"><b>${name(x.action)} ${x.repeat === 'once' ? '· ' + clock(x.at) : 'at ' + x.time}</b><span class="muted small">${x.repeat === 'once' ? (x.enabled ? 'Once' : { done: 'Done', missed: 'Skipped: the computer or Jarvis was off', cancelled: 'Cancelled' }[x.result] || 'Off') : days(x.days || [])}${x.repeat === 'weekly' && x.enabled && x.next ? ` · next ${clock(x.next)}` : ''}${x.repeat === 'weekly' && note[x.result] ? ` · ${note[x.result]}` : ''}</span></div>
          <${Btn} size="sm" kind="ghost" icon="pencil" title="Change" onClick=${() => edit(x)} /><${Btn} size="sm" kind="ghost" icon="trash-2" title="Delete" onClick=${() => remove(x)} /><${Toggle} checked=${x.enabled} onChange=${(v) => on(x, v)} /></div>`)
        : html`<${Empty} icon="calendar-clock" title="Nothing planned" action=${html`<${Btn} icon="plus" onClick=${() => edit()}>New schedule</${Btn}>`}>For example, shut down every night at 23:00.</${Empty}>`}</${Card}>
      <div class="col gap"><${Card} title="Timer"><div class="col gap"><select class="inp w100" aria-label="What happens" value=${timer} onChange=${(e) => setTimer(e.target.value)}>${PLAN.filter((a) => a.id !== 'wake' && has(a.id)).map((a) => html`<option value=${a.id}>${a.label}</option>`)}</select>
          <div class="chips">${[15, 30, 60, 120, 180].map((m) => html`<button class="chip-b" onClick=${() => after(m)}>in ${m < 60 ? m + ' min' : m / 60 + ' h'}</button>`)}</div></div></${Card}>
        <${Card} title="Good to know"><div class="col gap">
          <${Toggle} label="Start Jarvis with Windows" checked=${st.startWithWindows} onChange=${(v) => setting('startWithWindows', v)} />
          <${Toggle} label="Keep running when I close the window" checked=${st.closeToTray} onChange=${(v) => setting('closeToTray', v)} />
          <p class="muted small">Schedules work while Jarvis is running. You get a one-minute countdown that you can cancel, and a missed time is skipped.</p>
          <p class="muted small">To switch on from a full shutdown, set a time in the BIOS. It is often called “Resume by Alarm” or “RTC Wake”.</p></div></${Card}></div>
    </div></${Page}>`;
}

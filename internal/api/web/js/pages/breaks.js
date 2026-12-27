// Eye breaks and small reminders.
import { html, isMac, useState, useEffect, useRef, Page, Card, Btn, Icon, Toggle, Seg, Loading, Banner, get, post, put, toastError } from '../core.js';
import { Columns, Legend } from '../charts.js';

const mmss = (s) => `${Math.floor(s / 60)}:${String(Math.floor(s) % 60).padStart(2, '0')}`;
const secs = (s) => (s < 60 ? `${s} seconds` : s % 60 ? mmss(s) + ' minutes' : s === 60 ? '1 minute' : `${s / 60} minutes`);

/** The break inside the page, used only when Jarvis runs without its own window. */
export function BreakOverlay() {
  const [b, setB] = useState(null);
  useEffect(() => { const t = setInterval(() => get('/api/breaks').then(setB).catch(() => {}), 1000); return () => clearInterval(t); }, []);
  if (!b || b.native || !b.active) return null;
  return html`<div class="break-o" role="alertdialog" aria-label="Eye break"><span>Eye break</span><h1>Look at something far away</h1><p>About 6 metres or more. Blink slowly.</p><b>${b.secondsLeft}</b>
    ${b.active.canSkip && html`<button onClick=${() => post('/api/breaks/skip').then(setB)}>Skip</button>`}</div>`;
}

export function Breaks() {
  const [st, setSt] = useState(null);
  const [b, setB] = useState(null);
  const tm = useRef(0);
  const load = () => get('/api/breaks').then(setSt).catch(() => {});
  useEffect(() => { load(); get('/api/settings').then((s) => setB(s.breaks)).catch(toastError); const t = setInterval(load, 1000); return () => clearInterval(t); }, []);
  if (!st || !b) return html`<${Loading} />`;
  // saved as you change it; always written over the newest settings
  const u = (k, v) => {
    const n = { ...b, [k]: v }; setB(n); clearTimeout(tm.current);
    tm.current = setTimeout(async () => { try { const s = await get('/api/settings'); const r = await put('/api/settings', { ...s, breaks: n }); setB(r.breaks); load(); } catch (e) { toastError(e); } }, 500);
  };
  const act = (a, body) => post('/api/breaks/' + a, body).then(setSt).catch(toastError);
  const c = 2 * Math.PI * 44, frac = st.enabled ? 1 - st.nextIn / (st.everyMin * 60) : 0;
  const paused = st.pausedUntil && new Date(st.pausedUntil).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
  const series = [{ key: 'taken', name: 'Taken', color: 'var(--c1)' }, { key: 'skipped', name: 'Skipped', color: 'var(--c2)' }];
  const pick = (k, opts, unit) => html`<div class="chips">${opts.map((v) => html`<button class=${'chip-b' + (b[k] === v ? ' on' : '')} onClick=${() => u(k, v)}>${unit(v)}</button>`)}
    <input class="inp num" type="number" title="Your own value" value=${b[k]} onChange=${(e) => u(k, Number(e.target.value) || opts[0])} /></div>`;
  const every = (k, icon, title, sub) => html`<div class="set"><span class="ico"><${Icon} n=${icon} /></span><div class="grow"><b>${title}</b><span class="muted small">${sub}</span></div>
    <select class="inp" value=${b[k]} aria-label=${title} onChange=${(e) => u(k, Number(e.target.value))}>${[...new Set([0, 30, 45, 60, 90, 120, b[k]])].sort((x, y) => x - y).map((m) => html`<option value=${m}>${m ? `Every ${m} min` : 'Off'}</option>`)}</select></div>`;
  return html`<${Page} title="Breaks" sub="Every 20 minutes, look at something 6 metres away. Your eyes relax and stay comfortable." actions=${html`
      ${paused ? html`<${Btn} icon="play" onClick=${() => act('resume')}>Resume</${Btn}>` : html`<${Btn} icon="pause" onClick=${() => act('pause', { minutes: 60 })}>Pause for 1 hour</${Btn}>`}
      <${Btn} kind="primary" icon="eye" onClick=${() => act('now')}>Take a break now</${Btn}>`}>
    ${st.waiting && html`<${Banner} kind="info" title="Your break is waiting">It starts when you are free: ${st.waiting}.</${Banner}>`}
    <div class="grid g3">
      <${Card} title="Next break"><div class="ring big" style="--rc:var(--accent)"><svg viewBox="0 0 100 100"><circle class="t" cx="50" cy="50" r="44" /><circle class="v" cx="50" cy="50" r="44" stroke-dasharray=${c} stroke-dashoffset=${c * (1 - Math.max(0.005, frac))} /></svg>
          <div class="n"><b>${!st.enabled ? 'Off' : paused ? 'Paused' : mmss(st.nextIn)}</b><span>${!st.enabled ? 'Turn it on' : paused ? 'until ' + paused : 'of screen time left'}</span></div></div>
        <p class="center muted small">Stepping away for 2 minutes counts as a break, so the timer starts again.</p></${Card}>
      <${Card} cls="span2" title="Eye break" right=${html`<${Toggle} checked=${b.enabled} onChange=${(v) => u('enabled', v)} />`}><div class="col gap">
        <label class="fld">Every (minutes)</label>${pick('everyMin', [20, 30, 45, 60], (v) => v)}
        <label class="fld">For (seconds)</label>${pick('seconds', [20, 30, 60, 120], (v) => (v < 60 ? v + ' sec' : v / 60 + ' min'))}
        <label class="fld">What happens</label><${Seg} value=${b.style} onChange=${(v) => u('style', v)} options=${[{ id: 'screen', label: isMac ? 'Show in Jarvis' : 'Cover the screen' }, { id: 'lock', label: isMac ? 'Display off' : 'Lock Windows' }, { id: 'notify', label: 'Only remind me' }]} />
        <p class="muted small">${b.style === 'lock' ? (isMac ? 'The display turns off. Move the mouse to turn it on again; you may have to sign in.' : 'Windows locks like Win + L. It can’t unlock itself, so you sign in again each time.') : b.style === 'notify' ? 'A message and a sound. The screen stays as it is.' : isMac ? 'You get a message, and the Jarvis window shows the break.' : `Every monitor is covered for ${secs(b.seconds)}, then your screen comes back by itself.`}</p>
        <${Toggle} label="Let me skip a break with Esc" checked=${b.allowSkip} disabled=${b.style !== 'screen'} onChange=${(v) => u('allowSkip', v)} />
        <${Toggle} label=${isMac ? 'Wait during calls and films' : 'Wait while the camera or microphone is in use'} checked=${b.pauseInCalls} onChange=${(v) => u('pauseInCalls', v)} />
        <p class="faint small">Full-screen games, films and presentations are never interrupted.</p></div></${Card}>
    </div>
    <div class="grid g3 mt">
      <${Card} title="Other reminders">
        ${every('waterMin', 'droplet', 'Drink water', 'A gentle message')}
        ${every('stretchMin', 'activity', 'Stand and stretch', 'Back, neck and shoulders')}
        <div class="set"><span class="ico"><${Icon} n="moon" /></span><div class="grow"><b>Wind down</b><span class="muted small">Once each night</span></div><input class="inp" type="time" aria-label="Wind down at" value=${b.windDown} onChange=${(e) => u('windDown', e.target.value)} />${b.windDown && html`<${Btn} size="sm" kind="ghost" icon="x" title="Turn off" onClick=${() => u('windDown', '')} />`}</div>
      </${Card}>
      <${Card} cls="span2" title="This week" sub=${`${st.takenToday} today${st.skippedToday ? `, ${st.skippedToday} skipped` : ''}`} right=${html`<${Legend} series=${series} />`}>
        <${Columns} height=${170} label="Eye breaks per day" series=${series} format=${(v) => v} tick=${(v) => (Number.isInteger(v) ? v : '')} data=${st.week.map((d) => { const t = new Date(d.day + 'T00:00:00'); return { ...d, label: t.toLocaleDateString('en-GB', { weekday: 'short' }), title: t.toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'long' }) }; })} />
      </${Card}>
    </div></${Page}>`;
}

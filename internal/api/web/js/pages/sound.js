// Sound: every speaker, headphone and microphone, the app mixer, bass and equalizer.
import { html, useState, useKept, useEffect, useRef, Page, Card, Btn, Icon, Toggle, Menu, Loading, ErrorBox, Banner, Empty, get, post, put, openPath, toast, toastError } from '../core.js';

const ICON = { headphones: 'headphones', headset: 'headphones', display: 'monitor', microphone: 'mic', line: 'mic' };
const short = (d) => d.name.replace(/\s*\(.*\)$/, '') || d.name;
const where = (d) => (d.name.match(/\((.*)\)$/) || [])[1] || d.adapter;
const db = (v) => (v > 0 ? '+' : '') + Number(v).toFixed(1).replace('.0', '') + ' dB';

/** A slider that follows your finger and sends at most one value at a time. */
export function Slide({ value, min = 0, max = 100, step = 1, onSet, label, show = (v) => v, disabled, cls = '' }) {
  const [v, setV] = useState(value);
  const s = useRef({ held: false, busy: false, want: null });
  useEffect(() => { if (!s.current.held && !s.current.busy) setV(value); }, [value]);
  const send = async () => {
    const c = s.current;
    if (c.busy) return;
    c.busy = true;
    while (c.want !== null) { const x = c.want; c.want = null; try { await onSet(x); } catch (e) { toastError(e); } }
    c.busy = false;
  };
  const rest = () => { s.current.held = false; };
  return html`<span class=${'slide ' + cls}><input type="range" min=${min} max=${max} step=${step} value=${v} disabled=${disabled} aria-label=${label} aria-valuetext=${show(v)}
    onInput=${(e) => { const x = Number(e.target.value); s.current.held = true; s.current.want = x; setV(x); send(); }} onChange=${rest} onPointerUp=${rest} onBlur=${rest} /><output>${show(v)}</output></span>`;
}

function Device({ d, on, pick, act }) {
  const live = d.state === 'active';
  const items = [
    live && !(d.default && d.defaultCalls) && { icon: 'check', label: d.output ? 'Play everything here' : 'Use this microphone', do: () => act('default', { id: d.id }, `${short(d)} is now in use`) },
    d.bluetooth && { icon: 'bluetooth', label: live ? 'Disconnect' : 'Connect', do: () => act('connect', { id: d.id, on: !live }, live ? 'Disconnected' : 'Connecting…') },
    d.state === 'disabled' ? { icon: 'power', label: 'Turn on', do: () => act('enabled', { id: d.id, on: true }, 'Turned on') }
      : { icon: 'power', label: 'Turn off', do: () => act('enabled', { id: d.id, on: false }, 'Turned off. Turn it on again from the same menu.') },
  ].filter(Boolean);
  return html`<div class=${'dev' + (on ? ' on' : '') + (live ? '' : ' off')}>
    <button type="button" class="dev-n" onClick=${pick} disabled=${!pick || !live} aria-pressed=${pick ? on : undefined} title=${pick && live ? 'Show bass and equalizer' : undefined}><span class="ico"><${Icon} n=${ICON[d.form] || (d.output ? 'speaker' : 'mic')} /></span><span><b>${short(d)}</b><small>${where(d)}</small></span></button>
    ${live ? html`<${Btn} kind="ghost" icon=${d.muted ? 'volume-x' : d.output ? 'volume-2' : 'mic'} title=${d.muted ? 'Unmute' : 'Mute'} onClick=${() => act('mute', { id: d.id, on: !d.muted })} />
      <${Slide} value=${d.volume} label=${'Volume of ' + d.name} show=${(v) => (d.muted ? 'Muted' : v + '%')} onSet=${(v) => act('volume', { id: d.id, value: v })} />` : html`<span class="grow muted small">${d.state === 'disabled' ? 'Turned off' : d.bluetooth ? 'Not connected' : 'Nothing plugged in'}</span>`}
    <span class="dev-p">${d.default ? html`<span class="pill ok">In use</span>` : d.defaultCalls && html`<span class="pill info">Calls</span>`}</span>
    <${Menu} icon="ellipsis-vertical" kind="ghost icon" title=${'More for ' + d.name} items=${items} /></div>`;
}

function Curve({ points }) {
  const W = 600, H = 120, y = (v) => H / 2 - (Math.max(-15, Math.min(15, v)) / 15) * (H / 2 - 4);
  const line = points.map((v, i) => `${i ? 'L' : 'M'}${((i / (points.length - 1)) * W).toFixed(1)} ${y(v).toFixed(1)}`).join('');
  return html`<svg class="eq-c" viewBox=${`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label="How the sound changes from low to high notes">
    ${[-10, 0, 10].map((g) => html`<line class="gl" x1="0" x2=${W} y1=${y(g)} y2=${y(g)} />`)}<path class="area" d=${`${line}L${W} ${H / 2}L0 ${H / 2}Z`} /><path class="exp" d=${line} /></svg>`;
}

const FLAT = { on: false, preset: 'flat', bass: 0, treble: 0, bands: Array(10).fill(0) };

function Equalizer({ d, data, reload }) {
  const saved = data.equalizer[d.guid] || {};
  const [p, setP] = useState({ ...FLAT, ...saved });
  const [curve, setCurve] = useState(saved.curve || []);
  const t = useRef(0);
  useEffect(() => () => clearTimeout(t.current), []);
  const set = (n) => {
    const x = { ...p, on: true, ...n }; setP(x); clearTimeout(t.current);
    t.current = setTimeout(async () => {
      try { const r = await put('/api/audio/equalizer', { guid: d.guid, profile: { on: x.on, preset: x.preset, bass: x.bass, treble: x.treble, bands: x.bands } }); setCurve(r.curve); reload(); } catch (e) { toastError(e); }
    }, 120);
  };
  const ready = data.engine && saved.attached;
  const hz = (f) => (f >= 1000 ? f / 1000 + 'k' : f);
  return html`<${Card} cls="span2" title="Bass and equalizer" sub=${short(d)} right=${html`<${Toggle} checked=${p.on} onChange=${(v) => set({ on: v })} />`}>
    ${!data.engine ? html`<${Banner} kind="info" icon="info" title="One free program is needed to hear this" actions=${html`<${Btn} icon="external-link" onClick=${() => openPath('https://sourceforge.net/projects/equalizerapo/')}>Get Equalizer APO</${Btn}>`}>Windows has no equalizer of its own. Your settings are saved and start working once Equalizer APO is installed.</${Banner}>`
      : !ready && html`<${Banner} kind="info" title=${`Equalizer APO is off for ${short(d)}`} actions=${html`<${Btn} icon="external-link" onClick=${() => post('/api/audio/equalizer/setup').catch(toastError)}>Choose devices</${Btn}>`}>Tick this device in its list, then restart the computer.</${Banner}>`}
    <div class=${'col gap' + (p.on ? '' : ' eq-off')}>
      <div class="chips">${data.presets.map((x) => html`<button class=${'chip-b' + (p.preset === x.id ? ' on' : '')} onClick=${() => set({ preset: x.id, bands: x.bands, ...(x.id === 'flat' ? { bass: 0, treble: 0 } : {}) })}>${x.label}</button>`)}</div>
      <div class="eq-2"><label>Bass<${Slide} min=${-12} max=${12} step=${0.5} value=${p.bass} label="Bass" show=${db} onSet=${async (v) => set({ bass: v })} /></label>
        <label>Treble<${Slide} min=${-12} max=${12} step=${0.5} value=${p.treble} label="Treble" show=${db} onSet=${async (v) => set({ treble: v })} /></label></div>
      ${curve.length > 1 && html`<${Curve} points=${p.on ? curve : curve.map(() => 0)} />`}
      <div class="eq">${data.freqs.map((f, i) => html`<div><${Slide} cls="v" min=${-12} max=${12} step=${0.5} value=${p.bands[i]} label=${f + ' Hz'} show=${(v) => (v > 0 ? '+' : '') + v} onSet=${async (v) => set({ preset: '', bands: p.bands.map((b, k) => (k === i ? v : b)) })} /><small>${hz(f)}</small></div>`)}</div>
      <p class="faint small">Low notes are on the left, high notes on the right. Jarvis lowers the overall level a little when you boost, so nothing distorts.</p></div></${Card}>`;
}

export function Sound() {
  const [data, setData] = useKept('sound.data');
  const [err, setErr] = useState(null);
  const [sel, setSel] = useState('');
  const quiet = useRef(0); // after a change, old answers must not move the sliders back
  const load = () => { const at = Date.now(); return get('/api/audio').then((r) => { if (quiet.current < at) { setData(r); setErr(null); } }).catch(setErr); };
  useEffect(() => { load(); const t = setInterval(() => { if (Date.now() - quiet.current > 1500 && !document.hidden) load(); }, 3000); return () => clearInterval(t); }, []);
  if (!data) return err ? html`<${ErrorBox} err=${err} retry=${load} />` : html`<${Loading} />`;
  const act = async (what, body, done) => {
    quiet.current = Date.now();
    try { setData(await post('/api/audio/' + what, body)); if (done) toast(done, 'ok', 3000); } catch (e) { toastError(e); load(); } finally { quiet.current = Date.now(); }
  };
  const rank = { active: 0, unplugged: 1, disabled: 2 };
  const sort = (out) => data.devices.filter((d) => d.output === out).sort((a, b) => rank[a.state] - rank[b.state] || b.default - a.default || a.name.localeCompare(b.name));
  const outs = sort(true), mics = sort(false), live = outs.filter((d) => d.state === 'active');
  const cur = live.find((d) => d.id === sel) || live.find((d) => d.default) || live[0];
  return html`<${Page} title="Sound" sub="Volume, bass and equalizer for every speaker and headphone.">
    <${Card} title="Speakers and headphones">${outs.length ? outs.map((d) => html`<${Device} key=${d.id} d=${d} act=${act} on=${cur && cur.id === d.id} pick=${() => setSel(d.id)} />`) : html`<${Empty} icon="speaker" title="No speakers found">Plug in speakers or headphones and they appear here.</${Empty}>`}</${Card}>
    <div class="grid g3 mt">
      ${cur && html`<${Equalizer} key=${cur.id} d=${cur} data=${data} reload=${() => { quiet.current = 0; load(); }} />`}
      <div class="col gap"><${Card} title="Apps">${data.apps.length ? data.apps.map((a) => html`<div class="dev app" key=${a.key}><span class="grow ellip"><b>${a.name}</b>${a.active && html`<small>Playing</small>`}</span>
            <${Btn} kind="ghost" icon=${a.muted ? 'volume-x' : 'volume-2'} title=${(a.muted ? 'Unmute ' : 'Mute ') + a.name} onClick=${() => act('app/mute', { key: a.key, on: !a.muted })} />
            <${Slide} value=${a.volume} label=${'Volume of ' + a.name} show=${(v) => (a.muted ? 'Muted' : v + '%')} onSet=${(v) => act('app/volume', { key: a.key, value: v })} /></div>`) : html`<p class="muted small">Apps appear here when they play sound.</p>`}</${Card}>
        ${cur && cur.channels === 2 && html`<${Card} title="Left and right" sub=${short(cur)}><${Slide} min=${-100} max=${100} step=${5} value=${cur.balance} label="Balance" show=${(v) => (v === 0 ? 'Centre' : v < 0 ? `${-v}% left` : `${v}% right`)} onSet=${(v) => act('balance', { id: cur.id, value: v })} /></${Card}>`}</div>
    </div>
    <${Card} cls="mt" title="Microphones">${mics.length ? mics.map((d) => html`<${Device} key=${d.id} d=${d} act=${act} />`) : html`<p class="muted small">No microphone found.</p>`}</${Card}></${Page}>`;
}

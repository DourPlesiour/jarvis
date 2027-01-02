// Devices: Bluetooth, USB and everything else connected to the computer.
import { html, useState, useKept, useEffect, Page, Card, Btn, Icon, Toggle, Loading, ErrorBox, get, post, openPath, confirmBox, toast, toastError } from '../core.js';
import { Slide } from './sound.js';

const GROUPS = { usb: ['USB', 'usb'], camera: ['Cameras', 'video'], sound: ['Sound', 'volume-2'], input: ['Keyboard and mouse', 'keyboard'], network: ['Network', 'globe'], bluetooth: ['Bluetooth adapter', 'bluetooth'],
  storage: ['Disks', 'hard-drive'], screen: ['Screen and graphics', 'monitor'], printer: ['Printers', 'printer'], board: ['Motherboard', 'cpu'] };
const RADIO = { bluetooth: ['Bluetooth', 'bluetooth'], wifi: ['Wi-Fi', 'wifi'], mobile: ['Mobile data', 'smartphone'] };
const gb = (mb) => (mb >= 1024 ? mb / 1024 + ' GB' : mb + ' MB');

export function Devices() {
  const [data, setData] = useKept('devices.data');
  const [err, setErr] = useState(null);
  const [screens, setScreens] = useKept('devices.screens');
  const [board, setBoard] = useKept('devices.board');
  const [busy, setBusy] = useState('');
  const load = () => get('/api/devices').then((r) => { setData(r); setErr(null); }).catch(setErr);
  useEffect(() => {
    load(); get('/api/devices/screens').then(setScreens).catch(() => setScreens([])); get('/api/board').then(setBoard).catch(() => {});
    const t = setInterval(() => { if (!document.hidden) load(); }, 5000); // things you plug in show up by themselves
    return () => clearInterval(t);
  }, []);
  if (!data) return err ? html`<${ErrorBox} err=${err} retry=${load} />` : html`<${Loading} />`;
  const act = async (what, body, key, done) => {
    setBusy(key);
    try { setData(await post('/api/devices/' + what, body)); if (done) toast(done, 'ok', 3500); } catch (e) { toastError(e); load(); } finally { setBusy(''); }
  };
  const toggle = async (d, on) => {
    if (!on && !(await confirmBox({ title: `Turn off ${d.name}?`, body: 'It stops working until you turn it on again here. Windows asks for permission.', confirmText: 'Turn off' }))) return;
    act('toggle', { id: d.id, on }, d.id, on ? `${d.name} is on` : `${d.name} is off`);
  };
  const wireless = async (r, on) => {
    if (!on && !(await confirmBox({ title: `Turn off ${RADIO[r.kind][0]}?`, body: r.kind === 'bluetooth' ? 'Bluetooth headphones, mice and keyboards disconnect.' : 'You lose this internet connection until you turn it on again.', confirmText: 'Turn off' }))) return;
    act('radio', { kind: r.kind, on }, r.kind);
  };
  const unpair = async (b) => { if (await confirmBox({ title: `Remove ${b.name}?`, body: 'To use it again you have to pair it again.', confirmText: 'Remove' })) act('unpair', { id: b.address }, b.address, 'Removed'); };
  const groups = Object.keys(GROUPS).map((g) => [g, data.devices.filter((d) => d.group === g)]).filter(([, l]) => l.length);
  const row = (d) => html`<div class="set" key=${d.id}><div class="grow"><b class="ellip">${d.name}</b><span class="muted small">${d.status === 'problem' ? `Windows reports a problem (code ${d.problem})` : d.status === 'off' ? 'Turned off' : d.why || d.maker}</span></div>
    ${d.ejectId && html`<${Btn} size="sm" busy=${busy === d.id} onClick=${() => act('eject', { id: d.id }, d.id, 'You can unplug it now')}>Eject</${Btn}>`}
    ${d.canToggle && d.status !== 'off' && html`<${Btn} size="sm" kind="ghost" icon="refresh-cw" title=${'Restart ' + d.name} disabled=${!!busy} onClick=${() => act('restart', { id: d.id }, d.id, 'Restarted')} />`}
    ${d.canToggle && html`<${Toggle} checked=${d.status !== 'off'} disabled=${!!busy} onChange=${(v) => toggle(d, v)} />`}</div>`;
  const used = board && board.memory.filter((m) => m.mb), free = board && board.slots.filter((s) => !s.used);
  return html`<${Page} title="Devices" sub="Everything connected to this computer." actions=${html`<${Btn} icon="external-link" onClick=${() => openPath('ms-settings:bluetooth')}>Pair a new device</${Btn}>`}>
    <div class="grid g3">
      <${Card} title="Wireless">${data.radios.length ? data.radios.map((r) => html`<div class="set"><span class="ico"><${Icon} n=${RADIO[r.kind][1]} /></span><div class="grow"><b>${RADIO[r.kind][0]}</b><span class="muted small">${{ on: 'On', off: 'Off', disabled: 'Turned off by a switch or Windows' }[r.state] || 'Unknown'}</span></div><${Toggle} checked=${r.state === 'on'} disabled=${!!busy || r.state === 'disabled'} onChange=${(v) => wireless(r, v)} /></div>`) : html`<p class="muted small">This computer has no Bluetooth or Wi-Fi switch.</p>`}
        ${data.bluetooth.map((b) => html`<div class="set"><div class="grow"><b>${b.name || 'Unnamed device'}</b><span class="muted small">${b.connected ? 'Connected' : 'Paired, not connected'}</span></div><${Btn} size="sm" kind="ghost" icon="x" title=${'Remove ' + b.name} onClick=${() => unpair(b)} /></div>`)}</${Card}>
      <${Card} title="Brightness">${!screens ? html`<p class="muted small">Asking your monitors…</p>` : screens.some((s) => s.supported) ? screens.filter((s) => s.supported).map((s) => html`<label class="fld">${s.name || `Monitor ${s.index + 1}`}<${Slide} value=${s.brightness} label="Brightness" show=${(v) => v + '%'} onSet=${(v) => post('/api/devices/brightness', { index: s.index, value: v })} /></label>`) : html`<p class="muted small">Your monitor doesn't let Windows change its brightness. Use its own buttons, or turn on DDC/CI in its menu.</p>`}</${Card}>
      <${Card} title="Motherboard">${!board ? html`<p class="muted small">Reading…</p>` : html`<dl class="kv"><dt>Board</dt><dd>${board.model || '—'}</dd><dt>Made by</dt><dd>${board.maker || '—'}</dd><dt>BIOS</dt><dd>${board.bios || '—'}${board.biosDate && html`<br /><span class="faint small">${board.biosDate}</span>`}</dd><dt>Processor</dt><dd>${board.cpu || '—'}</dd>
        <dt>Memory</dt><dd>${used.length ? html`${gb(used.reduce((a, m) => a + m.mb, 0))}<br /><span class="faint small">${used.length} of ${board.memory.length} slots used${used[0].speed ? `, ${used[0].speed} MT/s` : ''}</span>` : '—'}</dd>${board.slots.length > 0 && html`<dt>Free slots</dt><dd>${free.length ? free.map((s) => s.name).join(', ') : 'None'}</dd>`}</dl>`}</${Card}>
    </div>
    <div class="cols2 mt">${groups.map(([g, l]) => html`<${Card} key=${g} title=${GROUPS[g][0]} sub=${String(l.length)}>${l.map(row)}</${Card}>`)}</div></${Page}>`;
}

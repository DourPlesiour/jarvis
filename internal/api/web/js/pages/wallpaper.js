// Wallpaper: Windows pictures, your own, and Wallpaper Engine.
import { html, useState, useEffect, Page, Card, Btn, Icon, Seg, Menu, Loading, ErrorBox, Banner, get, post, dl, pickFiles, toast, toastError } from '../core.js';

const KIND = { scene: 'Scene', video: 'Video', web: 'Web', application: 'App' };
const pic = (id) => dl('/api/wallpaper/preview?id=' + encodeURIComponent(id));

export function Wallpaper() {
  const [st, setSt] = useState(null);
  const [items, setItems] = useState([]);
  const [err, setErr] = useState(null);
  const [q, setQ] = useState('');
  const [mon, setMon] = useState(-1);
  const [busy, setBusy] = useState('');
  const load = () => get('/api/wallpaper').then((r) => { setSt(r); setErr(null); }).catch(setErr);
  useEffect(() => { load(); get('/api/wallpaper/items').then(setItems).catch(toastError); }, []);
  if (!st) return err ? html`<${ErrorBox} err=${err} retry=${load} />` : html`<${Loading} />`;
  const act = async (what, body, key, done) => {
    setBusy(key);
    try { setSt(await post('/api/wallpaper/' + what, body)); if (done) toast(done, 'ok', 3000); setTimeout(load, 1500); setTimeout(load, 5000); } catch (e) { toastError(e); } finally { setBusy(''); }
  };
  const own = async () => { const [path] = await pickFiles('Choose a picture', false, [['Pictures', '*.jpg;*.jpeg;*.png;*.bmp;*.webp;*.gif;*.tif;*.tiff;*.heic']]); if (path) act('picture', { path }, 'own', 'Wallpaper changed'); };
  const cmd = (command, done) => act('command', { command }, command, done);
  const tile = (x) => html`<button type="button" key=${x.id} class=${'wp' + (st.now.some((n) => n.id === x.id) ? ' on' : '')} disabled=${!!busy || (x.engine && !st.running)} title=${x.title} onClick=${() => act('use', { id: x.id, monitor: mon }, x.id, 'Wallpaper changed')}>
    <img src=${pic(x.id)} alt="" loading="lazy" />${busy === x.id && html`<${Icon} n="refresh-cw" cls="spin" />`}${x.engine && html`<span class="ellip">${x.title}</span><small>${KIND[x.kind] || x.kind}</small>`}</button>`;
  const engine = items.filter((x) => x.engine && x.title.toLowerCase().includes(q.trim().toLowerCase())), windows = items.filter((x) => !x.engine);
  return html`<${Page} title="Wallpaper" sub="Change what is on your desktop, and put it back whenever you like." actions=${html`
      ${st.canReset && html`<${Btn} icon="undo-2" busy=${busy === 'reset'} onClick=${() => act('reset', {}, 'reset', 'Your old wallpaper is back')}>Put back my old wallpaper</${Btn}>`}
      <${Btn} kind="primary" icon="image" busy=${busy === 'own'} onClick=${own}>Choose a picture</${Btn}>`}>
    ${st.installed && !st.running && html`<${Banner} kind="info" title="Wallpaper Engine isn't running" actions=${html`<${Btn} onClick=${async () => { await cmd('start'); setTimeout(load, 4000); }}>Start it</${Btn}>`}>Start it to use your animated wallpapers.</${Banner}>`}
    ${st.running && html`<${Card} title="On your desktop now" right=${html`<${Btn} size="sm" icon="pause" onClick=${() => cmd('pause', 'Paused')}>Pause</${Btn}><${Btn} size="sm" icon="play" onClick=${() => cmd('play', 'Playing')}>Play</${Btn}>
        <${Menu} label="More" items=${[{ icon: 'volume-x', label: 'Mute', do: () => cmd('mute', 'Muted') }, { icon: 'volume-2', label: 'Unmute', do: () => cmd('unmute', 'Sound is on') }, { icon: 'arrow-right', label: 'Next in playlist', do: () => cmd('nextWallpaper') }, { icon: 'eye', label: 'Show desktop icons', do: () => cmd('showIcons') }, { icon: 'ban', label: 'Hide desktop icons', do: () => cmd('hideIcons') }]} />`}>
      <div class="wp-now">${st.now.length ? st.now.map((n) => html`<div>${n.id ? html`<img src=${pic(n.id)} alt="" />` : html`<span class="ico"><${Icon} n="image" /></span>`}<div><b>${n.title}</b><small class="muted">Monitor ${n.monitor + 1}</small></div></div>`) : html`<p class="muted small">Windows shows your picture. No Wallpaper Engine wallpaper is open.</p>`}</div></${Card}>`}
    ${st.installed && html`<${Card} cls="mt" title="Wallpaper Engine" sub=${String(engine.length)} right=${html`<input class="inp" type="search" placeholder="Search" aria-label="Search wallpapers" value=${q} onInput=${(e) => setQ(e.target.value)} />
        ${st.monitors > 1 && html`<${Seg} value=${mon} onChange=${setMon} options=${[{ id: -1, label: 'All monitors' }, ...Array.from({ length: st.monitors }, (_, i) => ({ id: i, label: String(i + 1) }))]} />`}`}>
      <div class="wps">${engine.map(tile)}</div></${Card}>`}
    <${Card} cls="mt" title="Windows pictures" sub="On every monitor"><div class="wps">${windows.map(tile)}</div></${Card}></${Page}>`;
}

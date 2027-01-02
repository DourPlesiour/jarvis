// Tray: the programs running beside the clock.
import { html, useState, useKept, useEffect, Page, Card, Btn, Icon, Toggle, Loading, ErrorBox, Empty, get, post, confirmBox, toast, toastError } from '../core.js';

export function Tray() {
  const [list, setList] = useKept('tray.list');
  const [err, setErr] = useState(null);
  const [busy, setBusy] = useState('');
  const load = () => get('/api/tray').then((r) => { setList(r); setErr(null); }).catch(setErr);
  useEffect(() => { load(); const t = setInterval(() => { if (!document.hidden) load(); }, 4000); return () => clearInterval(t); }, []);
  if (!list) return err ? html`<${ErrorBox} err=${err} retry=${load} />` : html`<${Loading} />`;
  const act = async (what, x, on, done) => {
    setBusy(x.key);
    try { setList(await post('/api/tray/' + what, { key: x.key, on })); if (done) toast(done, 'ok', 3000); } catch (e) { toastError(e); load(); } finally { setBusy(''); }
  };
  const close = async (x) => { if (await confirmBox({ title: `Close ${x.name}?`, body: 'It stops at once. Unsaved work in it is lost.', confirmText: 'Close' })) act('close', x, false, `${x.name} is closed`); };
  return html`<${Page} title="Tray" sub="Programs running beside the clock.">
    <${Card} title="Running now" sub=${String(list.length)}>${list.length ? list.map((x) => html`<div class="set" key=${x.key}><span class="ico tray-i">${x.icon ? html`<img src=${'data:image/png;base64,' + x.icon} alt="" />` : html`<${Icon} n="package" />`}</span>
        <div class="grow" style="min-width:0"><b class="ellip">${x.name}</b><span class="muted small ellip">${x.tip && x.tip !== x.name ? x.tip : x.why || ''}</span></div>
        <${Toggle} label="On taskbar" checked=${x.shown} disabled=${!!busy} onChange=${(v) => act('show', x, v)} />
        <${Btn} size="sm" disabled=${!!busy} onClick=${() => act('open', x, false)}>Open</${Btn}>
        <${Btn} size="sm" busy=${busy === x.key} disabled=${!!x.why || !!busy} title=${x.why} onClick=${() => close(x)}>Close</${Btn}></div>`) : html`<${Empty} icon="layers" title="Nothing in the tray">Programs that run beside the clock appear here.</${Empty}>`}</${Card}>
    <p class="faint small mt">“On taskbar” keeps an icon always visible. The others stay behind the small arrow. To stop a program from starting with Windows, use This PC › Startup.</p></${Page}>`;
}

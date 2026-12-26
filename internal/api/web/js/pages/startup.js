import { html, useState, Page, Card, Btn, Icon, Banner, Empty, Table, Toggle, Loading, ErrorBox, confirmBox, useLoad, get, post, bytes, toast, toastError, reveal } from '../core.js';

export function Startup({ ctx }) {
  const { data, err, loading, reload } = useLoad(() => get('/api/startup'));
  const [q, setQ] = useState('');
  const toggle = async (e, enabled) => {
    let ack = false;
    if (!enabled && e.important) {
      ack = await confirmBox({ title: `Disable ${e.name}?`, level: 2, confirmText: 'Disable', body: html`<p>${e.warning}</p><p class="muted">You can turn it back on here or in Task Manager at any time.</p>` });
      if (!ack) return;
    }
    try { await post('/api/startup/toggle', { id: e.id, enabled, ack }); toast(`${e.name} will ${enabled ? '' : 'not '}start with Windows.`, 'ok'); reload(); }
    catch (er) {
      toastError(er);
      if (e.requiresAdmin) toast('Tip: Windows Settings › Apps › Startup can change all-users entries.', 'info', 9000);
    }
  };
  const setSelf = async (v) => { try { await post('/api/app/startwithwindows', { enabled: v }); toast(v ? 'Jarvis will start with Windows (in the tray).' : 'Jarvis won’t start with Windows.', 'ok'); reload(); ctx.reloadBoot(); } catch (er) { toastError(er); } };
  if (err) return html`<${ErrorBox} err=${err} retry=${reload} />`;
  if (!data) return html`<${Loading} />`;
  const rows = data.entries.filter((e) => !q || (e.name + e.command + e.publisher).toLowerCase().includes(q.toLowerCase()));
  const on = data.entries.filter((e) => e.enabled).length;
  return html`<${Page} title="Startup Manager" sub="Choose which programs start when you sign in. Entries are switched on/off exactly like Task Manager does — nothing is deleted."
    actions=${html`<${Btn} icon="external-link" onClick=${() => post('/api/shell/open', { path: 'ms-settings:startupapps' }).catch(toastError)}>Windows startup settings</${Btn}><${Btn} icon="refresh-cw" onClick=${reload} busy=${loading}>Refresh</${Btn}>`}>
    <${Card}><div class="row"><div class="icon-box"><img src="/icon.png" alt="" style="width:20px" /></div><div class="grow"><b>Start Jarvis with Windows</b><div class="small muted">Opens quietly in the system tray so automatic organisation and backups keep running.</div></div><${Toggle} checked=${data.jarvis} onChange=${setSelf} /></div></${Card}>
    <${Banner} kind="info" title="Windows services are never changed">Jarvis only manages sign-in programs (Run keys and Startup folders). Impact estimates aren't exposed by Windows to other apps, so Jarvis shows the program size instead.</${Banner}>
    <div class="row mb"><input class="inp" style="width:280px" placeholder="Filter" value=${q} onInput=${(e) => setQ(e.target.value)} /><span class="muted small">${on} of ${data.entries.length} enabled</span></div>
    <${Table} rows=${rows} rowKey=${(e) => e.id} empty=${html`<${Empty} icon="rocket" title="No startup programs found" />`} cols=${[
      { key: 'enabled', label: 'Starts', render: (e) => html`<${Toggle} checked=${e.enabled} onChange=${(v) => toggle(e, v)} />` },
      { key: 'name', label: 'Name', render: (e) => html`<b>${e.name}</b>${e.important ? html` <span class="pill warn" title=${e.warning}><${Icon} n="shield-alert" cls="sm" />important</span>` : ''}${!e.exeExists && e.exe ? html` <span class="pill bad" title="Program file not found">missing</span>` : ''}` },
      { key: 'publisher', label: 'Publisher', render: (e) => html`<span class="muted">${e.publisher || '—'}</span>` },
      { key: 'impact', label: 'Impact', render: (e) => html`<span class="small muted">${e.impact}</span>` },
      { key: 'source', label: 'Location', render: (e) => html`<span class="small">${e.source}</span>${e.requiresAdmin ? html` <span class="pill" title="Changing it needs administrator rights">admin</span>` : ''}` },
      { key: 'command', label: 'Command', cls: 'path', render: (e) => html`<span class="ellip" title=${e.command} style="display:inline-block;max-width:340px">${e.command}</span>` },
      { label: '', cls: 'acts', render: (e) => e.exeExists && html`<${Btn} size="sm" kind="ghost" icon="folder-open" title="Show program" onClick=${() => reveal(e.exe)} />` },
    ]} />
  </${Page}>`;
}

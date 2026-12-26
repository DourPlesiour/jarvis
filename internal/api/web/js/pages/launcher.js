import { html, useState, Page, Card, Btn, Icon, Empty, Modal, openModal, confirmBox, PathField, Toggle, useLoad, get, post, del, ago, toast, toastError, base } from '../core.js';

const KIND_ICON = { app: 'rocket', folder: 'folder', file: 'file', project: 'video', url: 'link-2' };

function Editor({ item, close }) {
  const [it, setIt] = useState(item || { kind: 'app', name: '', target: '', args: '', openWith: '', group: '', pinned: true });
  const [busy, setBusy] = useState(false);
  const save = async () => { setBusy(true); try { close(await post('/api/launcher', it)); } catch (e) { toastError(e); } finally { setBusy(false); } };
  return html`<${Modal} title=${item ? 'Edit shortcut' : 'Add shortcut'} icon="zap" close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Save</${Btn}>`}>
    <div class="col">
      <label class="fld">Type<select class="inp" value=${it.kind} onChange=${(e) => setIt({ ...it, kind: e.target.value })}><option value="app">Application</option><option value="folder">Folder</option><option value="project">Project file</option><option value="file">File</option><option value="url">Web link</option></select></label>
      <label class="fld">${it.kind === 'url' ? 'Address' : it.kind === 'folder' ? 'Folder' : 'File'}${it.kind === 'url' ? html`<input class="inp" value=${it.target} placeholder="https://" onInput=${(e) => setIt({ ...it, target: e.target.value })} />`
        : html`<${PathField} value=${it.target} files=${it.kind !== 'folder'} onChange=${(v) => setIt({ ...it, target: v, name: it.name || base(v).replace(/\.[^.]+$/, '') })} />`}</label>
      <label class="fld">Name<input class="inp" value=${it.name} onInput=${(e) => setIt({ ...it, name: e.target.value })} /></label>
      ${it.kind === 'project' && html`<label class="fld">Open with (optional — e.g. a specific Premiere Pro version)<${PathField} files value=${it.openWith} onChange=${(v) => setIt({ ...it, openWith: v })} placeholder="Default app for this file type" /></label>`}
      ${it.kind === 'app' && html`<label class="fld">Arguments (optional)<input class="inp mono" value=${it.args} onInput=${(e) => setIt({ ...it, args: e.target.value })} /></label>`}
      <label class="fld">Group (optional)<input class="inp" value=${it.group} placeholder="e.g. Editing, Writing" onInput=${(e) => setIt({ ...it, group: e.target.value })} /></label>
      <${Toggle} label="Pin to dashboard" checked=${it.pinned} onChange=${(v) => setIt({ ...it, pinned: v })} />
    </div></${Modal}>`;
}

export function Launcher() {
  const { data, reload } = useLoad(() => get('/api/launcher'));
  const sug = useLoad(() => get('/api/launcher/suggestions'));
  const [q, setQ] = useState('');
  const [sq, setSq] = useState('');
  const launch = async (it) => { try { await post(`/api/launcher/${it.id}/launch`); toast('Opened ' + it.name, 'ok', 2500); reload(); } catch (e) { toastError(e); } };
  const edit = async (it) => { if (await openModal(Editor, { item: it })) { reload(); sug.reload(); } };
  const remove = async (it) => { if (await confirmBox({ title: 'Remove shortcut?', body: `“${it.name}” will be removed from Quick Launcher. The ${it.kind} itself isn't touched.`, confirmText: 'Remove' })) { await del('/api/launcher/' + it.id).catch(toastError); reload(); sug.reload(); } };
  const add = async (s) => { try { await post('/api/launcher', { kind: s.kind, name: s.name, target: s.target, pinned: false }); toast('Added ' + s.name, 'ok', 2000); reload(); sug.reload(); } catch (e) { toastError(e); } };
  const items = (data || []).filter((i) => !q || (i.name + i.target + i.group).toLowerCase().includes(q.toLowerCase()));
  const groups = [...new Set(items.map((i) => i.group || ''))].sort();
  const suggestions = (sug.data || []).filter((s) => !sq || s.name.toLowerCase().includes(sq.toLowerCase())).slice(0, 60);
  return html`<${Page} title="Quick Launcher" sub="Your favourite apps, folders, projects and links — one click away. Pinned items also appear on the dashboard."
    actions=${html`<input class="inp" style="width:220px" placeholder="Search shortcuts" value=${q} onInput=${(e) => setQ(e.target.value)} /><${Btn} kind="primary" icon="plus" onClick=${() => edit(null)}>Add shortcut</${Btn}>`}>
    ${items.length ? groups.map((g) => html`<div class="section-t">${g || (groups.length > 1 ? 'Ungrouped' : 'Shortcuts')}</div><div class="tiles">${items.filter((i) => (i.group || '') === g).map((it) => html`
      <div class="tile" onClick=${() => launch(it)} title=${it.target}>
        <div class="row"><div class="icon-box"><${Icon} n=${KIND_ICON[it.kind] || 'file'} /></div><div class="grow" style="min-width:0"><div class="ttl ellip">${it.name}</div><div class="sub ellip">${it.kind === 'url' ? it.target : base(it.target)}</div></div></div>
        <div class="row tiny faint">${it.pinned && html`<${Icon} n="pin" cls="sm" />`}${!it.exists ? html`<span class="pill bad">missing</span>` : it.launchCount ? `Opened ${it.launchCount}× · ${ago(it.lastLaunched)}` : 'Not opened yet'}</div>
        <div class="ops" onClick=${(e) => e.stopPropagation()}><${Btn} size="sm" kind="ghost" icon="settings" title="Edit" onClick=${() => edit(it)} /><${Btn} size="sm" kind="ghost" icon="x" title="Remove" onClick=${() => remove(it)} /></div>
      </div>`)}</div>`)
      : html`<${Card}><${Empty} icon="zap" title=${q ? 'No matches' : 'No shortcuts yet'} action=${html`<${Btn} kind="primary" icon="plus" onClick=${() => edit(null)}>Add shortcut</${Btn}>`}>Add apps like Premiere Pro, your project folders, or a project file you open every day.</${Empty}></${Card}>`}
    <${Card} cls="mt" title="Suggestions" sub="from your Start menu and personal folders" right=${html`<input class="inp" style="width:200px" placeholder="Filter suggestions" value=${sq} onInput=${(e) => setSq(e.target.value)} />`}>
      ${suggestions.length ? html`<div class="tiles">${suggestions.map((s) => html`<div class="tile" onClick=${() => add(s)} title=${s.target}><div class="row"><div class="icon-box"><${Icon} n=${KIND_ICON[s.kind]} /></div><div class="grow" style="min-width:0"><div class="ttl ellip">${s.name}</div><div class="sub">${s.source}</div></div><${Icon} n="plus" cls="sm faint" /></div></div>`)}</div>`
        : html`<p class="muted">No more suggestions.</p>`}
    </${Card}>
  </${Page}>`;
}

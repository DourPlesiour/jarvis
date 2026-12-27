// Library: prompts, skills, snippets, notes and links you use again and again.
import { html, useState, useEffect, Page, Card, Btn, Icon, Empty, Modal, Loading, Banner, openModal, confirmBox, copyText, dl, get, post, del, ago, toast, toastError, fly, useFlip, useRef, pickFiles, pickFolder } from '../core.js';

export const KINDS = [
  { id: 'prompt', label: 'Prompt', many: 'Prompts', icon: 'sparkles' }, { id: 'skill', label: 'Skill', many: 'Skills', icon: 'wand-sparkles' },
  { id: 'snippet', label: 'Snippet', many: 'Snippets', icon: 'code' }, { id: 'note', label: 'Note', many: 'Notes', icon: 'file-text' }, { id: 'link', label: 'Link', many: 'Links', icon: 'link-2' },
];
const kindOf = (k) => KINDS.find((x) => x.id === k) || KINDS[0];
const blanks = (body) => [...new Set([...body.matchAll(/\{\{\s*([^{}\n]{1,40}?)\s*\}\}/g)].map((m) => m[1]))].slice(0, 12);

function Fill({ item, names, close }) {
  const [v, setV] = useState({});
  const done = () => close(item.body.replace(/\{\{\s*([^{}\n]{1,40}?)\s*\}\}/g, (all, n) => v[n] || all));
  return html`<${Modal} title=${'Fill in: ' + item.title} icon="sparkles" close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" icon="copy" onClick=${done}>Copy</${Btn}>`}>
    <div class="col">${names.map((n, i) => html`<label class="fld">${n}<textarea class="inp" rows="1" autofocus=${i === 0} value=${v[n] || ''} onInput=${(e) => setV({ ...v, [n]: e.target.value })}></textarea></label>`)}
      <p class="tiny faint">Anything left empty keeps its {{name}}.</p></div></${Modal}>`;
}

// skills open with settings between --- lines; show the description instead
const teaser = (b) => { if (!b.startsWith('---')) return b; const m = b.match(/^description:\s*(.+)$/m); return m ? m[1].replace(/^["'>|]+|["']$/g, '') || b : b; };

async function copyItem(id, after) {
  try {
    const it = await get('/api/library/' + id);
    const names = it.kind === 'prompt' || it.kind === 'snippet' ? blanks(it.body) : [];
    let text = it.body;
    if (names.length) { text = await openModal(Fill, { item: it, names }); if (!text) return; }
    await copyText(text);
    await post(`/api/library/${id}/used`);
    toast('Copied “' + it.title + '”', 'ok', 2000);
    if (after) after();
  } catch (e) { toastError(e); }
}

function Editor({ item, kind, close }) {
  const [v, setV] = useState(item ? { ...item, tags: item.tags.join(', ') } : { id: 0, kind: kind || 'prompt', title: '', body: '', tags: '', favourite: false });
  const [busy, setBusy] = useState(false);
  const u = (k, x) => setV((o) => ({ ...o, [k]: x }));
  const save = async () => { setBusy(true); try { const r = await post('/api/library', { ...v, tags: v.tags.split(',') }); toast('Saved', 'ok', 1500); close(r); } catch (e) { toastError(e); } finally { setBusy(false); } };
  const remove = async () => {
    const forever = !!v.deletedAt;
    if (forever && !(await confirmBox({ title: 'Delete for good?', danger: true, confirmText: 'Delete', body: `“${v.title}” can't be brought back after this.` }))) return;
    try { await del('/api/library/' + v.id); if (forever) toast('Deleted', 'ok', 2000); else toast('Moved to Trash', 'info', 6000, () => post(`/api/library/${v.id}/restore`).then(() => window.dispatchEvent(new Event('jarvis:changed'))).catch(toastError)); close(true); } catch (e) { toastError(e); }
  };
  const restore = async () => { try { await post(`/api/library/${v.id}/restore`); toast('Restored', 'ok', 2000); close(true); } catch (e) { toastError(e); } };
  const link = v.kind === 'link';
  const tidy = blanks(v.body);
  return html`<${Modal} wide title=${item ? v.title || 'Edit' : 'Save something'} icon=${kindOf(v.kind).icon} close=${close} footer=${html`
      ${item && html`<${Btn} kind="danger" icon="trash-2" onClick=${remove}>${v.deletedAt ? 'Delete for good' : 'Delete'}</${Btn}><a class="btn" href=${dl(`/api/library/${v.id}/file`)} download><${Icon} n="download" cls="sm" />.md file</a>`}
      <span class="grow"></span>${item && v.deletedAt && html`<${Btn} icon="archive-restore" onClick=${restore}>Restore</${Btn}>`}
      <${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" icon="save" busy=${busy} onClick=${save}>Save</${Btn}>`}>
    <div class="col">
      <div class="chips">${KINDS.map((k) => html`<button type="button" class=${'chip-b' + (v.kind === k.id ? ' on' : '')} onClick=${() => u('kind', k.id)}><${Icon} n=${k.icon} cls="sm" /> ${k.label}</button>`)}</div>
      <label class="fld">Title<input class="inp" autofocus=${!item} maxlength="200" value=${v.title} placeholder="Taken from the first line if empty" onInput=${(e) => u('title', e.target.value)} /></label>
      ${link ? html`<label class="fld">Address<input class="inp mono" value=${v.body} placeholder="https://" onInput=${(e) => u('body', e.target.value)} /></label>`
        : html`<label class="fld">Text<textarea class="inp mono lib-text" spellcheck="false" value=${v.body} placeholder=${v.kind === 'skill' ? '---\nname: my-skill\ndescription: What it does and when to use it\n---\n\nInstructions…' : 'Paste or write here. Use {{name}} for parts you fill in each time.'} onInput=${(e) => u('body', e.target.value)}></textarea></label>`}
      ${!link && html`<div class="row small faint"><span class="grow">${v.body ? v.body.trim().split(/\s+/).length.toLocaleString() + ' words' : ''}</span>${tidy.length > 0 && html`<span>Asks for: ${tidy.join(', ')}</span>`}</div>`}
      <label class="fld">Tags, separated by commas<input class="inp" value=${v.tags} placeholder="video, client-work" onInput=${(e) => u('tags', e.target.value)} /></label>
    </div></${Modal}>`;
}

export function Library() {
  const [f, setF] = useState({ kind: '', tag: '', q: '', trash: false });
  const [d, setD] = useState(null);
  const load = () => get(`/api/library?kind=${f.kind}&tag=${encodeURIComponent(f.tag)}&q=${encodeURIComponent(f.q)}&trash=${f.trash ? 1 : ''}`).then(setD).catch(toastError);
  useEffect(() => { const t = setTimeout(load, f.q ? 150 : 0); return () => clearTimeout(t); }, [f]);
  const open = async (id) => { try { const item = await get('/api/library/' + id); if (await openModal(Editor, { item })) load(); } catch (e) { toastError(e); } };
  useEffect(() => { const m = location.hash.match(/[?&]open=(\d+)/); if (m) { history.replaceState(null, '', '#/library'); open(m[1]); } }, []);
  const add = async (kind) => { if (await openModal(Editor, { kind: typeof kind === 'string' ? kind : f.kind })) { fly('library', 'library'); load(); } };
  useEffect(() => { const c = () => load(); window.addEventListener('jarvis:changed', c); return () => window.removeEventListener('jarvis:changed', c); }, [f]);
  useEffect(() => { const c = () => { const m = location.hash.match(/^#\/library\?add=([a-z]+)/); if (m) { history.replaceState(null, '', '#/library'); add(m[1]); } }; c(); window.addEventListener('hashchange', c); return () => window.removeEventListener('hashchange', c); }, []);
  const grid = useRef(null);
  useFlip(grid, d);
  const imp = async (paths) => {
    if (!paths.length) return;
    try {
      const r = await post('/api/library/import', { paths, kind: '' });
      toast(`${r.added} added${r.known ? `, ${r.known} already saved` : ''}${r.skipped.length ? `, ${r.skipped.length} skipped: ${r.skipped.slice(0, 3).join('; ')}` : ''}${!r.added && !r.known && !r.skipped.length ? '. No SKILL.md files found there' : ''}`, r.added ? 'ok' : 'warn', 7000);
      load();
    } catch (e) { toastError(e); }
  };
  const star = async (it) => { try { await post(`/api/library/${it.id}/favourite`, { on: !it.favourite }); load(); } catch (e) { toastError(e); } };
  if (!d) return html`<${Loading} />`;
  const s = d.summary;
  return html`<${Page} title="Library" sub="Prompts, skills, snippets, notes and links, one click from your clipboard." actions=${html`
      <${Btn} icon="upload" onClick=${async () => imp(await pickFiles('Choose .md or .txt files', true, [['Text', '*.md;*.txt;*.markdown']]))}>Import files</${Btn}>
      <${Btn} icon="folder-open" title="Finds every SKILL.md inside a folder" onClick=${async () => { const p = await pickFolder('Choose a skills folder'); if (p) imp([p]); }}>Import skills</${Btn}>
      <${Btn} kind="primary" icon="plus" onClick=${add}>Save something</${Btn}>`}>
    <div class="row wrap mb"><input class="inp lib-q" type="search" placeholder="Search titles, tags and text" value=${f.q} onInput=${(e) => setF({ ...f, q: e.target.value })} />
      <div class="chips"><button class=${'chip-b' + (!f.kind && !f.trash ? ' on' : '')} onClick=${() => setF({ ...f, kind: '', trash: false })}>All ${s.total}</button>
        ${KINDS.map((k) => html`<button class=${'chip-b' + (f.kind === k.id ? ' on' : '')} onClick=${() => setF({ ...f, kind: f.kind === k.id ? '' : k.id })}><${Icon} n=${k.icon} cls="sm" /> ${k.many} ${s.kinds[k.id] || 0}</button>`)}
        ${s.trash > 0 && html`<button class=${'chip-b' + (f.trash ? ' on' : '')} onClick=${() => setF({ ...f, trash: !f.trash })}><${Icon} n="trash-2" cls="sm" /> Trash ${s.trash}</button>`}</div>
      <span class="grow"></span>${s.total > 0 && html`<a class="small" href=${dl('/api/library/export')} download>Export all</a>`}</div>
    ${s.tags.length > 0 && html`<div class="chips mb">${s.tags.slice(0, 20).map((t) => html`<button class=${'tag' + (f.tag === t.tag ? ' on' : '')} onClick=${() => setF({ ...f, tag: f.tag === t.tag ? '' : t.tag })}>#${t.tag} <span>${t.count}</span></button>`)}</div>`}
    ${f.trash && html`<${Banner} kind="info">These are in Trash. Open one to restore it.</${Banner}>`}
    ${d.items.length ? html`<div class="lib" ref=${grid}>${d.items.map((it) => html`<article class="lib-i" key=${it.id} data-k=${it.id} onClick=${() => open(it.id)}>
        <header><span class="ico"><${Icon} n=${kindOf(it.kind).icon} /></span><b class="grow ellip" title=${it.title}>${it.title}</b>
          <button class=${'star' + (it.favourite ? ' on' : '')} title=${it.favourite ? 'Unpin' : 'Keep at the top'} onClick=${(e) => { e.stopPropagation(); star(it); }}><${Icon} n="star" /></button></header>
        <p>${teaser(it.body)}</p>
        <footer><span class="grow ellip faint small">${it.tags.length ? it.tags.map((t) => '#' + t).join(' ') : kindOf(it.kind).label}${it.uses ? ` · used ${it.uses}×` : ''}</span>
          ${it.kind === 'link' && html`<${Btn} size="sm" icon="external-link" title="Open in your browser" onClick=${(e) => { e.stopPropagation(); post('/api/shell/open', { path: it.body }).catch(() => window.open(it.body, '_blank', 'noopener')); }} />`}
          <${Btn} size="sm" icon="copy" onClick=${(e) => { e.stopPropagation(); return copyItem(it.id, load); }}>Copy</${Btn}></footer></article>`)}</div>`
      : html`<${Card}><${Empty} icon="library" title=${s.total || f.trash ? 'Nothing matches' : 'Save your first prompt or skill'} action=${!s.total && html`<div class="row" style="justify-content:center"><${Btn} kind="primary" icon="plus" onClick=${add}>Save something</${Btn}></div>`}>
        ${s.total || f.trash ? 'Try fewer words or another filter.' : 'Write {{topic}} inside a prompt and Jarvis asks for it each time you copy.'}</${Empty}></${Card}>`}
  </${Page}>`;
}

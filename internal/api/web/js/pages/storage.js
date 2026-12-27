import { html, os, useState, Page, Card, Btn, Icon, Banner, Empty, Table, PathField, Progress, Bar, Spark, LevelPill, useJob, useLoad, get, post, bytes, num, pct, day, toastError, reveal, base } from '../core.js';

export function Storage() {
  const { data: drives, reload } = useLoad(() => get('/api/storage/drives'));
  const [path, setPath] = useState('');
  const [res, setRes] = useState(null);
  const [trail, setTrail] = useState([]);
  const { job, busy, start, cancel } = useJob();
  const analyze = async (p, push = true) => {
    if (!p) return;
    setPath(p);
    try { const r = await start(post('/api/storage/analyze', { path: p })); setRes(r); setTrail(push ? [...trail.filter((t) => t !== p), p] : trail); }
    catch (e) { toastError(e); }
  };
  const up = () => { if (trail.length > 1) { const t = trail.slice(0, -1); setTrail(t); analyze(t[t.length - 1], false); } };
  const maxChild = res && res.children.length ? res.children[0].size : 1;
  const maxCat = res && res.byCategory.length ? res.byCategory[0].size : 1;
  return html`<${Page} title="Storage Analyzer" sub="See what's using space on each drive and folder. Analysis only reads — it never changes anything." actions=${html`<${Btn} icon="refresh-cw" onClick=${reload}>Refresh drives</${Btn}>`}>
    <div class="grid g3">${(drives || []).map((d) => html`<${Card} title=${html`<${Icon} n=${d.type === 'removable' ? 'disc' : d.type === 'network' ? 'wifi' : 'hard-drive'} />${d.root} ${d.label && html`<span class="sub">${d.label}</span>`}`}
      right=${d.ready && html`<${Btn} size="sm" onClick=${() => analyze(d.root)}>Analyse</${Btn}>`}>
      ${d.ready ? html`<div class="row small mb"><span class="grow">${bytes(d.used)} used of ${bytes(d.total)}</span><b>${pct(d.percent)}</b></div>
        <${Bar} thick value=${d.percent} kind=${d.percent > 90 ? 'bad' : d.percent > 80 ? 'warn' : ''} />
        <div class="row small mt-s muted"><span>${bytes(d.free)} free</span><span class="grow"></span><span>${d.fs} · ${d.type}${d.system ? os(' · Windows') : ''}</span></div>
        <div class="mt-s"><div class="tiny faint">Used space, last 90 days</div><${Spark} points=${(d.history || []).map((p) => p.total - p.free)} /></div>` : html`<p class="muted">Not ready (${d.type}).</p>`}
    </${Card}>`)}</div>
    <${Card} cls="mt"><div class="row wrap"><label class="fld grow" style="min-width:320px">Analyse a folder<${PathField} value=${path} onChange=${setPath} /></label>
      <div style="align-self:flex-end"><${Btn} kind="primary" icon="scan-search" busy=${busy} disabled=${!path} onClick=${() => analyze(path)}>Analyse</${Btn}></div></div></${Card}>
    <div class="mt"><${Progress} job=${busy ? job : null} onCancel=${cancel} /></div>
    ${res && html`
      <div class="row mt mb"><${Btn} size="sm" icon="chevron-left" disabled=${trail.length < 2} onClick=${up}>Back</${Btn}><span class="mono small grow ellip">${res.root}</span>
        <span class="muted small">${bytes(res.totalSize)} · ${num(res.files)} files · ${num(res.folders)} folders · ${(res.durationMs / 1000).toFixed(1)} s${res.denied ? ` · ${num(res.denied)} unreadable` : ''}</span></div>
      <div class="grid g3">
        <${Card} cls="span2" title="Biggest folders and files here">
          <${Table} tall rows=${res.children} rowKey=${(c) => c.path} cols=${[
            { key: 'name', label: 'Name', render: (c) => html`<${Icon} n=${c.isDir ? 'folder' : 'file'} cls="sm faint" /> ${c.isDir ? html`<a onClick=${() => analyze(c.path)}>${c.name}</a>` : c.name}${c.protected ? html` <${LevelPill} level=${c.level} />` : ''}` },
            { key: 'size', label: 'Size', cls: 'num', desc: true, render: (c) => bytes(c.size) },
            { label: '', sort: false, render: (c) => html`<div style="width:160px"><${Bar} value=${c.size} max=${maxChild} /></div>` },
            { key: 'files', label: 'Files', cls: 'num', render: (c) => num(c.files) },
            { label: '', cls: 'acts', render: (c) => html`<${Btn} size="sm" kind="ghost" icon="folder-open" title="Show in Explorer" onClick=${() => reveal(c.path)} />` },
          ]} />
        </${Card}>
        <${Card} title="By file type">
          ${res.byCategory.map((c) => html`<div class="mb"><div class="row small"><span class="grow">${c.name === 'Unknown' ? 'Other' : c.name}</span><span class="muted">${num(c.count)}</span><b>${bytes(c.size)}</b></div><${Bar} value=${c.size} max=${maxCat} /></div>`)}
          <details class="fold"><summary>Top extensions</summary><ul class="list">${res.byExtension.map((e) => html`<li><code>.${e.name}</code><span class="grow"></span><span class="muted small">${num(e.count)}</span><b class="small">${bytes(e.size)}</b></li>`)}</ul></details>
        </${Card}>
      </div>
      <${Card} cls="mt" title="Largest files" sub=${'top ' + res.largest.length}>
        <${Table} tall rows=${res.largest} rowKey=${(f) => f.path} cols=${[
          { key: 'name', label: 'File' },
          { key: 'path', label: 'Folder', cls: 'path', render: (f) => html`<span title=${f.path}>${f.path.slice(0, f.path.length - f.name.length - 1)}</span>` },
          { key: 'category', label: 'Type', render: (f) => f.category === 'Unknown' ? 'Other' : f.category },
          { key: 'size', label: 'Size', cls: 'num', desc: true, render: (f) => bytes(f.size) },
          { key: 'modified', label: 'Modified', render: (f) => day(f.modified) },
          { label: '', cls: 'acts', render: (f) => html`<${Btn} size="sm" kind="ghost" icon="folder-open" title="Show in Explorer" onClick=${() => reveal(f.path)} />` },
        ]} />
      </${Card}>`}
    ${!res && !busy && html`<${Card} cls="mt"><${Empty} icon="hard-drive" title="Pick a drive or folder">Click <b>Analyse</b> on a drive above. A full drive can take a minute or two; you can cancel anytime.</${Empty}></${Card}>`}
  </${Page}>`;
}

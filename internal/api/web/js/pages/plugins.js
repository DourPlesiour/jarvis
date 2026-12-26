import { html, useState, useMemo, Page, Card, Btn, Icon, Banner, Empty, Table, Tabs, Toggle, PathField, Progress, StatusPill, useJob, useLoad, get, post, del, bytes, num, ago, when, day, toast, toastError, reveal, pickFolder } from '../core.js';

const KINDS = { plugin: 'Plug-ins', extension: 'Panels & extensions', script: 'Scripts', preset: 'Presets & templates', lut: 'LUTs', font: 'Fonts', dependency: 'Supporting files' };

export function Plugins() {
  const { data, reload } = useLoad(() => get('/api/plugins'));
  const hist = useLoad(() => get('/api/plugins/history'));
  const [tab, setTab] = useState('inventory');
  const [f, setF] = useState({ q: '', host: '', kind: 'plugin', dups: false, builtIn: false });
  const [includeBuiltIn, setIncludeBuiltIn] = useState(false);
  const [found, setFound] = useState(null);
  const { job, busy, start, cancel } = useJob();
  const scan = async () => { try { const s = await start(post('/api/plugins/scan', { includeBuiltIn })); toast(`Found ${num(s.total)} item(s)${s.duplicates ? `, ${s.duplicates} in duplicate installs` : ''}.`, 'ok'); reload(); hist.reload(); } catch (e) { toastError(e); } };
  const discover = async () => { try { setFound(await start(post('/api/plugins/discover'))); setTab('locations'); } catch (e) { toastError(e); } };
  const items = data ? data.items : [];
  const hosts = useMemo(() => [...new Set(items.map((i) => i.host))].sort(), [items]);
  const counts = useMemo(() => { const c = {}; items.forEach((i) => { c[i.kind] = (c[i.kind] || 0) + 1; }); return c; }, [items]);
  const rows = items.filter((i) => (!f.host || i.host === f.host) && (!f.kind || i.kind === f.kind) && (!f.dups || i.status === 'duplicate') && (f.builtIn || !i.builtIn)
    && (!f.q || (i.name + ' ' + i.vendor + ' ' + i.path).toLowerCase().includes(f.q.toLowerCase())));
  const exportCSV = async () => {
    try { const r = await post('/api/plugins/export', { ids: rows.map((r) => r.id) }); if (r.cancelled) return; toast(`Exported ${num(r.count)} item(s) to ${r.path}`, 'ok', 8000); }
    catch (e) { toastError(e); }
  };
  const addLoc = async () => {
    const p = await pickFolder('Add a plug-in folder'); if (!p) return;
    const host = prompt('Which application uses this folder? (e.g. After Effects)', '') || 'Custom location';
    try { await post('/api/plugins/locations', { path: p, host }); toast('Location added. Run a scan to include it.', 'ok'); reload(); } catch (e) { toastError(e); }
  };
  const scanInfo = data && data.scan;
  return html`<${Page} title="Plugin Manager" sub="Inventory of plug-ins, panels, scripts, presets and LUTs for After Effects, Premiere Pro, DaVinci Resolve, Photoshop, OFX and audio hosts. Read-only — nothing is modified."
    actions=${html`<${Toggle} label="Include Adobe/Blackmagic built-ins" checked=${includeBuiltIn} onChange=${setIncludeBuiltIn} />
      <${Btn} icon="file-search-2" onClick=${discover} busy=${busy && job && job.kind === 'plugins-discover'}>Discover folders</${Btn}>
      <${Btn} kind="primary" icon="scan-search" onClick=${scan} busy=${busy && job && job.kind === 'plugins'}>Scan now</${Btn}>`}>
    <${Progress} job=${busy ? job : null} onCancel=${cancel} />
    <${Tabs} value=${tab} onChange=${setTab} tabs=${[{ id: 'inventory', label: 'Inventory', count: items.length }, { id: 'locations', label: 'Scan locations' }, { id: 'history', label: 'Scan history' }]} />
    ${tab === 'inventory' && (scanInfo ? html`
      <div class="chips mb">${Object.entries(KINDS).filter(([k]) => counts[k]).map(([k, l]) => html`<span class=${'chip click' + (f.kind === k ? ' on' : '')} onClick=${() => setF({ ...f, kind: f.kind === k ? '' : k })}>${l} <b>${counts[k]}</b></span>`)}
        <span class=${'chip click' + (f.kind === '' ? ' on' : '')} onClick=${() => setF({ ...f, kind: '' })}>Everything <b>${items.length}</b></span>
        ${scanInfo.duplicates > 0 && html`<span class=${'chip click' + (f.dups ? ' on' : '')} onClick=${() => setF({ ...f, dups: !f.dups })}><${Icon} n="files" cls="sm" />Duplicate installs <b>${scanInfo.duplicates}</b></span>`}</div>
      <div class="row wrap mb"><input class="inp" style="width:240px" placeholder="Search name, vendor or path" value=${f.q} onInput=${(e) => setF({ ...f, q: e.target.value })} />
        <select class="inp" value=${f.host} onChange=${(e) => setF({ ...f, host: e.target.value })}><option value="">All applications</option>${hosts.map((h) => html`<option>${h}</option>`)}</select>
        <label class="chk small"><input type="checkbox" checked=${f.builtIn} onChange=${(e) => setF({ ...f, builtIn: e.target.checked })} />Show built-ins</label>
        <span class="grow"></span><span class="muted small">Scanned ${ago(scanInfo.finishedAt)} · ${num(rows.length)} shown</span>
        <${Btn} icon="download" onClick=${exportCSV} disabled=${!rows.length}>Export CSV</${Btn}></div>
      ${scanInfo.duplicates > 0 && !f.dups && html`<${Banner} kind="warn" title=${`${scanInfo.duplicates} items are installed in more than one place`}>Duplicate installs can make hosts load the wrong version or crash on start-up. Jarvis doesn't remove them — use the vendor's installer or delete the extra copy yourself once you've confirmed which one you use.</${Banner}>`}
      <${Table} tall rows=${rows} empty=${html`<${Empty} icon="puzzle" title="Nothing matches these filters" />`} cols=${[
        { key: 'name', label: 'Name', render: (p) => html`<b>${p.name}</b>${p.builtIn ? html` <span class="pill">built-in</span>` : ''}` },
        { key: 'host', label: 'Application' },
        { key: 'kind', label: 'Type', render: (p) => html`<span class="small">${p.format}</span>` },
        { key: 'version', label: 'Version', render: (p) => p.version || html`<span class="faint">—</span>` },
        { key: 'vendor', label: 'Vendor', render: (p) => html`<span class="muted">${p.vendor || '—'}</span>` },
        { key: 'size', label: 'Size', cls: 'num', desc: true, render: (p) => bytes(p.size) },
        { key: 'modified', label: 'Modified', render: (p) => day(p.modified) },
        { key: 'status', label: 'Status', render: (p) => html`<${StatusPill} status=${p.status} />` },
        { key: 'path', label: 'Location', cls: 'path', render: (p) => html`<span class="ellip" title=${p.path} style="display:inline-block;max-width:280px">${p.path}</span>` },
        { label: '', cls: 'acts', render: (p) => html`<${Btn} size="sm" kind="ghost" icon="folder-open" title="Show in Explorer" onClick=${() => reveal(p.path)} />` },
      ]} />` : html`<${Card}><${Empty} icon="puzzle" title="No plug-in scan yet" action=${html`<${Btn} kind="primary" onClick=${scan}>Scan now</${Btn}>`}>Jarvis checks each host's standard folders (Adobe MediaCore, After Effects Plug-ins and Scripts, CEP/UXP panels, Common Files\\OFX, Resolve Fusion and LUT folders, VST3/CLAP) and any folders you add.</${Empty}></${Card}>`)}
    ${tab === 'locations' && html`
      ${found && html`<${Card} title="Discovered folders" sub="Plug-in files found outside the standard locations">
        ${found.length ? html`<ul class="list">${found.map((l) => html`<li><span class="grow mono small">${l.path}</span><span class="muted small">${l.host}</span><${Btn} size="sm" icon="plus" onClick=${async () => { await post('/api/plugins/locations', { path: l.path, host: 'Discovered' }).catch(toastError); reload(); setFound(found.filter((x) => x !== l)); }}>Add</${Btn}></li>`)}</ul>` : html`<p class="muted">No additional plug-in folders found.</p>`}</${Card}>`}
      <${Card} title="Where Jarvis looks" right=${html`<${Btn} size="sm" icon="plus" onClick=${addLoc}>Add folder</${Btn}>`}>
        <${Table} rows=${data ? data.locations : []} rowKey=${(l) => l.path} cols=${[
          { key: 'exists', label: '', render: (l) => l.exists ? html`<${Icon} n="circle-check" cls="sm ok" />` : html`<span class="faint tiny">not found</span>` },
          { key: 'host', label: 'Application' }, { key: 'kind', label: 'Contains', render: (l) => html`<span class="small muted">${l.kind}</span>` },
          { key: 'path', label: 'Folder', cls: 'path' },
          { key: 'custom', label: '', render: (l) => l.custom ? html`<span class="pill info">yours</span>` : '' },
          { label: '', cls: 'acts', render: (l) => html`${l.exists && html`<${Btn} size="sm" kind="ghost" icon="folder-open" onClick=${() => reveal(l.path)} />`}${l.custom && html`<${Btn} size="sm" kind="ghost" icon="trash-2" title="Remove location" onClick=${async () => { await del('/api/plugins/locations/' + l.id).catch(toastError); reload(); }} />`}` },
        ]} />
      </${Card}>`}
    ${tab === 'history' && html`<${Table} rows=${hist.data || []} cols=${[
      { key: 'startedAt', label: 'Scan', render: (s) => when(s.startedAt) }, { key: 'total', label: 'Items', cls: 'num' }, { key: 'duplicates', label: 'Duplicates', cls: 'num' },
      { key: 'hosts', label: 'Applications', render: (s) => html`<span class="small muted">${(s.hosts || []).join(', ')}</span>` }]} />`}
  </${Page}>`;
}

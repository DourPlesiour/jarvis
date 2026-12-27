import { html, os, useState, useEffect, useMemo, Page, Card, Btn, Icon, Banner, Empty, Table, Tabs, Toggle, PathField, Progress, LevelPill, StatusPill, Bar, confirmBox, useJob, useLoad, get, post, bytes, num, ago, when, day, toast, toastError, safetyAck, reveal, undoOperation, pickFolder, dirname } from '../core.js';

const CATS = [
  { id: 'temp', label: 'Temporary files', icon: 'clock', desc: 'Your temp folder items unused for a day or more', on: true },
  { id: 'cache', label: 'App caches', icon: 'layers', desc: 'Browser, Adobe media and graphics-driver caches (rebuilt automatically)', on: true },
  { id: 'drivejunk', label: 'Junk on all drives', icon: 'hard-drive', desc: 'D:, E: and other drives — only known junk: thumbnail caches, Office lock files, old .tmp, unfinished downloads, Adobe media cache', on: true },
  { id: 'downloads', label: 'Old downloads', icon: 'download', desc: 'Old installers, abandoned partial downloads, archives already extracted', on: true },
  { id: 'duplicates', label: 'Duplicate files', icon: 'files', desc: 'Identical files (SHA-256) in your personal folders', on: true },
  { id: 'large', label: 'Large files', icon: 'hard-drive', desc: 'Files above your size threshold — review only', on: true },
  { id: 'old', label: 'Old files', icon: 'calendar-clock', desc: 'Untouched for a long time in Downloads and Desktop — review only', on: false },
  { id: 'empty', label: 'Empty folders', icon: 'folder', desc: 'Folders with nothing in them', on: true },
  { id: 'leftovers', label: 'Software leftovers', icon: 'package', desc: 'Program-data folders no installed app claims (inferred)', on: false },
  { id: 'recyclebin', label: os('Recycle Bin'), icon: 'trash-2', desc: os('Space used by the Windows Recycle Bin'), on: true },
];

const JUNK_RULES = [
  ['check', 'Reported and ticked', 'Thumbs.db thumbnail caches · .DS_Store and ._ files from a Mac (only when the real file is next to it) · Office lock files ~$… older than a day · downloads never finished (7+ days) · .tmp files untouched for 30+ days · crash dumps · Adobe media cache folders, verified to contain only Adobe cache files'],
  ['eye', 'Listed for you to review (not ticked)', 'Premiere / After Effects preview renders · DaVinci Resolve CacheClip · Check Disk fragments (FOUND.000)'],
  ['shield', 'Never opened', os('Windows, Program Files, games (Steam, Epic, Xbox…), installed apps, AppData, $Recycle.Bin, System Volume Information, .git / node_modules, links and junctions, anything excluded or protected in Settings › Safety')],
  ['ban', 'Never touched', 'Your documents, photos, videos, projects, archives — any file that doesn\'t match a rule above, whatever its size or age. A folder named like a cache that contains your own files is skipped.'],
];

function DrivePicker({ drives, sel, setSel }) {
  const ready = (drives || []).filter((d) => d.ready && (d.type === 'fixed' || d.type === 'removable'));
  const flip = (r) => { const n = new Set(sel); n.has(r) ? n.delete(r) : n.add(r); setSel(n); };
  return html`<div class="col">
    ${drives == null ? html`<p class="muted small">Loading drives…</p>` : ready.length === 0 ? html`<p class="muted small">No drives found.</p>` : html`<div class="drives">${ready.map((d) => {
      const used = d.total ? Math.round(((d.total - d.free) / d.total) * 100) : 0;
      return html`<label class=${'drive' + (sel.has(d.root) ? ' on' : '')}><input type="checkbox" checked=${sel.has(d.root)} onChange=${() => flip(d.root)} />
        <${Icon} n=${d.type === 'removable' ? 'usb' : 'hard-drive'} cls="sm faint" />
        <span class="dl"><b>${d.root.replace(/\\$/, '')} ${d.label || (d.system ? os('Windows') : 'Local disk')}</b>
          <${Bar} value=${used} kind=${used > 90 ? 'bad' : used > 75 ? 'warn' : ''} />
          <span>${bytes(d.free)} free of ${bytes(d.total)}${d.system ? ' · your folders only' : d.type === 'removable' ? ' · USB: use quarantine' : ''}</span></span></label>`;
    })}</div>`}
    <details class="fold"><summary>How does Jarvis know it's junk and not your file?</summary>
      <ul class="list mt-s">${JUNK_RULES.map(([ic, t, d]) => html`<li style="align-items:flex-start"><${Icon} n=${ic} cls=${'sm ' + (ic === 'check' ? 'ok' : ic === 'eye' ? 'warn' : ic === 'shield' ? 'faint' : 'bad')} /><span><b class="small">${t}</b><br /><span class="small muted">${d}</span></span></li>`)}</ul>
      <p class="tiny faint">Before anything moves you review the list and confirm. Items go to that drive's Recycle Bin (or Jarvis quarantine) and can be restored.</p></details>
  </div>`;
}

export function Cleanup({ ctx }) {
  const set = ctx.boot.settings;
  const [drives, setDrives] = useState(null);
  const [driveSel, setDriveSel] = useState(new Set());
  useEffect(() => { get('/api/storage/drives').then((ds) => { setDrives(ds); setDriveSel(new Set(ds.filter((d) => d.ready && d.type === 'fixed').map((d) => d.root))); }).catch(() => setDrives([])); }, []);
  const [cats, setCats] = useState(() => new Set(CATS.filter((c) => c.on).map((c) => c.id)));
  const [roots, setRoots] = useState(set.cleanupRoots || []);
  const [dupMode, setDupMode] = useState('content');
  const [res, setRes] = useState(null);
  const [tab, setTab] = useState('');
  const [sel, setSel] = useState(new Set());
  const [action, setAction] = useState('recycle');
  const [last, setLast] = useState(null);
  const { job, busy, start, cancel } = useJob();
  useEffect(() => { get('/api/cleanup/last').then((r) => { if (r) adopt(r); }).catch(() => {}); }, []);
  const adopt = (r) => {
    setRes(r);
    const s = new Set(r.findings.filter((f) => f.selected).map((f) => f.id));
    setSel(s);
    const first = (r.summaries || []).find((x) => x.count > 0 && x.category !== 'recyclebin');
    setTab(first ? first.category : '');
  };
  const scan = async () => {
    if (cats.has('drivejunk') && driveSel.size === 0) { toast('Pick at least one drive for “Junk on all drives”, or untick it.', 'warn'); return; }
    try { adopt(await start(post('/api/cleanup/scan', { categories: [...cats], roots, dupMode, drives: cats.has('drivejunk') ? [...driveSel] : [] }))); }
    catch (e) { toastError(e); }
  };
  const byCat = useMemo(() => { const m = {}; (res ? res.findings : []).forEach((f) => { (m[f.category] = m[f.category] || []).push(f); }); return m; }, [res]);
  const chosen = res ? res.findings.filter((f) => sel.has(f.id) && f.action !== 'review' && !f.keep && f.level !== 1) : [];
  const chosenReview = res ? res.findings.filter((f) => sel.has(f.id) && (f.action === 'review' && f.category === 'leftovers')) : [];
  const all = [...chosen, ...chosenReview];
  const total = all.reduce((a, f) => a + f.size, 0);
  const apply = async () => {
    const l2 = all.some((f) => f.level === 2), l4 = all.some((f) => f.level === 4);
    const ack = await safetyAck(l2, l4, all.some((f) => f.category === 'drivejunk') ? 'Your selection (known junk found on drives Jarvis doesn\'t manage)' : 'Your selection');
    if (!ack) return;
    const dest = action === 'recycle' ? os('the Windows Recycle Bin') : 'Jarvis quarantine (restorable from History)';
    const ok = await confirmBox({ title: `Clean up ${num(all.length)} item(s)?`, confirmText: action === 'recycle' ? os('Move to Recycle Bin') : 'Move to quarantine',
      body: html`<p>${bytes(total)} will be moved to ${dest}. Nothing is permanently deleted.</p>
        ${all.some((f) => f.category === 'cache' || (f.category === 'drivejunk' && f.isDir)) && html`<p class="muted">Close the apps whose caches you're clearing (browsers, Premiere Pro…) first — files in use are skipped.</p>`}` });
    if (!ok) return;
    const items = all.map((f) => ({ path: f.path, action: f.category === 'empty' ? 'rmdir' : action, size: f.size }));
    try {
      const r = await start(post('/api/cleanup/apply', { items, ...ack }));
      setLast({ ...r.operation, otherDrives: action === 'recycle' && all.some((f) => f.category === 'drivejunk' && !/^c:/i.test(f.path)) });
      toast(`Cleaned ${r.operation.succeeded} item(s), ${bytes(r.operation.bytes)} freed.`, r.operation.failed || r.operation.skipped ? 'warn' : 'ok');
      const done = new Set(r.items.filter((i) => i.status === 'done').map((i) => i.src.toLowerCase()));
      setRes({ ...res, findings: res.findings.filter((f) => !done.has(f.path.toLowerCase())) });
      setSel(new Set([...sel].filter((id) => res.findings.find((f) => f.id === id && !done.has(f.path.toLowerCase())))));
    } catch (e) { toastError(e); }
  };
  const summaries = res ? res.summaries.filter((s) => s.category !== 'recyclebin') : [];
  const rows = byCat[tab] || [];
  const catSel = (id) => { const n = new Set(cats); n.has(id) ? n.delete(id) : n.add(id); setCats(n); };
  return html`<${Page} title="Cleanup Center" sub="Find files you probably don't need. You review everything; items go to the Recycle Bin or quarantine, never straight to deletion."
    actions=${html`<${Btn} kind="primary" icon="scan-search" busy=${busy} onClick=${scan}>Scan now</${Btn}>`}>
    <div class="grid g3">
      <${Card} cls="span2" title="What to look for">
        <div class="grid g3">${CATS.map((c) => html`<label class="chk" style="align-items:flex-start;gap:8px"><input type="checkbox" checked=${cats.has(c.id)} onChange=${() => catSel(c.id)} style="margin-top:3px" />
          <span><b>${c.label}</b><br /><span class="small muted">${c.desc}</span></span></label>`)}</div>
        ${cats.has('duplicates') && html`<div class="row mt small"><span class="muted">Duplicates by</span><select class="inp" value=${dupMode} onChange=${(e) => setDupMode(e.target.value)}>
          <option value="content">Identical content (SHA-256) — recommended</option><option value="name">Same name and size (quick, unverified)</option><option value="size">Same size only (quick, unverified)</option></select></div>`}
      </${Card}>
      <${Card} title="Folders to scan" sub="for duplicates, large, old and empty items">
        <ul class="list">${roots.map((r) => html`<li><${Icon} n="folder" cls="sm faint" /><span class="grow ellip mono small" title=${r}>${r}</span><${Btn} size="sm" kind="ghost" icon="x" title="Remove" onClick=${() => setRoots(roots.filter((x) => x !== r))} /></li>`)}</ul>
        <${Btn} size="sm" icon="plus" onClick=${async () => { const p = await pickFolder('Add a folder to scan'); if (p) setRoots([...roots, p]); }}>Add folder</${Btn}>
      </${Card}>
      ${cats.has('drivejunk') && html`<${Card} cls="span3" title="Drives to check for junk" sub="known junk only — your files are never guessed at">
        <${DrivePicker} drives=${drives} sel=${driveSel} setSel=${setDriveSel} /></${Card}>`}
    </div>
    <div class="mt"><${Progress} job=${busy ? job : null} onCancel=${cancel} /></div>
    ${last && html`<${Banner} kind=${last.failed ? 'warn' : 'ok'} title=${last.title} actions=${last.undoable && html`<${Btn} icon="undo-2" onClick=${() => undoOperation(last, () => setLast(null))}>Undo</${Btn}>`}>
      ${last.succeeded} done${last.skipped ? `, ${last.skipped} skipped (in use or protected)` : ''}${last.failed ? `, ${last.failed} failed` : ''}. ${action === 'recycle' ? os('Recycled items can be restored from the Windows Recycle Bin.') : 'Quarantined items can be restored with Undo.'}
      ${last.otherDrives && html`<br /><b>Space on D:, E: … is freed when you empty that drive's Recycle Bin</b> (see the Recycle Bin card below).`}</${Banner}>`}
    ${res && html`
      ${(res.warnings || []).length > 0 && html`<${Banner} kind="warn" title="Some locations were skipped">${res.warnings.join(' · ')}</${Banner}>`}
      <${Card} title="Results" sub=${'Scanned ' + ago(res.finishedAt)} right=${html`
        <span class="muted small">${num(all.length)} selected · ${bytes(total)}</span>
        <select class="inp" value=${action} onChange=${(e) => setAction(e.target.value)} title="What happens to selected items"><option value="recycle">Move to Recycle Bin</option><option value="quarantine">Move to quarantine</option></select>
        <${Btn} kind="primary" icon="sparkles" disabled=${!all.length || busy} onClick=${apply}>Clean selected</${Btn}>`}>
        <${Tabs} value=${tab} onChange=${setTab} tabs=${summaries.map((s) => ({ id: s.category, label: (CATS.find((c) => c.id === s.category) || {}).label || s.category, count: s.count }))} />
        ${tab ? html`<div class="row mb small muted"><span class="grow">${(CATS.find((c) => c.id === tab) || {}).desc}</span>
            <a onClick=${() => { const s = new Set(sel); rows.filter((f) => f.action !== 'review' || f.category === 'leftovers').forEach((f) => !f.keep && s.add(f.id)); setSel(s); }}>Select all</a> · <a onClick=${() => { const s = new Set(sel); rows.forEach((f) => s.delete(f.id)); setSel(s); }}>Select none</a></div>
          ${tab === 'leftovers' && html`<${Banner} kind="warn" title="These are inferences, not facts">Jarvis couldn't match these folders to an installed app. Some may still be used by drivers or portable tools. Prefer the app's own uninstaller; only remove folders you recognise. Removing requires a Level 2 confirmation.</${Banner}>`}
          ${tab === 'drivejunk' && html`<${Banner} kind="info" title=${'Known junk on ' + ((res.drivesScanned || []).join(', ') || 'your drives')}>Only items matching Jarvis's junk rules are listed — ticked ones are safe to remove, unticked ones are for you to review. These drives aren't Jarvis-managed folders, so you'll confirm a Level 4 notice before cleaning.</${Banner}>`}
          ${tab === 'large' && html`<${Banner} kind="info" title="Review only">Large files aren't selected automatically — tick only the ones you're sure you don't need.</${Banner}>`}
          <${Table} tall rows=${rows.map((f) => ({ ...f, _noSel: f.keep || f.level === 1 }))} sel=${sel} onSel=${setSel} rowKey=${(f) => f.id}
            group=${tab === 'duplicates' ? (f) => 'Duplicate set ' + f.group : tab === 'drivejunk' ? (f) => 'Drive ' + f.group : null}
            cols=${[
              { key: 'name', label: 'Name', render: (f) => html`<${Icon} n=${f.isDir ? 'folder' : 'file'} cls="sm faint" /> <span title=${f.path}>${f.name}</span>${f.keep ? html` <span class="pill ok">keep</span>` : ''}` },
              { key: 'path', label: 'Location', cls: 'path', render: (f) => html`<span class="ellip" title=${f.path}>${dirname(f.path)}</span>` },
              { key: 'size', label: 'Size', cls: 'num', desc: true, render: (f) => bytes(f.size) },
              { key: 'modified', label: 'Modified', render: (f) => day(f.modified) },
              { key: 'reason', label: 'Why', render: (f) => html`<span class="small">${f.reason}</span>${f.note ? html`<br /><span class="tiny faint">${f.note}</span>` : ''}` },
              { key: 'level', label: 'Safety', render: (f) => html`<${LevelPill} level=${f.level} text=${f.levelName} />` },
              { label: '', cls: 'acts', render: (f) => html`<${Btn} size="sm" kind="ghost" icon="folder-open" title="Show in Explorer" onClick=${() => reveal(f.path)} />` },
            ]} />` : html`<${Empty} icon="circle-check" title="Nothing found">Your selected categories look clean.</${Empty}>`}
      </${Card}>`}
    ${!res && !busy && html`<${Card}><${Empty} icon="sparkles" title="Ready when you are">Pick categories and click <b>Scan now</b>. Scanning only reads files; nothing changes until you review and confirm.</${Empty}></${Card}>`}
    <div class="grid g2 mt"><${RecycleBinCard} rb=${res && res.recycle} /><${QuarantineCard} /></div>
  </${Page}>`;
}

function RecycleBinCard({ rb }) {
  const { data, reload } = useLoad(() => get('/api/cleanup/recyclebin').catch(() => null));
  const info = data || rb;
  const empty = async (d) => {
    const what = d ? `${num(d.items)} item(s), ${bytes(d.bytes)} on ${d.root.replace(/\\$/, '')}` : info ? `${num(info.items)} item(s), ${bytes(info.bytes)}` : 'All items';
    const ok = await confirmBox({ title: d ? os`Empty the Recycle Bin on ${d.root.replace(/\\$/, '')}?` : os('Empty the Recycle Bin?'), danger: true, confirmText: 'Empty permanently', typed: 'EMPTY',
      body: html`<p>${what} will be <b>permanently deleted</b>${d ? '' : ' from every drive'}. This can't be undone by Jarvis or Windows.</p>` });
    if (!ok) return;
    try { await post('/api/cleanup/recyclebin/empty', { confirm: true, root: d ? d.root : '' }); toast(os('Recycle Bin emptied.'), 'ok'); reload(); } catch (e) { toastError(e); }
  };
  const drives = (info && info.drives) || [];
  return html`<${Card} title="Recycle Bin" sub="each drive has its own">
    ${info ? html`<div class="row"><div class="stat grow"><span class="v">${bytes(info.bytes)}</span><span class="s">${num(info.items)} item(s) across all drives</span></div>
      <${Btn} kind="danger" icon="trash-2" disabled=${!info.items} onClick=${() => empty(null)}>Empty all…</${Btn}></div>
      ${drives.length > 1 && html`<ul class="list mt-s">${drives.map((d) => html`<li><${Icon} n="hard-drive" cls="sm faint" /><span class="grow small"><b>${d.root.replace(/\\$/, '')}</b> ${d.label}</span>
        <span class="small muted">${num(d.items)} item(s)</span><b class="small">${bytes(d.bytes)}</b>
        <${Btn} size="sm" kind="ghost" icon="trash-2" title=${os('Empty the Recycle Bin on ') + d.root} disabled=${!d.items} onClick=${() => empty(d)} /></li>`)}</ul>`}`
      : html`<p class="muted">Recycle Bin information is only available on Windows.</p>`}
  </${Card}>`;
}

function QuarantineCard() {
  const { data, reload } = useLoad(() => get('/api/cleanup/quarantine'));
  const list = data ? data.items : [];
  const purge = async (q) => {
    const ok = await confirmBox({ title: 'Delete quarantined files permanently?', danger: true, confirmText: 'Delete permanently', typed: 'DELETE',
      body: html`<p>${q ? `${num(q.files)} file(s), ${bytes(q.size)} from operation #${q.operationId}` : 'All quarantined batches older than 30 days'} will be permanently deleted. Undo will no longer be possible for them.</p>` });
    if (!ok) return;
    try { const r = await post('/api/cleanup/quarantine/purge', { folder: q ? q.folder : '', olderThanDays: q ? 0 : 30, confirm: true }); toast(`Removed ${r.purged} batch(es).`, 'ok'); reload(); } catch (e) { toastError(e); }
  };
  return html`<${Card} title="Quarantine" sub=${data ? data.dir : ''} right=${list.length > 0 && html`<${Btn} size="sm" kind="ghost" onClick=${() => purge(null)}>Purge older than 30 days</${Btn}>`}>
    ${list.length ? html`<ul class="list">${list.map((q) => html`<li><${Icon} n="archive" cls="sm faint" /><span class="grow">Operation #${q.operationId} · ${num(q.files)} file(s) · ${bytes(q.size)}</span><span class="faint small">${ago(q.created)}</span>
        <${Btn} size="sm" kind="ghost" icon="undo-2" onClick=${() => undoOperation({ id: q.operationId, title: 'Restore quarantined files (operation #' + q.operationId + ')' }, reload)}>Restore</${Btn}>
        <${Btn} size="sm" kind="ghost" icon="trash-2" title="Delete permanently" onClick=${() => purge(q)} /></li>`)}</ul>`
      : html`<p class="muted">Empty. Choose “Move to quarantine” when cleaning to keep items restorable inside Jarvis.</p>`}
  </${Card}>`;
}

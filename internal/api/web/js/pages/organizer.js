import { html, useState, useEffect, Page, Card, Btn, Icon, Banner, Empty, Table, Tabs, Toggle, PathField, Progress, LevelPill, StatusPill, Modal, openModal, confirmBox, useJob, useLoad, get, post, del, bytes, num, ago, when, toast, toastError, safetyAck, undoOperation, reveal, base } from '../core.js';

export function Organizer({ ctx }) {
  const [tab, setTab] = useState('organize');
  return html`<${Page} title="File Organizer" sub="Sort files into folders by type, date or your own rules. You always see the exact result first, and every run can be undone.">
    <${Tabs} value=${tab} onChange=${setTab} tabs=${[{ id: 'organize', label: 'Organise a folder', icon: 'folder-tree' }, { id: 'rules', label: 'Rules', icon: 'list' }, { id: 'auto', label: 'Automatic', icon: 'calendar-clock' }]} />
    ${tab === 'organize' && html`<${OrganizeTab} ctx=${ctx} />`}
    ${tab === 'rules' && html`<${RulesTab} />`}
    ${tab === 'auto' && html`<${AutoTab} ctx=${ctx} />`}
  </${Page}>`;
}

function OrganizeTab({ ctx }) {
  const set = ctx.boot.settings;
  const [req, setReq] = useState({ folder: set.organizerDefaultFolder || ctx.boot.known.downloads, mode: 'rules', recursive: false, includeHidden: false, skipUnknown: false });
  const [plan, setPlan] = useState(null);
  const [filter, setFilter] = useState('move');
  const [result, setResult] = useState(null);
  const { job, busy, start, cancel } = useJob();
  const up = (k, v) => { setReq({ ...req, [k]: v }); setPlan(null); setResult(null); };
  const preview = async (ack4 = false) => {
    setResult(null);
    try { const p = await start(post('/api/organizer/plan', { ...req, ackLevel4: ack4 })); setPlan(p); setFilter(p.moves ? 'move' : 'all'); }
    catch (e) { toastError(e); }
  };
  const apply = async () => {
    let ack4 = false;
    if (plan.needs === 'level4') { const a = await safetyAck(false, true, 'This folder'); if (!a) return; ack4 = true; }
    const ok = await confirmBox({ title: `Move ${num(plan.moves)} file(s)?`, confirmText: 'Organise now',
      body: html`<p>Files in <b>${plan.folder}</b> will be moved into ${Object.keys(plan.byCategory).length} folder(s) exactly as shown in the preview.</p>
        <p class="muted">Nothing is overwritten${plan.renamed ? ` (${plan.renamed} file(s) get a “(1)” suffix because a file with the same name already exists)` : ''}. You can undo this from History.</p>` });
    if (!ok) return;
    try {
      const r = await start(post('/api/organizer/apply', { ...plan, request: { ...plan.request, ackLevel4: ack4 } }));
      setResult(r.operation); setPlan(null);
      toast(`Organised ${r.operation.succeeded} file(s).`, r.operation.failed ? 'warn' : 'ok');
    } catch (e) { toastError(e); }
  };
  const items = plan ? plan.items.filter((it) => filter === 'all' || (filter === 'move' ? it.status === 'move' || it.status === 'renamed' : it.status === filter)) : [];
  return html`
    <${Card}>
      <div class="row wrap">
        <label class="fld grow" style="min-width:320px">Folder to organise<${PathField} value=${req.folder} onChange=${(v) => up('folder', v)} /></label>
        <label class="fld">Organise by<select class="inp" value=${req.mode} onChange=${(e) => up('mode', e.target.value)}>
          <option value="rules">My rules, then file type</option><option value="category">File type (Images, Videos…)</option>
          <option value="date">Date (Year › Month)</option><option value="extension">Extension (PDF, MP4…)</option></select></label>
      </div>
      <div class="row wrap mt">
        <${Toggle} label="Include subfolders" checked=${req.recursive} onChange=${(v) => up('recursive', v)} />
        <${Toggle} label="Include hidden files" checked=${req.includeHidden} onChange=${(v) => up('includeHidden', v)} />
        <${Toggle} label="Leave unrecognised file types" checked=${req.skipUnknown} onChange=${(v) => up('skipUnknown', v)} />
        <span class="grow"></span>
        <${Btn} kind="primary" icon="eye" onClick=${() => preview(false)} busy=${busy} disabled=${!req.folder}>Preview</${Btn}>
      </div>
    </${Card}>
    <div class="mt"><${Progress} job=${busy ? job : null} onCancel=${cancel} /></div>
    ${result && html`<${Banner} kind=${result.failed ? 'warn' : 'ok'} title=${result.title}
      actions=${html`<${Btn} icon="undo-2" onClick=${() => undoOperation(result, () => setResult(null))}>Undo</${Btn}><${Btn} icon="folder-open" onClick=${() => reveal(req.folder)}>Open folder</${Btn}>`}>
      ${result.succeeded} moved${result.skipped ? `, ${result.skipped} skipped` : ''}${result.failed ? `, ${result.failed} failed (see History for details)` : ''}.</${Banner}>`}
    ${plan && html`
      ${plan.needs === 'level4' && html`<${Banner} kind="warn" title="This folder isn't recognised as personal (Level 4)">Jarvis will ask you to confirm before moving anything. If this is your own folder, mark it as personal in Safety Guard so it's treated like Documents.</${Banner}>`}
      <${Card} title="Preview" sub=${`${num(plan.scanned)} file(s) checked`} right=${html`
        <${Btn} size="sm" icon="refresh-cw" onClick=${() => preview(false)}>Refresh</${Btn}>
        <${Btn} size="sm" kind="primary" icon="play" disabled=${!plan.moves || busy} onClick=${apply}>Organise ${num(plan.moves)} file(s)</${Btn}>`}>
        <div class="chips mb">
          ${[['move', 'Will move', plan.moves], ['renamed', 'Renamed to avoid overwrite', plan.renamed], ['skipped', 'Left in place', plan.skipped], ['blocked', 'Blocked by Safety Guard', plan.blocked], ['unchanged', 'Already in place', plan.unchanged], ['all', 'All', plan.items.length]].map(([id, l, n]) =>
            html`<span class=${'chip click' + (filter === id ? ' on' : '')} onClick=${() => setFilter(id)}>${l} <b>${num(n)}</b></span>`)}
          <span class="chip">Total size <b>${bytes(plan.bytes)}</b></span>
        </div>
        ${Object.keys(plan.byCategory).length > 0 && html`<div class="chips mb">${Object.entries(plan.byCategory).sort((a, b) => b[1] - a[1]).map(([c, n]) => html`<span class="chip"><${Icon} n="folder" cls="sm" />${c === 'Unknown' ? 'Other' : c} <b>${n}</b></span>`)}</div>`}
        <${Table} tall rows=${items} rowKey=${(r) => r.src} empty=${html`<${Empty} icon="circle-check" title="Nothing here">No files in this group.</${Empty}>`}
          cols=${[
            { key: 'status', label: 'Status', render: (r) => html`<${StatusPill} status=${r.status} />` },
            { key: 'name', label: 'File', render: (r) => html`<span title=${r.src}>${r.name}</span>` },
            { key: 'relDst', label: 'Will go to', cls: 'path', render: (r) => r.relDst || r.dst ? html`<span title=${r.dst}>${r.relDst || r.dst}</span>` : '' },
            { key: 'rule', label: 'Reason', render: (r) => r.note ? html`<span class="muted small">${r.note}</span>` : html`<span class="small">${r.rule}</span>` },
            { key: 'size', label: 'Size', cls: 'num', render: (r) => bytes(r.size) },
          ]} />
      </${Card}>`}
    ${!plan && !result && !busy && html`<${Card}><${Empty} icon="folder-tree" title="Preview before anything moves">Choose a folder and click <b>Preview</b>. Partial downloads, files changed in the last 2 minutes, hidden and system files, and anything protected by the Safety Guard are never moved.<br /><span class="small muted">Looking for empty folders, or large and old files? <a onClick=${() => ctx.nav('cleanup')}>Find them in Cleanup Center</a>.</span></${Empty}></${Card}>`}`;
}

const CATS = ['Images', 'Videos', 'Audio', 'Documents', 'Spreadsheets', 'Presentations', 'Creative Projects', 'Archives', 'Programs', 'Fonts', 'Code', 'Books', 'Executables', 'Shortcuts', 'Unknown'];

function RuleEditor({ rule, close }) {
  const [r, setR] = useState(rule || { name: '', enabled: true, priority: 100, conditions: { extensions: [], categories: [] }, destination: '{category}' });
  const [exts, setExts] = useState((r.conditions.extensions || []).join(', '));
  const [busy, setBusy] = useState(false);
  const c = r.conditions;
  const setC = (k, v) => setR({ ...r, conditions: { ...c, [k]: v } });
  const save = async () => {
    setBusy(true);
    try {
      const body = { ...r, priority: Number(r.priority) || 100, conditions: { ...c, extensions: exts.split(/[,; ]+/).map((x) => x.trim()).filter(Boolean),
        olderThanDays: Number(c.olderThanDays) || 0, largerThanMB: Number(c.largerThanMB) || 0, smallerThanMB: Number(c.smallerThanMB) || 0 } };
      close(await post('/api/organizer/rules', body));
    } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  const now = new Date();
  const example = (r.destination || '').replace('{category}', 'Images').replace('{ext}', 'jpg').replace('{EXT}', 'JPG').replace('{year}', now.getFullYear())
    .replace('{month}', String(now.getMonth() + 1).padStart(2, '0')).replace('{monthname}', String(now.getMonth() + 1).padStart(2, '0') + ' ' + now.toLocaleString('en-AU', { month: 'long' }))
    .replace('{day}', String(now.getDate()).padStart(2, '0')).replace('{date}', now.toISOString().slice(0, 10));
  return html`<${Modal} title=${rule ? 'Edit rule' : 'New rule'} icon="list" wide close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" busy=${busy} onClick=${save}>Save rule</${Btn}>`}>
    <div class="grid g2">
      <label class="fld">Rule name<input class="inp" value=${r.name} onInput=${(e) => setR({ ...r, name: e.target.value })} placeholder="e.g. Invoices" /></label>
      <label class="fld">Priority (lower runs first)<input class="inp num" type="number" value=${r.priority} onInput=${(e) => setR({ ...r, priority: e.target.value })} /></label>
    </div>
    <div class="section-t">When a file matches all of these</div>
    <div class="grid g2">
      <label class="fld">Extensions (comma-separated)<input class="inp" value=${exts} onInput=${(e) => setExts(e.target.value)} placeholder="pdf, docx" /></label>
      <label class="fld">Name contains<input class="inp" value=${c.nameContains || ''} onInput=${(e) => setC('nameContains', e.target.value)} placeholder="invoice" /></label>
      <label class="fld">Name matches pattern (regular expression)<input class="inp mono" value=${c.nameRegex || ''} onInput=${(e) => setC('nameRegex', e.target.value)} placeholder="^IMG_\\d+" /></label>
      <div class="row"><label class="fld">Older than (days)<input class="inp num" type="number" min="0" value=${c.olderThanDays || ''} onInput=${(e) => setC('olderThanDays', e.target.value)} /></label>
        <label class="fld">Larger than (MB)<input class="inp num" type="number" min="0" value=${c.largerThanMB || ''} onInput=${(e) => setC('largerThanMB', e.target.value)} /></label>
        <label class="fld">Smaller than (MB)<input class="inp num" type="number" min="0" value=${c.smallerThanMB || ''} onInput=${(e) => setC('smallerThanMB', e.target.value)} /></label></div>
    </div>
    <label class="fld mt">File types</label>
    <div class="chips">${CATS.map((cat) => { const on = (c.categories || []).includes(cat); return html`<span class=${'chip click' + (on ? ' on' : '')} onClick=${() => setC('categories', on ? c.categories.filter((x) => x !== cat) : [...(c.categories || []), cat])}>${cat === 'Unknown' ? 'Other' : cat}</span>`; })}</div>
    <div class="section-t">Move it to</div>
    <label class="fld">Folder (relative to the organised folder, or a full path like D:\\Footage\\{year})<input class="inp mono" value=${r.destination} onInput=${(e) => setR({ ...r, destination: e.target.value })} /></label>
    <p class="small muted">Tokens: <code>{category}</code> <code>{ext}</code> <code>{EXT}</code> <code>{year}</code> <code>{month}</code> <code>{monthname}</code> <code>{day}</code> <code>{date}</code> · Example result: <code>${example}</code></p>
    <${Toggle} label="Rule enabled" checked=${r.enabled} onChange=${(v) => setR({ ...r, enabled: v })} />
  </${Modal}>`;
}

function RulesTab() {
  const { data, reload } = useLoad(() => get('/api/organizer/rules'));
  const edit = async (rule) => { if (await openModal(RuleEditor, { rule })) reload(); };
  const remove = async (rule) => { if (await confirmBox({ title: 'Delete rule?', body: `“${rule.name}” will be removed. Files are not affected.`, confirmText: 'Delete', danger: true })) { await del('/api/organizer/rules/' + rule.id).catch(toastError); reload(); } };
  const toggle = async (rule, v) => { await post('/api/organizer/rules', { ...rule, enabled: v }).catch(toastError); reload(); };
  const describe = (c) => [c.extensions && c.extensions.length && 'ext: ' + c.extensions.join(', '), c.categories && c.categories.length && 'type: ' + c.categories.join(', '),
    c.nameContains && `name contains “${c.nameContains}”`, c.nameRegex && `pattern ${c.nameRegex}`, c.olderThanDays && `older than ${c.olderThanDays} days`,
    c.largerThanMB && `> ${c.largerThanMB} MB`, c.smallerThanMB && `< ${c.smallerThanMB} MB`].filter(Boolean).join(' · ') || 'any file';
  return html`<${Card} title="Organisation rules" sub="Used when organising by “My rules”. The first matching rule wins; files that match no rule are sorted by type."
    right=${html`<${Btn} kind="primary" icon="plus" onClick=${() => edit(null)}>New rule</${Btn}>`}>
    <${Table} rows=${data || []} empty=${html`<${Empty} icon="list" title="No rules yet" action=${html`<${Btn} icon="plus" onClick=${() => edit(null)}>Create a rule</${Btn}>`}>Example: send PDFs with “invoice” in the name to Finance\\{year}.</${Empty}>`}
      cols=${[
        { key: 'enabled', label: 'On', render: (r) => html`<${Toggle} checked=${r.enabled} onChange=${(v) => toggle(r, v)} />` },
        { key: 'priority', label: '#', cls: 'num' },
        { key: 'name', label: 'Name', render: (r) => html`<b>${r.name}</b>` },
        { key: 'conditions', label: 'When', sort: false, render: (r) => html`<span class="small muted">${describe(r.conditions)}</span>` },
        { key: 'destination', label: 'Move to', cls: 'path' },
        { label: '', cls: 'acts', render: (r) => html`<${Btn} size="sm" kind="ghost" onClick=${() => edit(r)}>Edit</${Btn}><${Btn} size="sm" kind="ghost" icon="trash-2" title="Delete" onClick=${() => remove(r)} />` },
      ]} />
  </${Card}>`;
}

function AutoTab({ ctx }) {
  const { data, reload } = useLoad(() => get('/api/organizer/schedules'));
  const [folder, setFolder] = useState(ctx.boot.known.downloads);
  const [interval, setInterval_] = useState(1440);
  const [busy, setBusy] = useState(false);
  const add = async () => {
    setBusy(true);
    try { await post('/api/organizer/schedules', { folder, intervalMinutes: Number(interval), enabled: true }); toast('Automatic organisation added.', 'ok'); reload(); }
    catch (e) { toastError(e); } finally { setBusy(false); }
  };
  const runNow = async (s) => { try { const j = await post(`/api/organizer/schedules/${s.id}/run`); toast('Running…'); setTimeout(reload, 1500); } catch (e) { toastError(e); } };
  const label = (m) => ({ 60: 'Every hour', 360: 'Every 6 hours', 1440: 'Daily', 10080: 'Weekly' }[m] || `Every ${m} min`);
  return html`
    <${Banner} kind="info" title="How automatic organisation stays safe">It only runs in folders the Safety Guard classes as personal (Level 3), only moves top-level files using your rules, skips anything still downloading, and records every run in History so you can undo it. It runs while Jarvis is open (or in the tray).</${Banner}>
    <${Card} title="Add a folder">
      <div class="row wrap"><label class="fld grow" style="min-width:300px">Folder<${PathField} value=${folder} onChange=${setFolder} /></label>
        <label class="fld">How often<select class="inp" value=${interval} onChange=${(e) => setInterval_(e.target.value)}><option value="60">Every hour</option><option value="360">Every 6 hours</option><option value="1440">Daily</option><option value="10080">Weekly</option></select></label>
        <div style="align-self:flex-end"><${Btn} kind="primary" icon="plus" busy=${busy} onClick=${add}>Add</${Btn}></div></div>
    </${Card}>
    <${Card} title="Scheduled folders">
      <${Table} rows=${data || []} empty=${html`<${Empty} icon="calendar-clock" title="Nothing scheduled">Add Downloads to keep it tidy automatically.</${Empty}>`}
        cols=${[
          { key: 'enabled', label: 'On', render: (s) => html`<${Toggle} checked=${s.enabled} onChange=${async (v) => { await post('/api/organizer/schedules', { ...s, enabled: v }).catch(toastError); reload(); }} />` },
          { key: 'folder', label: 'Folder', cls: 'path' },
          { key: 'intervalMinutes', label: 'Frequency', render: (s) => label(s.intervalMinutes) },
          { key: 'lastRunAt', label: 'Last run', render: (s) => ago(s.lastRunAt) },
          { key: 'lastResult', label: 'Result', render: (s) => html`<span class="small muted">${s.lastResult || '—'}</span>` },
          { label: '', cls: 'acts', render: (s) => html`<${Btn} size="sm" kind="ghost" icon="play" onClick=${() => runNow(s)}>Run now</${Btn}><${Btn} size="sm" kind="ghost" icon="trash-2" title="Remove" onClick=${async () => { await del('/api/organizer/schedules/' + s.id).catch(toastError); reload(); }} />` },
        ]} />
    </${Card}>`;
}

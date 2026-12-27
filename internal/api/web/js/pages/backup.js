import { html, os, useState, Page, Card, Btn, Icon, Banner, Empty, Table, PathField, Progress, StatusPill, Modal, openModal, confirmBox, useJob, useLoad, get, post, put, del, bytes, num, ago, when, toast, toastError, reveal, pickFolder, pickFiles, base } from '../core.js';

function RestoreDialog({ rec, close }) {
  const [mode, setMode] = useState('original');
  const [target, setTarget] = useState('');
  return html`<${Modal} title="Restore files" icon="archive" close=${close} footer=${html`<${Btn} onClick=${() => close()}>Cancel</${Btn}><${Btn} kind="primary" disabled=${mode === 'other' && !target} onClick=${() => close({ target: mode === 'other' ? target : '' })}>Restore</${Btn}>`}>
    <p>Restoring <b>${base(rec.path)}</b> (${num(rec.fileCount)} files).</p>
    <label class="chk mt-s"><input type="radio" checked=${mode === 'original'} onChange=${() => setMode('original')} /> To the original locations</label>
    <label class="chk mt-s"><input type="radio" checked=${mode === 'other'} onChange=${() => setMode('other')} /> To another folder</label>
    ${mode === 'other' && html`<div class="mt-s"><${PathField} value=${target} onChange=${setTarget} /></div>`}
    <${Banner} kind="info" title="Nothing is overwritten">Identical files are skipped. If a different file already exists, the backed-up copy is restored next to it as “name (restored)”.</${Banner}>
  </${Modal}>`;
}

export function Backup({ ctx }) {
  const { data, reload } = useLoad(() => get('/api/backup'));
  const [sources, setSources] = useState([]);
  const [name, setName] = useState('');
  const { job, busy, start, cancel } = useJob();
  const set = ctx.boot.settings;
  const appBackup = async () => { try { const r = await start(post('/api/backup/app')); toast(`Jarvis data backed up and verified (${bytes(r.size)}).`, 'ok'); reload(); } catch (e) { toastError(e); } };
  const filesBackup = async () => {
    try { const r = await start(post('/api/backup/files', { sources, name: name || 'Files' })); toast(`Backup ${r.status === 'verified' ? 'created and verified' : 'created'}: ${num(r.fileCount)} files, ${bytes(r.size)}.`, r.status === 'verified' ? 'ok' : 'warn', 8000); reload(); }
    catch (e) { toastError(e); }
  };
  const verify = async (r) => { try { const x = await start(post(`/api/backup/${r.id}/verify`)); toast(x.verifyResult, x.status === 'verified' ? 'ok' : 'bad', 8000); reload(); } catch (e) { toastError(e); } };
  const restore = async (r) => {
    if (r.kind === 'app') {
      const ok = await confirmBox({ title: 'Restore Jarvis data?', level: 2, confirmText: 'Restore', typed: 'RESTORE',
        body: html`<p>Jarvis's settings, history, inventory and recordings list will be replaced with the copy from <b>${when(r.createdAt)}</b>.</p><p class="muted">Your current data is saved first (as jarvis.db.before-restore-…), and your own files are not touched.</p>` });
      if (!ok) return;
      try { await start(post(`/api/backup/${r.id}/restore`, { confirm: true })); toast('Jarvis data restored. Reloading…', 'ok'); setTimeout(() => location.reload(), 1200); } catch (e) { toastError(e); }
      return;
    }
    const opt = await openModal(RestoreDialog, { rec: r });
    if (!opt) return;
    try { const x = await start(post(`/api/backup/${r.id}/restore`, opt)); toast(`Restored ${x.restored} file(s)${x.identical ? `, ${x.identical} already identical` : ''}${x.renamed ? `, ${x.renamed} saved as “(restored)”` : ''}${x.failed ? `, ${x.failed} failed` : ''}.`, x.failed ? 'warn' : 'ok', 9000); }
    catch (e) { toastError(e); }
  };
  const remove = async (r) => { if (await confirmBox({ title: 'Remove this backup?', body: os('The backup file is moved to the Recycle Bin and removed from this list.'), confirmText: 'Remove', danger: true })) { await del('/api/backup/' + r.id).catch(toastError); reload(); } };
  const checkFile = async () => { const p = await pickFiles('Choose a Jarvis backup (.zip) to check', false, [['Jarvis backup', '*.zip']]); if (!p.length) return; try { const r = await post('/api/backup/import', { path: p[0] }); toast(r.result, 'ok', 8000); } catch (e) { toastError(e); } };
  const setDir = async (v) => { try { const s = await get('/api/settings'); await put('/api/settings', { ...s, backupDir: v }); ctx.reloadBoot(); toast('Backup location saved.', 'ok', 2000); } catch (e) { toastError(e); } };
  return html`<${Page} title="Backup & Restore" sub="Back up Jarvis's own data and the folders that matter to you. Every backup is checked file-by-file (SHA-256) so you know it can be restored."
    actions=${html`<${Btn} icon="badge-check" onClick=${checkFile}>Check a backup file…</${Btn}>`}>
    <${Progress} job=${busy ? job : null} onCancel=${cancel} />
    <div class="grid g3">
      <${Card} title="Jarvis data" sub="settings, history, inventory, recordings list">
        <p class="small muted">Automatic every ${set.autoBackupDays || '—'} day(s), keeping the last ${set.backupKeep}. Jarvis also keeps 7 daily internal snapshots to repair its database if it's ever damaged.</p>
        <${Btn} kind="primary" icon="save" busy=${busy} onClick=${appBackup}>Back up now</${Btn}>
      </${Card}>
      <${Card} cls="span2" title="Files & folders">
        <ul class="list">${sources.map((s) => html`<li><${Icon} n="folder" cls="sm faint" /><span class="grow mono small ellip">${s}</span><${Btn} size="sm" kind="ghost" icon="x" onClick=${() => setSources(sources.filter((x) => x !== s))} /></li>`)}</ul>
        <div class="row wrap mt-s"><${Btn} size="sm" icon="folder" onClick=${async () => { const p = await pickFolder('Choose a folder to back up'); if (p) setSources([...sources, p]); }}>Add folder</${Btn}>
          <${Btn} size="sm" icon="file" onClick=${async () => { const p = await pickFiles('Choose files to back up', true); if (p.length) setSources([...sources, ...p]); }}>Add files</${Btn}>
          <input class="inp grow" placeholder="Backup name, e.g. Book 2 manuscripts" value=${name} onInput=${(e) => setName(e.target.value)} />
          <${Btn} kind="primary" icon="archive" disabled=${!sources.length || busy} onClick=${filesBackup}>Create backup</${Btn}></div>
        <label class="fld mt">Backups are saved in<${PathField} value=${set.backupDir} onChange=${setDir} /></label>
        <p class="tiny faint">Tip: choose a folder on another drive (or one synced to the cloud) so a failed disk doesn't take your backups with it. Windows system files are never included.</p>
      </${Card}>
    </div>
    <${Card} cls="mt" title="Your backups">
      <${Table} rows=${data || []} empty=${html`<${Empty} icon="archive" title="No backups yet">Create your first backup above.</${Empty}>`} cols=${[
        { key: 'createdAt', label: 'Created', render: (r) => when(r.createdAt) },
        { key: 'kind', label: 'Type', render: (r) => r.kind === 'app' ? html`<span class="pill info">Jarvis data</span>${r.notes === 'Automatic' ? html` <span class="pill">auto</span>` : ''}` : html`<span class="pill">Files</span>` },
        { key: 'notes', label: 'Contents', render: (r) => html`<span class="ellip" title=${(r.sources || []).join('\n')}>${r.kind === 'app' ? 'Database and settings' : (r.notes || (r.sources || []).map(base).join(', '))}</span>` },
        { key: 'fileCount', label: 'Files', cls: 'num', render: (r) => num(r.fileCount) },
        { key: 'size', label: 'Size', cls: 'num', render: (r) => bytes(r.size) },
        { key: 'status', label: 'Check', render: (r) => html`<${StatusPill} status=${r.exists ? r.status : 'missing'} />${r.verifiedAt ? html` <span class="tiny faint">${ago(r.verifiedAt)}</span>` : ''}` },
        { label: '', cls: 'acts', render: (r) => r.exists ? html`<${Btn} size="sm" kind="ghost" icon="badge-check" onClick=${() => verify(r)}>Verify</${Btn}><${Btn} size="sm" kind="ghost" icon="rotate-ccw" onClick=${() => restore(r)}>Restore</${Btn}>
          <${Btn} size="sm" kind="ghost" icon="folder-open" title="Show file" onClick=${() => reveal(r.path)} /><${Btn} size="sm" kind="ghost" icon="trash-2" title="Remove" onClick=${() => remove(r)} />` : html`<span class="faint small">file not found</span>` },
      ]} />
    </${Card}>
  </${Page}>`;
}

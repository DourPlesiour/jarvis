import { html, useState, useMemo, Page, Card, Btn, Icon, Banner, Empty, Table, Tabs, Toggle, Progress, StatusPill, confirmBox, useJob, useLoad, get, post, put, bytes, num, ago, when, day, toast, toastError, reveal } from '../core.js';

export function Inventory({ ctx }) {
  const [tab, setTab] = useState('installed');
  const [q, setQ] = useState('');
  const apps = useLoad(() => get('/api/inventory/apps'));
  const events = useLoad(() => get('/api/inventory/events'));
  const snaps = useLoad(() => get('/api/inventory/snapshots'));
  const [leftovers, setLeftovers] = useState(null);
  const [lastScan, setLastScan] = useState(null);
  const [store, setStore] = useState(ctx.boot.settings.includeStoreApps);
  const { job, busy, start, cancel } = useJob();
  const scan = async () => {
    try {
      const r = await start(post('/api/inventory/scan'));
      setLastScan(r);
      toast(r.baseline ? `Baseline recorded: ${num(r.total)} apps. Future scans will show what changes.` : `Scan complete: ${r.added} new, ${r.removed} removed, ${r.changed} updated.`, 'ok', 8000);
      apps.reload(); events.reload(); snaps.reload();
    } catch (e) { toastError(e); }
  };
  const findLeftovers = async () => { try { setLeftovers(await start(post('/api/inventory/leftovers'))); setTab('leftovers'); } catch (e) { toastError(e); } };
  const setStoreOpt = async (v) => { setStore(v); try { const s = await get('/api/settings'); await put('/api/settings', { ...s, includeStoreApps: v }); } catch (e) { toastError(e); } };
  const uninstall = async (a) => {
    const ok = await confirmBox({ title: `Uninstall ${a.name}?`, confirmText: 'Open official uninstaller', level: 2,
      body: html`<p>Jarvis will launch <b>${a.name}</b>'s own uninstaller (the same one Windows Settings uses). Follow its steps; Windows may ask for permission.</p><p class="muted">Jarvis never deletes program files itself. Run a new scan afterwards to record the change.</p>` });
    if (!ok) return;
    try { await post('/api/inventory/uninstall', { id: a.id }); toast('Uninstaller launched.', 'ok'); } catch (e) { toastError(e); }
  };
  const ql = q.toLowerCase();
  const list = (apps.data || []).filter((a) => !ql || (a.name + ' ' + a.publisher).toLowerCase().includes(ql));
  const installed = list.filter((a) => a.status === 'installed');
  const removed = list.filter((a) => a.status === 'removed');
  const evs = (events.data || []).filter((e) => !ql || e.appName.toLowerCase().includes(ql));
  const latest = snaps.data && snaps.data[0];
  return html`<${Page} title="PC Inventory" sub="A local record of the software on this PC — what's installed, what changed and when, with the evidence for every change."
    actions=${html`<${Toggle} label="Include Microsoft Store apps" checked=${store} onChange=${setStoreOpt} /><${Btn} icon="scan-search" onClick=${findLeftovers} busy=${busy && job && job.kind === 'leftovers'}>Find leftovers</${Btn}><${Btn} kind="primary" icon="refresh-cw" busy=${busy && job && job.kind === 'inventory'} onClick=${scan}>Scan now</${Btn}>`}>
    <${Progress} job=${busy ? job : null} onCancel=${cancel} />
    ${lastScan && (lastScan.warnings || []).length > 0 && html`<${Banner} kind="warn" title="Scan notes">${lastScan.warnings.join(' ')}</${Banner}>`}
    <${Banner} kind="info" title="Confirmed vs inferred">
      <b>Confirmed</b> = recorded by Windows (installed-apps list, Windows Installer log). <b>Inferred</b> = Jarvis's estimate (e.g. leftover folders). An app is only reported as uninstalled when its Windows entry disappears between two scans.</${Banner}>
    <div class="row mb"><input class="inp" style="width:280px" placeholder="Filter by name or publisher" value=${q} onInput=${(e) => setQ(e.target.value)} />
      <span class="muted small">${latest ? `Last scan ${ago(latest.takenAt)} · ${num(latest.appCount)} apps` : 'Not scanned yet'}</span></div>
    <${Tabs} value=${tab} onChange=${setTab} tabs=${[
      { id: 'installed', label: 'Installed', count: installed.length }, { id: 'history', label: 'Change history', count: evs.length },
      { id: 'removed', label: 'Uninstalled', count: removed.length }, { id: 'leftovers', label: 'Leftovers', count: leftovers ? leftovers.length : null }, { id: 'snapshots', label: 'Scans' }]} />
    ${tab === 'installed' && html`<${Table} tall rows=${installed} empty=${html`<${Empty} icon="package" title="No apps recorded yet" action=${html`<${Btn} kind="primary" onClick=${scan}>Scan now</${Btn}>`}>The first scan records a baseline of everything installed.</${Empty}>`}
      cols=${[
        { key: 'name', label: 'Application', render: (a) => html`<b>${a.name}</b>` },
        { key: 'version', label: 'Version' },
        { key: 'publisher', label: 'Publisher', render: (a) => html`<span class="muted">${a.publisher}</span>` },
        { key: 'installDate', label: 'Installed', render: (a) => a.installDate || html`<span class="faint" title="Windows doesn't record an install date for this app">unknown</span>` },
        { key: 'sizeKb', label: 'Size', cls: 'num', desc: true, render: (a) => a.sizeKb ? bytes(a.sizeKb * 1024) : '—' },
        { key: 'source', label: 'Source', render: (a) => html`<span class="small muted">${a.source}</span>` },
        { key: 'firstSeen', label: 'First seen', render: (a) => a.baseline ? html`<span class="faint small" title="Present when Jarvis first scanned">baseline</span>` : day(a.firstSeen) },
        { label: '', cls: 'acts', render: (a) => html`${a.installLocation && a.locationExists && html`<${Btn} size="sm" kind="ghost" icon="folder-open" title=${a.installLocation} onClick=${() => reveal(a.installLocation)} />`}
          <${Btn} size="sm" kind="ghost" icon="trash-2" title="Uninstall (official uninstaller)" onClick=${() => uninstall(a)} />` },
      ]} />`}
    ${tab === 'history' && html`<${Table} tall rows=${evs} empty=${html`<${Empty} icon="history" title="No changes recorded yet">Changes appear after your second scan. Windows Installer history is imported on every scan.</${Empty}>`}
      cols=${[
        { key: 'when', label: 'When', sortVal: (e) => e.occurredAt || e.detectedAt, render: (e) => html`${e.occurredAt ? html`<span title="Recorded by Windows">${e.occurredAt}</span>` : html`<span title="When Jarvis detected it">detected ${when(e.detectedAt)}</span>`}` },
        { key: 'event', label: 'Event', render: (e) => html`<span class=${'pill ' + (e.event === 'uninstalled' ? 'bad' : e.event === 'installed' ? 'ok' : 'info')}>${e.event.replace('_', ' ')}</span>` },
        { key: 'appName', label: 'Application', render: (e) => html`<b>${e.appName}</b>${e.oldValue || e.newValue ? html` <span class="faint small">${e.oldValue}${e.oldValue && e.newValue ? ' → ' : ''}${e.newValue}</span>` : ''}` },
        { key: 'confidence', label: 'Confidence', render: (e) => html`<${StatusPill} status=${e.confidence} />` },
        { key: 'evidence', label: 'Evidence', render: (e) => html`<span class="small muted">${e.evidence}</span><br /><span class="tiny faint">${e.source}</span>` },
      ]} />`}
    ${tab === 'removed' && html`<${Table} tall rows=${removed} empty=${html`<${Empty} icon="circle-check" title="No uninstalls detected">When an app's Windows entry disappears between scans, it's listed here.</${Empty}>`}
      cols=${[
        { key: 'name', label: 'Application', render: (a) => html`<b>${a.name}</b>` }, { key: 'version', label: 'Last version' }, { key: 'publisher', label: 'Publisher' },
        { key: 'lastSeen', label: 'Last seen installed', render: (a) => when(a.lastSeen) },
        { key: 'removedAt', label: 'Removal detected', render: (a) => when(a.removedAt) },
        { key: 'installLocation', label: 'Folder', render: (a) => a.installLocation ? (a.locationExists ? html`<span class="pill warn" title=${a.installLocation}>still exists</span> <${Btn} size="sm" kind="ghost" icon="folder-open" onClick=${() => reveal(a.installLocation)} />` : html`<span class="pill ok">removed</span>`) : '—' },
      ]} />`}
    ${tab === 'leftovers' && (leftovers ? html`<${Banner} kind="warn" title="Review before removing anything">These folders don't match any installed app. “Likely” means Jarvis saw the related app being uninstalled; “possible” is a name-based guess. Remove them from the Cleanup Center (Software leftovers) if you're sure.</${Banner}>
      <${Table} tall rows=${leftovers} rowKey=${(l) => l.path} empty=${html`<${Empty} icon="circle-check" title="No leftovers found" />`} cols=${[
        { key: 'path', label: 'Folder', cls: 'path' },
        { key: 'confidence', label: 'Confidence', render: (l) => html`<${StatusPill} status=${l.confidence} /> <span class="pill">inferred</span>` },
        { key: 'size', label: 'Size', cls: 'num', desc: true, render: (l) => (l.truncated ? '≥ ' : '') + bytes(l.size) },
        { key: 'files', label: 'Files', cls: 'num', render: (l) => num(l.files) },
        { key: 'modified', label: 'Last changed', render: (l) => day(l.modified) },
        { key: 'reason', label: 'Why', render: (l) => html`<span class="small muted">${l.reason}</span>` },
        { label: '', cls: 'acts', render: (l) => html`<${Btn} size="sm" kind="ghost" icon="folder-open" onClick=${() => reveal(l.path)} />` },
      ]} />` : html`<${Card}><${Empty} icon="scan-search" title="Look for leftovers" action=${html`<${Btn} kind="primary" onClick=${findLeftovers}>Find leftovers</${Btn}>`}>Checks Program Files, ProgramData and AppData for folders no installed app claims. Read-only.</${Empty}></${Card}>`)}
    ${tab === 'snapshots' && html`<${Table} rows=${snaps.data || []} rowKey=${(s) => s.takenAt} cols=${[
      { key: 'takenAt', label: 'Scan', render: (s) => when(s.takenAt) }, { key: 'appCount', label: 'Apps', cls: 'num' },
      { key: 'added', label: 'New', cls: 'num' }, { key: 'removed', label: 'Removed', cls: 'num' }, { key: 'changed', label: 'Updated', cls: 'num' },
      { key: 'baseline', label: '', render: (s) => s.baseline ? html`<span class="pill info">baseline</span>` : '' }]} />`}
  </${Page}>`;
}

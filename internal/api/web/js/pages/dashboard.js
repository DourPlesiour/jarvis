import { html, useEffect, Page, Card, Btn, Icon, Bar, Stat, Spark, Empty, Loading, ErrorBox, StatusPill, useLoad, get, post, bytes, num, pct, ago, when, uptime, duration, toast, toastError, undoOperation } from '../core.js';

const catLabel = { temp: 'Temporary files', cache: 'App caches', drivejunk: 'Junk on other drives', downloads: 'Old downloads', duplicates: 'Duplicates', large: 'Large files', old: 'Old files', empty: 'Empty folders', leftovers: 'Software leftovers', recyclebin: 'Recycle Bin' };

export function Dashboard({ ctx }) {
  const { data: d, err, loading, reload } = useLoad(() => get('/api/dashboard'));
  useEffect(() => { const t = setInterval(reload, 30000); return () => clearInterval(t); }, []);
  if (err) return html`<${ErrorBox} err=${err} retry=${reload} />`;
  if (!d) return html`<${Loading} />`;
  const sys = d.system || {};
  const sysDrive = (d.drives || []).find((x) => x.system) || (d.drives || [])[0];
  const cleanup = d.cleanup ? (d.cleanup.summaries || []) : null;
  const savings = cleanup ? cleanup.reduce((a, s) => a + (s.category === 'leftovers' ? 0 : s.savings), 0) : null;
  const pluginHosts = Object.entries((d.plugins && d.plugins.byHost) || {}).sort((a, b) => b[1] - a[1]);
  const maxHost = pluginHosts.length ? pluginHosts[0][1] : 1;
  const nav = ctx.nav;
  return html`<${Page} title="Dashboard" sub=${'Good to see you. Here’s how your PC is doing' + (sys.computerName ? ' — ' + sys.computerName : '') + '.'}
    actions=${html`<${Btn} icon="refresh-cw" onClick=${reload} busy=${loading}>Refresh</${Btn}>`}>
    <div class="grid g6">
      <${Stat} icon="hard-drive" k=${'Drive ' + (sysDrive ? sysDrive.root.replace(/\\$/, '') : '')} v=${sysDrive ? pct(sysDrive.percent) : '—'} s=${sysDrive ? bytes(sysDrive.free) + ' free of ' + bytes(sysDrive.total) : ''} />
      <${Stat} icon="package" k="Installed apps" v=${d.apps.count ? num(d.apps.count) : '—'} s=${d.apps.lastScan ? 'Scanned ' + ago(d.apps.lastScan.takenAt) : 'Not scanned yet'} />
      <${Stat} icon="puzzle" k="Creative plug-ins" v=${d.plugins.scan ? num(d.plugins.total) : '—'} s=${d.plugins.scan ? (d.plugins.scan.duplicates ? d.plugins.scan.duplicates + ' duplicate installs' : 'No duplicates') : 'Not scanned yet'} />
      <${Stat} icon="sparkles" k="Cleanup potential" v=${savings != null ? bytes(savings) : '—'} s=${d.cleanup ? 'From scan ' + ago(d.cleanup.finishedAt) : 'Run a cleanup scan'} />
      <${Stat} icon="activity" k="This week" v=${num(d.week.files)} s=${num(d.week.operations) + ' file operations'} />
      <${Stat} icon="wifi" k="Phone transfers" v=${num(d.transfers.week)} s=${bytes(d.transfers.weekBytes) + ' this week'} />
    </div>

    <div class="grid g3 mt">
      <${Card} title="Storage" right=${html`<a onClick=${() => nav('storage')}>Analyse</a>`}>
        ${(d.drives || []).filter((x) => x.ready).map((x) => html`<div class="mb">
          <div class="row small"><b>${x.root}</b><span class="muted ellip">${x.label || x.type}</span><span class="grow"></span><span class="muted">${bytes(x.free)} free</span></div>
          <${Bar} value=${x.percent} kind=${x.percent > 90 ? 'bad' : x.percent > 80 ? 'warn' : ''} />
          ${x.history && x.history.length > 1 && html`<${Spark} points=${x.history.map((p) => p.total - p.free)} />`}</div>`)}
      </${Card}>
      <${Card} title="PC health">
        <dl class="kv"><dt>System</dt><dd>${sys.os || '—'}</dd><dt>Memory</dt><dd>${sys.memTotal ? `${pct(sys.memLoad)} in use (${bytes(sys.memTotal - sys.memAvail)} of ${bytes(sys.memTotal)})` : '—'}</dd>
          <dt>Processor</dt><dd>${sys.cpuCount} cores${sys.cpuPercent ? ' · ' + pct(sys.cpuPercent) + ' busy' : ''}</dd><dt>Up time</dt><dd>${uptime(sys.uptimeSec || 0)}</dd>
          <dt>Recycle Bin</dt><dd>${d.recycleBin ? `${num(d.recycleBin.items)} items · ${bytes(d.recycleBin.bytes)}` : '—'}</dd>
          <dt>Quarantine</dt><dd>${d.quarantine.batches ? `${d.quarantine.batches} batch(es) · ${bytes(d.quarantine.bytes)}` : 'Empty'}</dd>
          <dt>Last backup</dt><dd>${d.lastBackup ? html`${ago(d.lastBackup.createdAt)} <${StatusPill} status=${d.lastBackup.status} />` : html`<a onClick=${() => nav('backup')}>None yet — back up now</a>`}</dd></dl>
        ${(d.health || []).length > 0 && html`<hr class="sep" /><ul class="list">${d.health.map((h) => html`<li><${Icon} n=${h.level === 'error' ? 'octagon-x' : h.level === 'warning' ? 'triangle-alert' : 'info'} cls=${'sm ' + (h.level === 'error' ? 'bad' : h.level === 'warning' ? 'warn' : '')} /><span class="small">${h.text}</span></li>`)}</ul>`}
      </${Card}>
      <${Card} title="Cleanup recommendations" right=${html`<a onClick=${() => nav('cleanup')}>Open Cleanup</a>`}>
        ${cleanup ? html`<ul class="list">${cleanup.filter((s) => s.count > 0).map((s) => html`<li><span class="grow">${catLabel[s.category] || s.category}</span><span class="muted small">${num(s.count)}</span><b class="small">${bytes(s.savings)}</b></li>`)}</ul>
          ${cleanup.every((s) => !s.count) && html`<p class="muted">Nothing to clean up — nice.</p>`}`
          : html`<${Empty} icon="sparkles" title="No scan yet" action=${html`<${Btn} kind="primary" onClick=${() => nav('cleanup')}>Scan for cleanup</${Btn}>`}>Find temporary files, duplicates and old downloads.</${Empty}>`}
      </${Card}>
    </div>

    <div class="grid g3 mt">
      <${Card} cls="span2" title="Recent activity" right=${html`<a onClick=${() => nav('history')}>All history</a>`}>
        ${d.recentOps && d.recentOps.length ? html`<ul class="list">${d.recentOps.map((o) => html`<li>
          <${Icon} n=${{ organize: 'folder-tree', rename: 'text-cursor-input', cleanup: 'sparkles', restore: 'archive', undo: 'undo-2' }[o.kind] || 'activity'} cls="sm faint" />
          <span class="grow ellip">${o.title}</span>${o.source === 'scheduled' && html`<span class="pill">auto</span>`}<${StatusPill} status=${o.status} />
          <span class="faint small nowrap">${ago(o.createdAt)}</span>
          ${o.undoable && !o.undoneAt && o.status !== 'running' && html`<${Btn} size="sm" kind="ghost" icon="undo-2" onClick=${() => undoOperation(o, reload)}>Undo</${Btn}>`}</li>`)}</ul>`
          : html`<p class="muted">No file operations yet. Organise, rename or clean up files and they'll appear here with an undo button.</p>`}
      </${Card}>
      <${Card} title="Quick launch" right=${html`<a onClick=${() => nav('launcher')}>Manage</a>`}>
        ${d.launcher && d.launcher.length ? html`<div class="col">${d.launcher.slice(0, 8).map((it) => html`<button class="btn" style="justify-content:flex-start" onClick=${() => post(`/api/launcher/${it.id}/launch`).then(() => toast('Opened ' + it.name, 'ok', 2500)).catch(toastError)}>
          <${Icon} n=${{ app: 'rocket', folder: 'folder', project: 'video', url: 'link-2' }[it.kind] || 'file'} cls="sm" /><span class="ellip">${it.name}</span></button>`)}</div>`
          : html`<p class="muted">Add your favourite apps, folders and projects for one-click access.</p><${Btn} onClick=${() => nav('launcher')} icon="plus">Add shortcuts</${Btn}>`}
      </${Card}>
    </div>

    <div class="grid g3 mt">
      <${Card} title="Software changes" right=${html`<a onClick=${() => nav('inventory')}>Inventory</a>`}>
        ${!d.apps.lastScan ? html`<${Empty} icon="package" title="Not scanned yet" action=${html`<${Btn} kind="primary" onClick=${() => post('/api/inventory/scan').then(() => { toast('Inventory scan started', 'info'); nav('inventory'); })}>Scan installed apps</${Btn}>`}>Jarvis records installs and uninstalls from the first scan onwards.</${Empty}>`
          : html`<div class="section-t" style="margin-top:0">Recently installed</div>
          ${(d.recentInstalled || []).length ? html`<ul class="list">${d.recentInstalled.map((e) => html`<li><span class="grow ellip">${e.appName}</span><span class="faint small">${e.occurredAt || ago(e.detectedAt)}</span></li>`)}</ul>` : html`<p class="muted small">No new installs detected since the first scan.</p>`}
          <div class="section-t">Recently uninstalled</div>
          ${(d.recentRemoved || []).length ? html`<ul class="list">${d.recentRemoved.map((e) => html`<li><span class="grow ellip">${e.appName}</span><span class="pill ok" title=${e.evidence}>confirmed</span><span class="faint small">${ago(e.detectedAt)}</span></li>`)}</ul>` : html`<p class="muted small">No uninstalls detected.</p>`}`}
      </${Card}>
      <${Card} title="Creative plug-ins" right=${html`<a onClick=${() => nav('plugins')}>Plugin Manager</a>`}>
        ${pluginHosts.length ? pluginHosts.slice(0, 8).map(([h, n]) => html`<div class="mb"><div class="row small"><span class="grow ellip">${h}</span><b>${n}</b></div><${Bar} value=${n} max=${maxHost} /></div>`)
          : html`<${Empty} icon="puzzle" title="No plug-in scan yet" action=${html`<${Btn} onClick=${() => nav('plugins')}>Scan plug-ins</${Btn}>`}>After Effects, Premiere Pro, DaVinci Resolve, OFX and more.</${Empty}>`}
      </${Card}>
      <${Card} title="Voice recordings & transfers" right=${html`<a onClick=${() => nav('transfer')}>Wireless Transfer</a>`}>
        ${d.transfers.active && d.transfers.active.state !== 'ended' && html`<div class="banner info"><${Icon} n="smartphone" /><div class="grow small">Session ${d.transfers.active.state === 'active' ? 'connected — ' + d.transfers.active.device : 'waiting for your phone'}</div></div>`}
        ${(d.recordings || []).length ? html`<ul class="list">${d.recordings.map((r) => html`<li><${Icon} n="mic" cls="sm faint" /><span class="grow ellip" title=${r.path}>${r.name}</span><span class="faint small">${duration(r.durationMs)}</span><span class="faint small">${ago(r.createdAt)}</span></li>`)}</ul>`
          : html`<p class="muted">Record voice-overs on your phone and they land here — no app needed.</p><${Btn} icon="qr-code" onClick=${() => nav('transfer')}>Connect phone</${Btn}>`}
      </${Card}>
    </div>
  </${Page}>`;
}

import { html, isMac, os, useState, useEffect, Loading, Page, Card, Btn, Icon, Banner, Toggle, PathField, Seg, confirmBox, useLoad, get, post, put, toast, toastError, reveal, pickFolder, ago, sound, setSound, setCalm } from '../core.js';

export function Settings({ ctx }) {
  const [s, setS] = useState(null);
  const [dirty, setDirty] = useState(false);
  const [db, setDb] = useState(null);
  const [busy, setBusy] = useState(false);
  const [net, setNet] = useState(null);
  useEffect(() => { get('/api/settings').then(setS).catch(toastError); get('/api/db/check').then(setDb).catch(() => {}); get('/api/privacy/log').then(setNet).catch(() => {}); }, []);
  if (!s) return html`<${Loading} />`;
  const u = (k, v) => { setS({ ...s, [k]: v }); setDirty(true); if (k === 'theme') ctx.applyTheme(v); };
  const n = (k) => (e) => u(k, Number(e.target.value));
  const save = async () => {
    setBusy(true);
    try { const r = await put('/api/settings', s); setS(r); setDirty(false); toast('Settings saved.', 'ok', 2500); ctx.reloadBoot(); } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  const startWin = async (v) => { try { const r = await post('/api/app/startwithwindows', { enabled: v }); setS({ ...s, startWithWindows: r.startWithWindows }); } catch (e) { toastError(e); } };
  const reset = async () => { if (await confirmBox({ title: 'Reset all settings?', body: 'Settings return to their defaults. Your history, rules, backups and files are not affected.', confirmText: 'Reset' })) { try { setS(await post('/api/settings/reset')); ctx.reloadBoot(); toast('Settings reset.', 'ok'); } catch (e) { toastError(e); } } };
  const b = ctx.boot;
  const quit = async () => { if (await confirmBox({ title: 'Quit Jarvis?', body: 'Automatic organisation, reminders and backups stop until you open it again.', confirmText: 'Quit' })) post('/api/app/quit').then(() => { document.body.innerHTML = '<p style="padding:40px">Jarvis has stopped. You can close this window.</p>'; }).catch(toastError); };
  return html`<${Page} title="Settings" actions=${html`<${Btn} kind="ghost" onClick=${reset}>Reset to defaults</${Btn}><${Btn} kind="primary" icon="save" disabled=${!dirty} busy=${busy} onClick=${save}>Save changes</${Btn}>`}>
    <div class="grid g2">
      <${Card} title="Look and sound">
        <div class="row"><span class="grow">Theme</span><${Seg} value=${s.theme} onChange=${(v) => u('theme', v)} options=${[{ id: 'system', label: os('Follow Windows') }, { id: 'light', label: 'Light' }, { id: 'dark', label: 'Dark' }]} /></div>
        <hr class="sep" /><${Toggle} label="Smooth animations" checked=${!s.calm} onChange=${(v) => { u('calm', !v); setCalm(!v); }} />
        <hr class="sep" /><${Toggle} label="Play soft sounds for messages and breaks" checked=${s.alerts.sounds} onChange=${(v) => { const a = { ...s.alerts, sounds: v }; u('alerts', a); setSound(a); }} />
        <div class="row mt"><${Icon} n="volume-2" cls="faint" /><input class="grow" type="range" min="1" max="100" aria-label="Volume" disabled=${!s.alerts.sounds} value=${s.alerts.volume} onInput=${(e) => { const a = { ...s.alerts, volume: Number(e.target.value) }; u('alerts', a); setSound(a); }} /><${Btn} size="sm" disabled=${!s.alerts.sounds} onClick=${() => sound('ok')}>Try it</${Btn}></div>
        <p class="small muted mt">Eye breaks and reminders are in <a onClick=${() => ctx.nav('breaks')}>Tools, Breaks</a>.</p>
      </${Card}>
      <${Card} title=${isMac ? 'Start-up' : 'Start-up & system tray'}>
        <div class="col"><${Toggle} label="Start Jarvis when I sign in to Windows" checked=${s.startWithWindows} onChange=${startWin} />
          ${isMac ? html`<p class="tiny faint">Jarvis keeps working in the background after you close its window. Open Jarvis again to bring the window back.</p>
          <div class="row"><${Btn} icon="log-out" onClick=${quit}>Quit Jarvis</${Btn}></div>` : html`<${Toggle} label="Show Jarvis in the system tray" checked=${s.trayEnabled} onChange=${(v) => u('trayEnabled', v)} />
          <${Toggle} label="Closing the window keeps Jarvis running in the tray" checked=${s.closeToTray} disabled=${!s.trayEnabled} onChange=${(v) => u('closeToTray', v)} />
          <p class="tiny faint">Tray and close-to-tray changes apply the next time Jarvis starts. Automatic organisation and backups only run while Jarvis is open or in the tray.</p>`}</div>
      </${Card}>
      <${Card} title="Folders">
        <div class="col">
          <label class="fld">Default folder to organise<${PathField} value=${s.organizerDefaultFolder} onChange=${(v) => u('organizerDefaultFolder', v)} /></label>
          <label class="fld">Files received from your phone<${PathField} value=${s.transferDir} onChange=${(v) => u('transferDir', v)} /></label>
          <label class="fld">Voice recordings<${PathField} value=${s.recordingsDir} onChange=${(v) => u('recordingsDir', v)} /></label>
          <label class="fld">Backups<${PathField} value=${s.backupDir} onChange=${(v) => u('backupDir', v)} /></label>
          <label class="fld">Quarantine<${PathField} value=${s.quarantineDir} onChange=${(v) => u('quarantineDir', v)} /></label>
        </div>
      </${Card}>
      <${Card} title="Cleanup">
        <div class="grid g2">
          <label class="fld">Large files from (MB)<input class="inp" type="number" min="1" value=${s.largeFileMB} onInput=${n('largeFileMB')} /></label>
          <label class="fld">Old files after (days)<input class="inp" type="number" min="1" value=${s.oldFileDays} onInput=${n('oldFileDays')} /></label>
          <label class="fld">Old installers after (days)<input class="inp" type="number" min="1" value=${s.installerAgeDays} onInput=${n('installerAgeDays')} /></label>
          <label class="fld">Temp files unused for (hours)<input class="inp" type="number" min="1" value=${s.tempAgeHours} onInput=${n('tempAgeHours')} /></label>
          <label class="fld">Ignore duplicates smaller than (bytes)<input class="inp" type="number" min="1" value=${s.duplicateMinBytes} onInput=${n('duplicateMinBytes')} /></label>
        </div>
        <div class="section-t">Folders scanned for duplicates, large, old and empty items</div>
        <ul class="list">${(s.cleanupRoots || []).map((r) => html`<li><span class="grow mono small ellip">${r}</span><${Btn} size="sm" kind="ghost" icon="x" onClick=${() => u('cleanupRoots', s.cleanupRoots.filter((x) => x !== r))} /></li>`)}</ul>
        <${Btn} size="sm" icon="plus" onClick=${async () => { const p = await pickFolder('Add a folder'); if (p) u('cleanupRoots', [...(s.cleanupRoots || []), p]); }}>Add folder</${Btn}>
      </${Card}>
      <${Card} title="Wireless Transfer & voice recorder">
        <div class="grid g2">
          <label class="fld">Port<input class="inp" type="number" min="1024" max="65535" value=${s.transferPort} onInput=${n('transferPort')} /></label>
          <label class="fld">Largest file (GB)<input class="inp" type="number" min="1" max="64" value=${s.transferMaxFileGB} onInput=${n('transferMaxFileGB')} /></label>
          <label class="fld">End session after idle (minutes)<input class="inp" type="number" min="1" max="240" value=${s.transferIdleMinutes} onInput=${n('transferIdleMinutes')} /></label>
          <label class="fld">Longest session (minutes)<input class="inp" type="number" min="5" max="720" value=${s.transferMaxMinutes} onInput=${n('transferMaxMinutes')} /></label>
          <label class="fld">WAV bit depth<select class="inp" value=${s.recordingWavBitDepth} onChange=${n('recordingWavBitDepth')}><option value="24">24-bit (recommended)</option><option value="16">16-bit</option></select></label>
          <label class="fld">Recording file name<input class="inp" value=${s.recordingNamePattern} onInput=${(e) => u('recordingNamePattern', e.target.value)} /></label>
        </div>
        <p class="tiny faint">Name tokens: {date} {time} {datetime}. The take name typed on the phone is added at the end.</p>
        <${Toggle} label="Ask on this PC before accepting files from the phone" checked=${s.transferConfirm} onChange=${(v) => u('transferConfirm', v)} />
      </${Card}>
      <${Card} title="Privacy">
        <${Toggle} label="Offline mode: never use the internet" checked=${s.offlineMode} onChange=${(v) => u('offlineMode', v)} />
        <p class="small muted mt-s">Jarvis has no account, no cloud and no tracking. It goes online for one thing only: downloading public exchange rates for Finance. Nothing about you is sent. Wireless Transfer stays inside your own Wi-Fi.</p>
        <div class="section-t">Every internet request Jarvis made</div>
        ${net && net.length ? html`<ul class="list">${net.slice(0, 8).map((x) => html`<li><span class="grow ellip">${x.host}</span><span class="muted small ellip">${x.purpose}</span><span class=${'pill ' + (x.result === 'ok' ? 'ok' : 'warn')} title=${x.result}>${x.result === 'ok' ? 'ok' : 'failed'}</span><span class="faint small nowrap">${ago(x.at)}</span></li>`)}</ul>` : html`<p class="small muted">None so far.</p>`}
      </${Card}>
      <${Card} title="Data & history">
        <div class="grid g2">
          <label class="fld">Keep history for (days)<input class="inp" type="number" min="0" value=${s.historyRetainDays} onInput=${n('historyRetainDays')} /></label>
          <label class="fld">Automatic backup every (days, 0 = off)<input class="inp" type="number" min="0" value=${s.autoBackupDays} onInput=${n('autoBackupDays')} /></label>
          <label class="fld">Keep automatic backups<input class="inp" type="number" min="1" value=${s.backupKeep} onInput=${n('backupKeep')} /></label>
          <label class="fld">Record drive usage every (hours)<input class="inp" type="number" min="1" value=${s.storageSnapshotHours} onInput=${n('storageSnapshotHours')} /></label>
        </div>
        <${Toggle} label="Include Microsoft Store apps in the inventory" checked=${s.includeStoreApps} onChange=${(v) => u('includeStoreApps', v)} />
        <hr class="sep" />
        <dl class="kv"><dt>Database</dt><dd class="mono small">${db ? db.path : '…'}</dd><dt>Schema</dt><dd>v${db ? db.schema : '…'}</dd>
          <dt>Integrity</dt><dd>${db ? html`<span class=${'pill ' + (db.result === 'ok' ? 'ok' : 'bad')}>${db.result === 'ok' ? 'healthy' : db.result}</span>` : '…'}</dd></dl>
        <div class="row wrap mt-s"><${Btn} size="sm" icon="badge-check" onClick=${() => get('/api/db/check').then((r) => { setDb(r); toast('Integrity check: ' + r.result, r.result === 'ok' ? 'ok' : 'bad'); }).catch(toastError)}>Check now</${Btn}>
          <${Btn} size="sm" icon="save" onClick=${() => post('/api/db/snapshot').then(() => toast('Database snapshot saved.', 'ok')).catch(toastError)}>Snapshot now</${Btn}>
          <${Btn} size="sm" icon="folder-open" onClick=${() => reveal(b.paths.dataDir)}>Open data folder</${Btn}><${Btn} size="sm" icon="file-text" onClick=${() => reveal(b.paths.logDir)}>Open logs</${Btn}></div>
      </${Card}>
      <${Card} title="About">
        <dl class="kv"><dt>Version</dt><dd>Jarvis ${b.version}</dd><dt>File types recognised</dt><dd>${b.extensions}</dd><dt>Running as</dt><dd>${b.isAdmin ? 'Administrator' : 'Standard user (recommended)'}</dd></dl>
      </${Card}>
    </div>
  </${Page}>`;
}

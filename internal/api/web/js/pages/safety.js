import { html, useState, Page, Card, Btn, Icon, Banner, Empty, Table, PathField, LevelPill, Toggle, confirmBox, useLoad, get, post, del, toast, toastError } from '../core.js';

export function Safety({ ctx }) {
  const { data, reload } = useLoad(() => get('/api/safety'));
  const [probe, setProbe] = useState('');
  const [verdict, setVerdict] = useState(null);
  const [rule, setRule] = useState({ path: '', level: 1, note: '' });
  const [excl, setExcl] = useState('');
  const [personal, setPersonal] = useState('');
  const check = async (p) => { setProbe(p); if (!p) return; try { const [v] = await post('/api/safety/classify', { paths: [p] }); setVerdict(v); } catch (e) { toastError(e); } };
  const setLock = async (on) => {
    if (!on) {
      const ok = await confirmBox({ title: 'Turn off the Permanent Safety Lock?', danger: true, confirmText: 'Turn off until restart', typed: 'UNLOCK',
        body: html`<p>With the lock off you can remove protections you added yourself, and Level 2 (program) items need a simpler confirmation.</p>
          <p><b>Critical Windows files (Level 1) stay protected no matter what.</b> The lock switches itself back on the next time Jarvis starts.</p>` });
      if (!ok) return;
      try { await post('/api/safety/lock', { enabled: false, confirm: 'UNLOCK' }); } catch (e) { return toastError(e); }
    } else { await post('/api/safety/lock', { enabled: true }).catch(toastError); }
    reload(); ctx.reloadBoot();
  };
  const addRule = async () => { try { await post('/api/safety/rule', { ...rule, level: Number(rule.level) }); toast('Protection added.', 'ok'); setRule({ path: '', level: 1, note: '' }); reload(); } catch (e) { toastError(e); } };
  const addExcl = async () => { try { await post('/api/safety/exclusion', { path: excl }); setExcl(''); reload(); } catch (e) { toastError(e); } };
  const markPersonal = async (p, remove) => { try { await post('/api/safety/personal', { path: p, remove }); setPersonal(''); reload(); ctx.reloadBoot(); } catch (e) { toastError(e); } };
  const lock = data ? data.lock : true;
  return html`<${Page} title="Windows Safety Guard" sub="Every path is classified before Jarvis touches it, and checked again at the moment an action runs.">
    <div class="levels">
      <div class="level l1"><b>Level 1 · Critical Windows files</b><span class="small muted">Windows, System32, WinSxS, boot and recovery files, drive roots, the core folders themselves. <b>Never</b> moved, renamed, recycled or deleted — no override.</span></div>
      <div class="level l2"><b>Level 2 · Installed programs</b><span class="small muted">Program Files, ProgramData, AppData, plug-in folders. Warns, names the app, needs explicit approval; never touched automatically. Use official uninstallers.</span></div>
      <div class="level l3"><b>Level 3 · Personal files</b><span class="small muted">Desktop, Documents, Downloads, Pictures, Videos, Music and folders you mark as personal. Organise, rename and clean with confirmation and undo.</span></div>
      <div class="level l4"><b>Level 4 · Unknown or risky</b><span class="small muted">Anything Jarvis can't place, links/junctions and system-attribute files. Shows a risk warning and needs explicit approval; never automatic.</span></div>
    </div>
    <div class="grid g2 mt">
      <${Card} title=${html`<${Icon} n=${lock ? 'lock' : 'lock-open'} cls=${lock ? 'ok' : 'warn'} />Permanent Safety Lock`}>
        <div class="row"><div class="grow"><b>${lock ? 'On' : 'Off until Jarvis restarts'}</b><p class="small muted">Keeps critical protections enforced and stops normal cleanup from ever bypassing them. It can't be switched off permanently.</p></div><${Toggle} checked=${lock} onChange=${setLock} /></div>
      </${Card}>
      <${Card} title="Check a path" sub="How would Jarvis treat this?">
        <${PathField} value=${probe} onChange=${check} placeholder="Choose or paste a folder or file path" />
        ${verdict && html`<div class="banner mt"><${LevelPill} level=${verdict.level} /><div class="grow"><b>${verdict.levelName}</b><p class="muted small">${verdict.reason}${verdict.app ? ' · belongs to ' + verdict.app : ''}${verdict.tags && verdict.tags.length ? ' · ' + verdict.tags.join(', ') : ''}</p></div></div>`}
      </${Card}>
    </div>
    <div class="grid g3 mt">
      <${Card} title="Folders you've marked as personal" sub="treated like Documents (Level 3)">
        ${data && data.personal.length ? html`<ul class="list">${data.personal.map((p) => html`<li><${Icon} n="folder" cls="sm faint" /><span class="grow mono small ellip">${p}</span><${Btn} size="sm" kind="ghost" icon="x" onClick=${() => markPersonal(p, true)} /></li>`)}</ul>` : html`<p class="small muted">E.g. D:\\Projects or E:\\Footage. Without this, other drives are Level 4.</p>`}
        <div class="row mt-s"><${PathField} value=${personal} onChange=${setPersonal} /><${Btn} disabled=${!personal} onClick=${() => markPersonal(personal, false)}>Add</${Btn}></div>
      </${Card}>
      <${Card} title="Your extra protections">
        ${data && data.custom.length ? html`<ul class="list">${data.custom.map((r) => html`<li><${LevelPill} level=${r.level} /><span class="grow mono small ellip" title=${r.note}>${r.path}</span><${Btn} size="sm" kind="ghost" icon="x" disabled=${lock} title=${lock ? 'Turn off the Safety Lock to remove' : 'Remove'} onClick=${async () => { await del('/api/safety/rule/' + r.id).catch(toastError); reload(); }} /></li>`)}</ul>` : html`<p class="small muted">Protect folders such as tax records or client archives.</p>`}
        <div class="col mt-s"><${PathField} value=${rule.path} onChange=${(v) => setRule({ ...rule, path: v })} />
          <div class="row"><select class="inp" value=${rule.level} onChange=${(e) => setRule({ ...rule, level: e.target.value })}><option value="1">Level 1 — never touch</option><option value="2">Level 2 — warn + approval</option><option value="4">Level 4 — risk warning</option></select>
            <input class="inp grow" placeholder="Note (optional)" value=${rule.note} onInput=${(e) => setRule({ ...rule, note: e.target.value })} /><${Btn} disabled=${!rule.path} onClick=${addRule}>Add</${Btn}></div></div>
      </${Card}>
      <${Card} title="Excluded from scans" sub="never scanned or changed">
        ${data && data.exclusions.length ? html`<ul class="list">${data.exclusions.map((x) => html`<li><${Icon} n="ban" cls="sm faint" /><span class="grow mono small ellip">${x.path}</span><${Btn} size="sm" kind="ghost" icon="x" onClick=${async () => { await del('/api/safety/exclusion/' + x.id).catch(toastError); reload(); }} /></li>`)}</ul>` : html`<p class="small muted">E.g. a private folder you never want Jarvis to look at.</p>`}
        <div class="row mt-s"><${PathField} value=${excl} onChange=${setExcl} /><${Btn} disabled=${!excl} onClick=${addExcl}>Add</${Btn}></div>
      </${Card}>
    </div>
    <${Card} cls="mt" title="Built-in rules" sub="detected on this PC from Windows' Known Folders, the registry and your scans">
      <details class="fold"><summary>Show ${data ? data.builtin.length : ''} rules</summary>
        <${Table} tall rows=${data ? data.builtin : []} rowKey=${(r) => r.path + r.level} cols=${[{ key: 'level', label: 'Level', render: (r) => html`<${LevelPill} level=${r.level} />` }, { key: 'path', label: 'Location', cls: 'path' }, { key: 'reason', label: 'Why' }, { key: 'app', label: 'Application' }]} />
      </details>
      <p class="tiny faint mt-s">Besides paths, Jarvis checks file attributes (system, hidden, links), ownership by Windows (TrustedInstaller) and where links really point, so names alone never decide what's safe.</p>
    </${Card}>
  </${Page}>`;
}

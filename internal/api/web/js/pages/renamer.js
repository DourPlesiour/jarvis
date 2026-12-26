import { html, useState, useEffect, useRef, Page, Card, Btn, Icon, Banner, Empty, Table, Toggle, PathField, Progress, StatusPill, LevelPill, confirmBox, useJob, post, bytes, num, toast, toastError, safetyAck, undoOperation, pickFiles, reveal } from '../core.js';

export const defaults = {
  find: '', replace: '', useRegex: false, caseSensitive: false, firstOnly: false,
  removeChars: '', removeDigits: false, removeSymbols: false, removeNonAscii: false, removeBracketed: false, spacesTo: '', collapseSpaces: false,
  case: 'none', prefix: '', suffix: '',
  date: { enabled: false, source: 'modified', format: 'yyyy-MM-dd', position: 'prefix', separator: ' ' },
  numbering: { enabled: false, position: 'suffix', start: 1, step: 1, pad: 3, separator: ' ' },
  extension: 'keep', newExtension: '', includeExt: false, sortBy: 'name',
};

export function Renamer({ ctx }) {
  const [src, setSrc] = useState({ mode: 'folder', folder: ctx.boot.known.downloads, filter: '*', recursive: false, includeFolders: false, paths: [] });
  const [o, setO] = useState(defaults);
  const [prev, setPrev] = useState(null);
  const [err, setErr] = useState(null);
  const [result, setResult] = useState(null);
  const [only, setOnly] = useState('changed');
  const { job, busy, start } = useJob();
  const tm = useRef(0);
  const req = () => ({ ...(src.mode === 'files' ? { paths: src.paths } : { folder: src.folder, filter: src.filter, recursive: src.recursive, includeFolders: src.includeFolders }),
    options: { ...o, numbering: { ...o.numbering, start: Number(o.numbering.start) || 0, step: Number(o.numbering.step), pad: Number(o.numbering.pad) || 0 } } });
  useEffect(() => {
    clearTimeout(tm.current);
    if ((src.mode === 'folder' && !src.folder) || (src.mode === 'files' && !src.paths.length)) { setPrev(null); return; }
    tm.current = setTimeout(async () => {
      try { setPrev(await post('/api/renamer/preview', req())); setErr(null); } catch (e) { setErr(e.message); setPrev(null); }
    }, 300);
  }, [src, o]);
  const u = (k, v) => { setO({ ...o, [k]: v }); setResult(null); };
  const un = (k, v) => u('numbering', { ...o.numbering, [k]: v });
  const ud = (k, v) => u('date', { ...o.date, [k]: v });
  const apply = async () => {
    const ack = await safetyAck(prev.needs === 'level2', prev.needs === 'level4', 'This selection');
    if (!ack) return;
    if (!await confirmBox({ title: `Rename ${num(prev.ok)} item(s)?`, confirmText: 'Rename', body: html`<p>The files will get exactly the names shown in the preview.</p><p class="muted">You can undo this from History.</p>` })) return;
    try {
      const r = await start(post('/api/renamer/apply', { ...req(), ...ack }));
      setResult(r.operation); toast(`Renamed ${r.operation.succeeded} item(s).`, r.operation.failed ? 'warn' : 'ok');
      setSrc({ ...src });
    } catch (e) { toastError(e); }
  };
  const chooseFiles = async () => { const p = await pickFiles('Choose files to rename', true); if (p.length) setSrc({ ...src, mode: 'files', paths: p }); };
  const rows = prev ? prev.items.filter((r) => only === 'all' || (only === 'changed' ? r.status !== 'unchanged' : r.status === only)) : [];
  return html`<${Page} title="Bulk Renamer" sub="Rename many files at once. The preview shows every new name before anything changes; conflicts and invalid Windows names are blocked.">
    <${Card}>
      <div class="row wrap">
        <div class="seg"><button class=${src.mode === 'folder' ? 'on' : ''} onClick=${() => setSrc({ ...src, mode: 'folder' })}>Files in a folder</button><button class=${src.mode === 'files' ? 'on' : ''} onClick=${chooseFiles}>Pick files…</button></div>
        ${src.mode === 'folder' ? html`<${PathField} value=${src.folder} onChange=${(v) => setSrc({ ...src, folder: v })} />
          <input class="inp" style="width:140px" value=${src.filter} title="Filter, e.g. *.mp4;*.mov" onInput=${(e) => setSrc({ ...src, filter: e.target.value })} />
          <${Toggle} label="Subfolders" checked=${src.recursive} onChange=${(v) => setSrc({ ...src, recursive: v })} />
          <${Toggle} label="Folders too" checked=${src.includeFolders} onChange=${(v) => setSrc({ ...src, includeFolders: v })} />`
          : html`<span class="muted">${num(src.paths.length)} file(s) selected</span><${Btn} size="sm" onClick=${chooseFiles}>Change…</${Btn}>`}
      </div>
    </${Card}>
    <div class="renamer mt">
      <div>
        <div class="step"><h4><${Icon} n="search" cls="sm" />Find & replace</h4>
          <div class="grid g2"><input class="inp" placeholder="Find" value=${o.find} onInput=${(e) => u('find', e.target.value)} /><input class="inp" placeholder="Replace with" value=${o.replace} onInput=${(e) => u('replace', e.target.value)} /></div>
          <div class="row wrap mt-s small"><label class="chk"><input type="checkbox" checked=${o.useRegex} onChange=${(e) => u('useRegex', e.target.checked)} />Regular expression</label>
            <label class="chk"><input type="checkbox" checked=${o.caseSensitive} onChange=${(e) => u('caseSensitive', e.target.checked)} />Match case</label>
            <label class="chk"><input type="checkbox" checked=${o.firstOnly} onChange=${(e) => u('firstOnly', e.target.checked)} />First match only</label></div></div>
        <div class="step"><h4><${Icon} n="x" cls="sm" />Remove</h4>
          <input class="inp w100" placeholder="Characters to remove, e.g. #_~" value=${o.removeChars} onInput=${(e) => u('removeChars', e.target.value)} />
          <div class="row wrap mt-s small"><label class="chk"><input type="checkbox" checked=${o.removeDigits} onChange=${(e) => u('removeDigits', e.target.checked)} />Digits</label>
            <label class="chk"><input type="checkbox" checked=${o.removeSymbols} onChange=${(e) => u('removeSymbols', e.target.checked)} />Symbols</label>
            <label class="chk"><input type="checkbox" checked=${o.removeNonAscii} onChange=${(e) => u('removeNonAscii', e.target.checked)} />Accents/emoji</label>
            <label class="chk"><input type="checkbox" checked=${o.removeBracketed} onChange=${(e) => u('removeBracketed', e.target.checked)} />(Bracketed) text</label>
            <label class="chk"><input type="checkbox" checked=${o.collapseSpaces} onChange=${(e) => u('collapseSpaces', e.target.checked)} />Extra spaces</label></div>
          <label class="fld mt-s">Replace spaces with<select class="inp" value=${o.spacesTo} onChange=${(e) => u('spacesTo', e.target.value)}><option value="">(keep spaces)</option><option value="_">_ underscore</option><option value="-">- hyphen</option><option value=".">. dot</option></select></label></div>
        <div class="step"><h4><${Icon} n="type" cls="sm" />Case</h4>
          <select class="inp w100" value=${o.case} onChange=${(e) => u('case', e.target.value)}><option value="none">Keep as is</option><option value="lower">lowercase</option><option value="upper">UPPERCASE</option><option value="title">Title Case</option><option value="sentence">Sentence case</option></select></div>
        <div class="step"><h4><${Icon} n="plus" cls="sm" />Add text</h4>
          <div class="grid g2"><input class="inp" placeholder="Prefix" value=${o.prefix} onInput=${(e) => u('prefix', e.target.value)} /><input class="inp" placeholder="Suffix" value=${o.suffix} onInput=${(e) => u('suffix', e.target.value)} /></div>
          <p class="tiny faint">Tokens: <code>{parent}</code> folder name, <code>{ext}</code> extension</p></div>
        <div class="step"><h4><${Toggle} checked=${o.date.enabled} onChange=${(v) => ud('enabled', v)} />Date</h4>
          ${o.date.enabled && html`<div class="grid g2"><label class="fld">From<select class="inp" value=${o.date.source} onChange=${(e) => ud('source', e.target.value)}><option value="modified">Date modified</option><option value="created">Date created</option><option value="today">Today</option></select></label>
            <label class="fld">Format<input class="inp mono" value=${o.date.format} onInput=${(e) => ud('format', e.target.value)} /></label>
            <label class="fld">Position<select class="inp" value=${o.date.position} onChange=${(e) => ud('position', e.target.value)}><option value="prefix">Before name</option><option value="suffix">After name</option></select></label>
            <label class="fld">Separator<input class="inp" value=${o.date.separator} onInput=${(e) => ud('separator', e.target.value)} /></label></div>
            <p class="tiny faint">yyyy year · MM month · dd day · HH hour · mm minute · ss second</p>`}</div>
        <div class="step"><h4><${Toggle} checked=${o.numbering.enabled} onChange=${(v) => un('enabled', v)} />Numbering</h4>
          ${o.numbering.enabled && html`<div class="grid g2"><label class="fld">Position<select class="inp" value=${o.numbering.position} onChange=${(e) => un('position', e.target.value)}><option value="suffix">After name</option><option value="prefix">Before name</option><option value="replace">Replace name</option></select></label>
            <label class="fld">Separator<input class="inp" value=${o.numbering.separator} onInput=${(e) => un('separator', e.target.value)} /></label>
            <label class="fld">Start at<input class="inp" type="number" value=${o.numbering.start} onInput=${(e) => un('start', e.target.value)} /></label>
            <label class="fld">Step<input class="inp" type="number" value=${o.numbering.step} onInput=${(e) => un('step', e.target.value)} /></label>
            <label class="fld">Digits (padding)<input class="inp" type="number" min="0" max="8" value=${o.numbering.pad} onInput=${(e) => un('pad', e.target.value)} /></label>
            <label class="fld">Order<select class="inp" value=${o.sortBy} onChange=${(e) => u('sortBy', e.target.value)}><option value="name">Name (natural)</option><option value="modified">Date modified</option><option value="size">Size</option></select></label></div>`}</div>
        <div class="step"><h4><${Icon} n="file" cls="sm" />Extension</h4>
          <div class="row"><select class="inp grow" value=${o.extension} onChange=${(e) => u('extension', e.target.value)}><option value="keep">Keep</option><option value="lower">lowercase</option><option value="upper">UPPERCASE</option><option value="replace">Change to…</option><option value="remove">Remove</option></select>
            ${o.extension === 'replace' && html`<input class="inp" style="width:90px" placeholder="mp4" value=${o.newExtension} onInput=${(e) => u('newExtension', e.target.value)} />`}</div>
          <label class="chk small mt-s"><input type="checkbox" checked=${o.includeExt} onChange=${(e) => u('includeExt', e.target.checked)} />Apply text steps to the extension too</label></div>
        <div class="row mt"><${Btn} kind="ghost" icon="rotate-ccw" onClick=${() => setO(defaults)}>Reset all steps</${Btn}></div>
      </div>
      <div>
        <${Progress} job=${busy ? job : null} />
        ${result && html`<${Banner} kind=${result.failed ? 'warn' : 'ok'} title=${result.title} actions=${html`<${Btn} icon="undo-2" onClick=${() => undoOperation(result, () => { setResult(null); setSrc({ ...src }); })}>Undo</${Btn}>`}>${result.succeeded} renamed${result.failed ? `, ${result.failed} failed` : ''}.</${Banner}>`}
        ${err && html`<${Banner} kind="bad" title="Can't build the preview">${err}</${Banner}>`}
        <${Card} title="Preview" right=${prev && html`<${Btn} kind="primary" icon="play" disabled=${!prev.canApply || busy} onClick=${apply}>Rename ${num(prev.ok)}</${Btn}>`}>
          ${prev ? html`
            <div class="chips mb">${[['changed', 'Changes', prev.items.length - prev.unchanged], ['ok', 'Ready', prev.ok], ['conflict', 'Conflicts', prev.conflicts], ['invalid', 'Invalid', prev.invalid], ['blocked', 'Protected', prev.blocked], ['all', 'All', prev.items.length]].map(([id, l, n]) =>
              html`<span class=${'chip click' + (only === id ? ' on' : '')} onClick=${() => setOnly(id)}>${l} <b>${num(n)}</b></span>`)}</div>
            ${(prev.conflicts > 0 || prev.invalid > 0) && html`<${Banner} kind="warn" title="Fix the highlighted names first">Renaming is blocked while any new name clashes with another file or isn't allowed on Windows. Nothing is ever overwritten.</${Banner}>`}
            <${Table} tall rows=${rows} rowKey=${(r) => r.src} empty=${html`<${Empty} icon="text-cursor-input" title="No changes yet">Add a step on the left to see new names here.</${Empty}>`}
              cols=${[
                { key: 'status', label: '', render: (r) => html`<${StatusPill} status=${r.status} />` },
                { key: 'oldName', label: 'Current name', render: (r) => html`<span title=${r.src}>${r.oldName}</span>` },
                { label: '', render: () => html`<span class="arrow">→</span>` },
                { key: 'newName', label: 'New name', render: (r) => html`<span class=${r.status === 'ok' ? 'new-name' : r.status === 'unchanged' ? 'faint' : 'bad'}>${r.newName}</span>` },
                { key: 'note', label: 'Notes', render: (r) => html`${r.level && r.level !== 3 ? html`<${LevelPill} level=${r.level} /> ` : ''}<span class="small muted">${r.note}</span>` },
              ]} />` : html`<${Empty} icon="text-cursor-input" title="Choose files to rename">Pick a folder (and an optional filter such as <code>*.mp4</code>) or select individual files.</${Empty}>`}
        </${Card}>
      </div>
    </div>
  </${Page}>`;
}

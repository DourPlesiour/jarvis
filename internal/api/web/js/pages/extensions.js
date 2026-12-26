// Extension changer: .jpeg to .jpg, .txt to .md, or tidy upper and lower case.
import { html, useState, useEffect, useRef, Page, Card, Btn, Icon, Banner, Empty, Table, Toggle, PathField, Progress, StatusPill, confirmBox, useJob, post, num, toast, toastError, safetyAck, undoOperation, pickFiles } from '../core.js';
import { defaults } from './renamer.js';

const extOf = (n) => { const i = n.lastIndexOf('.'); return i > 0 ? n.slice(i + 1) : ''; };
const clean = (s) => s.trim().replace(/^[.*]+/, '');
const SAME = [['jpg', 'jpeg', 'jpe', 'jfif'], ['tif', 'tiff'], ['htm', 'html'], ['yml', 'yaml'], ['mpg', 'mpeg'], ['mid', 'midi'], ['aif', 'aiff'], ['txt', 'md', 'markdown', 'log', 'csv', 'srt', 'json', 'xml'], ['mov', 'qt'], ['m4a', 'm4b', 'mp4']];
const safe = (a, b) => a.toLowerCase() === b.toLowerCase() || SAME.some((g) => g.includes(a.toLowerCase()) && g.includes(b.toLowerCase()));

export function Extensions({ ctx }) {
  const [src, setSrc] = useState({ folder: ctx.boot.known.downloads, recursive: false, paths: [] });
  const [from, setFrom] = useState([]);
  const [mode, setMode] = useState('replace');
  const [to, setTo] = useState('');
  const [found, setFound] = useState(null);
  const [prev, setPrev] = useState(null);
  const [err, setErr] = useState('');
  const [result, setResult] = useState(null);
  const { job, busy, start } = useJob();
  const tm = useRef(0);
  const run = useRef(0);
  const files = src.paths.length > 0;
  const paths = files ? src.paths.filter((p) => from.length === 0 || from.includes(extOf(p).toLowerCase())) : [];
  const body = (filter, extension, newExtension = '') => ({ ...(files ? { paths } : { folder: src.folder, filter, recursive: src.recursive, includeFolders: false }), options: { ...defaults, extension, newExtension } });
  // what is in there
  useEffect(() => {
    let live = true;
    setFound(null); setFrom([]); setErr('');
    const count = (names) => { const m = {}; names.forEach((n) => { const e = extOf(n).toLowerCase(); if (e) m[e] = (m[e] || 0) + 1; }); return Object.entries(m).sort((a, b) => b[1] - a[1]); };
    if (files) { setFound(count(src.paths)); return undefined; }
    if (!src.folder) return undefined;
    post('/api/renamer/preview', { folder: src.folder, filter: '*', recursive: src.recursive, includeFolders: false, options: defaults }).then((r) => live && setFound(count(r.items.map((x) => x.oldName)))).catch((e) => { if (live) { setErr(e.message); setFound([]); } });
    return () => { live = false; };
  }, [src]);
  const target = clean(to);
  const ready = (files ? paths.length > 0 : from.length > 0) && (mode !== 'replace' || target);
  const req = () => body(from.map((e) => '*.' + e).join(';'), mode, target);
  useEffect(() => {
    clearTimeout(tm.current);
    const id = ++run.current;
    setPrev(null);
    if (!ready) return;
    tm.current = setTimeout(async () => { try { const r = await post('/api/renamer/preview', req()); if (id === run.current) { setPrev(r); setErr(''); } } catch (e) { if (id === run.current) setErr(e.message); } }, 250);
  }, [from, mode, to, src]);
  const apply = async () => {
    const ack = await safetyAck(prev.needs === 'level2', prev.needs === 'level4', 'This selection');
    if (!ack) return;
    if (!await confirmBox({ title: `Change ${num(prev.ok)} file${prev.ok === 1 ? '' : 's'}?`, confirmText: 'Change', body: 'Only the end of each name changes. You can undo this from History.' })) return;
    try {
      const r = await start(post('/api/renamer/apply', { ...req(), paths: prev.items.filter((x) => x.status === 'ok').map((x) => x.src), ...ack }));
      setResult(r.operation); toast(`${r.operation.succeeded} changed`, r.operation.failed ? 'warn' : 'ok');
      setSrc({ ...src, paths: [] });
    } catch (e) { toastError(e); }
  };
  const flip = (e) => setFrom(from.includes(e) ? from.filter((x) => x !== e) : [...from, e]);
  const risky = mode === 'replace' && target && from.filter((e) => !safe(e, target));
  const rows = prev ? prev.items.filter((r) => r.status !== 'unchanged') : [];
  return html`<${Page} title="Extension changer" sub="Change the ending of many files at once, with a preview and undo.">
    <${Card}><div class="row wrap">${files ? html`<b>${num(src.paths.length)} files picked</b><${Btn} size="sm" kind="ghost" icon="x" onClick=${() => setSrc({ ...src, paths: [] })}>Use a folder</${Btn}>`
        : html`<${PathField} value=${src.folder} onChange=${(v) => setSrc({ ...src, folder: v })} /><${Toggle} label="Subfolders" checked=${src.recursive} onChange=${(v) => setSrc({ ...src, recursive: v })} />`}
        <${Btn} icon="files" onClick=${async () => { const p = await pickFiles('Choose files', true); if (p.length) setSrc({ ...src, paths: p }); }}>Pick files</${Btn}></div>
      <div class="ext"><div><h3>From</h3>${found === null ? html`<p class="muted small">Looking…</p>` : found.length ? html`<div class="chips">${found.slice(0, 30).map(([e, n]) => html`<button class=${'chip-b' + (from.includes(e) ? ' on' : '')} onClick=${() => flip(e)}>.${e} <span class="faint">${num(n)}</span></button>`)}</div>` : html`<p class="muted small">No files with an extension here.</p>`}</div>
        <${Icon} n="arrow-right" cls="lg faint" />
        <div><h3>To</h3><div class="row wrap"><select class="inp" value=${mode} aria-label="Change" onChange=${(e) => setMode(e.target.value)}><option value="replace">A new extension</option><option value="lower">lowercase</option><option value="upper">UPPERCASE</option><option value="remove">No extension</option></select>
          ${mode === 'replace' && html`<input class="inp" style="width:110px" placeholder="jpg" aria-label="New extension" value=${to} onInput=${(e) => setTo(e.target.value)} />`}
          <${Btn} kind="primary" icon="play" disabled=${!prev || !prev.ok || busy} onClick=${apply}>Change ${prev ? num(prev.ok) : ''}</${Btn}></div>
          ${mode === 'replace' && html`<div class="chips mt-s">${['jpg', 'png', 'txt', 'md', 'mp4', 'zip'].map((e) => html`<button class="tag" onClick=${() => setTo(e)}>.${e}</button>`)}</div>`}</div></div>
    </${Card}>
    <div class="mt"><${Progress} job=${busy ? job : null} />
      ${result && html`<${Banner} kind=${result.failed ? 'warn' : 'ok'} title=${`${result.succeeded} changed${result.failed ? `, ${result.failed} failed` : ''}`} actions=${html`<${Btn} icon="undo-2" onClick=${() => undoOperation(result, () => { setResult(null); setSrc({ ...src }); })}>Undo</${Btn}>`} />`}
      ${err && html`<${Banner} kind="bad" title="Can't build the preview">${err}</${Banner}>`}
      ${risky && risky.length > 0 && html`<${Banner} kind="warn" title="This changes the name, not the file inside">${risky.map((e) => '.' + e).join(', ')} and .${target} are different formats, so programs may refuse the renamed files. To really convert them, export from the app that made them.</${Banner}>`}
      ${prev && (prev.conflicts > 0 || prev.invalid > 0) && html`<${Banner} kind="warn" title=${`${num(prev.conflicts + prev.invalid)} will be skipped`}>Those new names are already taken or not allowed. Nothing is ever overwritten.</${Banner}>`}
      <${Card} title="Preview" sub=${prev ? `${num(prev.ok)} ready${prev.unchanged ? `, ${num(prev.unchanged)} already right` : ''}` : ''}>${rows.length ? html`<${Table} tall rows=${rows} rowKey=${(r) => r.src} cols=${[
        { key: 'status', label: '', render: (r) => html`<${StatusPill} status=${r.status} />` }, { key: 'oldName', label: 'Now', render: (r) => html`<span title=${r.src}>${r.oldName}</span>` },
        { key: 'newName', label: 'After', render: (r) => html`<span class=${r.status === 'ok' ? 'new-name' : 'bad'}>${r.newName}</span>` }, { key: 'note', label: '', render: (r) => html`<span class="muted small">${r.note}</span>` }]} />`
        : html`<${Empty} icon="file-type" title=${prev ? 'These are already right' : 'Choose what to change'}>${prev ? 'No name needs changing.' : 'Pick one or more endings under From, then the new one.'}</${Empty}>`}</${Card}></div>
  </${Page}>`;
}

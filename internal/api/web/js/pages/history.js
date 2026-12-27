import { html, os, useState, Page, Card, Btn, Icon, Empty, Table, Modal, openModal, StatusPill, useLoad, get, bytes, num, when, ago, undoOperation, reveal } from '../core.js';

const KINDS = { '': 'All', organize: 'Organise', rename: 'Rename', cleanup: 'Cleanup', restore: 'Restore', undo: 'Undo' };

function Details({ id, close }) {
  const { data } = useLoad(() => get('/api/history/' + id));
  const op = data && data.operation;
  return html`<${Modal} wide title=${op ? op.title : 'Operation'} icon="history" close=${close} footer=${html`${op && op.undoable && !op.undoneAt && html`<${Btn} icon="undo-2" onClick=${() => { close(); undoOperation(op); }}>Undo</${Btn}>`}<${Btn} onClick=${() => close()}>Close</${Btn}>`}>
    ${op && html`<dl class="kv mb"><dt>When</dt><dd>${when(op.createdAt)}${op.source === 'scheduled' ? ' (automatic)' : ''}</dd><dt>Status</dt><dd><${StatusPill} status=${op.status} />${op.undoneAt ? ' · undone ' + when(op.undoneAt) : ''}</dd>
      <dt>Result</dt><dd>${num(op.succeeded)} done · ${num(op.skipped)} skipped · ${num(op.failed)} failed · ${bytes(op.bytes)}</dd></dl>
      <${Table} tall rows=${data.items} empty=${html`<p class="muted">No individual items recorded.</p>`} cols=${[
        { key: 'seq', label: '#', cls: 'num', render: (i) => i.seq + 1 },
        { key: 'action', label: 'Action' },
        { key: 'src', label: 'From', cls: 'path' },
        { key: 'dst', label: 'To', cls: 'path', render: (i) => i.dst || (i.action === 'recycle' ? os('Recycle Bin') : '—') },
        { key: 'status', label: 'Status', render: (i) => html`<${StatusPill} status=${i.status.replace('_', ' ')} />` },
        { key: 'error', label: 'Note', render: (i) => html`<span class="small muted">${i.error}</span>` },
        { label: '', cls: 'acts', render: (i) => (i.dst || i.src) && html`<${Btn} size="sm" kind="ghost" icon="folder-open" onClick=${() => reveal(i.status === 'done' ? (i.dst || i.src) : i.src)} />` },
      ]} />`}
  </${Modal}>`;
}

export function History() {
  const [kind, setKind] = useState('');
  const { data, reload } = useLoad(() => get('/api/history?limit=500&kind=' + kind), [kind]);
  return html`<${Page} title="History & Undo" sub="Every file operation Jarvis performs is recorded here before it starts. Undo puts files back where they were — it never overwrites anything."
    actions=${html`<div class="seg">${Object.entries(KINDS).map(([k, l]) => html`<button class=${kind === k ? 'on' : ''} onClick=${() => setKind(k)}>${l}</button>`)}</div>`}>
    <${Table} tall rows=${data || []} empty=${html`<${Empty} icon="history" title="Nothing yet">Organise, rename or clean up files and each operation appears here.</${Empty}>`} cols=${[
      { key: 'createdAt', label: 'When', render: (o) => html`<span title=${when(o.createdAt)}>${ago(o.createdAt)}</span>` },
      { key: 'kind', label: 'Type', render: (o) => html`<span class="pill">${KINDS[o.kind] || o.kind}</span>${o.source === 'scheduled' ? html` <span class="pill info">auto</span>` : ''}` },
      { key: 'title', label: 'Operation', render: (o) => html`<a onClick=${() => openModal(Details, { id: o.id }).then(reload)}>${o.title}</a>` },
      { key: 'status', label: 'Status', render: (o) => html`<${StatusPill} status=${o.status} />` },
      { key: 'succeeded', label: 'Done', cls: 'num', render: (o) => num(o.succeeded) },
      { key: 'skipped', label: 'Skipped', cls: 'num', render: (o) => o.skipped ? num(o.skipped) : '' },
      { key: 'failed', label: 'Failed', cls: 'num', render: (o) => o.failed ? html`<span class="bad">${num(o.failed)}</span>` : '' },
      { key: 'bytes', label: 'Size', cls: 'num', render: (o) => o.bytes ? bytes(o.bytes) : '' },
      { label: '', cls: 'acts', render: (o) => html`<${Btn} size="sm" kind="ghost" onClick=${() => openModal(Details, { id: o.id }).then(reload)}>Details</${Btn}>${o.undoable && !o.undoneAt && o.status !== 'running' && html`<${Btn} size="sm" kind="ghost" icon="undo-2" onClick=${() => undoOperation(o, reload)}>Undo</${Btn}>`}` },
    ]} />
  </${Page}>`;
}

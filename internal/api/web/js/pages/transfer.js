import { html, os, useState, useEffect, useRef, Page, Card, Btn, Icon, Banner, Empty, Table, Tabs, Toggle, Bar, PathField, confirmBox, useLoad, get, post, put, del, getToken, bytes, num, ago, when, duration, toast, toastError, reveal, pickFiles, pickFolder, base } from '../core.js';

export function Transfer({ ctx }) {
  const [st, setSt] = useState(null);
  const [info, setInfo] = useState(null);
  const [ifs, setIfs] = useState([]);
  const [ip, setIp] = useState(ctx.boot.settings.transferInterface || '');
  const [busy, setBusy] = useState(false);
  const [tab, setTab] = useState('recordings');
  const [acceptAll, setAcceptAll] = useState(true);
  const [now, setNow] = useState(Date.now());
  const recs = useLoad(() => get('/api/recordings'));
  const hist = useLoad(() => get('/api/transfer/history'));
  const lastDone = useRef(0);
  const poll = async () => {
    try {
      const s = await get('/api/transfer/status'); setSt(s);
      const done = (s.uploads || []).filter((u) => u.status === 'done').length;
      if (done !== lastDone.current) { lastDone.current = done; recs.reload(); hist.reload(); }
    } catch (_) {}
  };
  useEffect(() => { poll(); get('/api/transfer/interfaces').then((x) => setIfs(x || [])).catch(() => {}); const t = setInterval(() => { poll(); setNow(Date.now()); }, 1000); return () => clearInterval(t); }, []);
  const sess = st && st.session && st.session.state !== 'ended' ? st.session : null;
  const startSession = async () => {
    setBusy(true);
    try { setInfo(await post('/api/transfer/start', { ip })); poll(); } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  const stop = async () => { await post('/api/transfer/stop').catch(toastError); setInfo(null); poll(); };
  const decide = async (b, accept) => { try { await post('/api/transfer/decide', { batchId: b.id, accept, acceptAll: accept && acceptAll }); poll(); } catch (e) { toastError(e); } };
  const share = async (folder) => {
    const paths = folder ? [await pickFolder('Choose a folder to send')].filter(Boolean) : await pickFiles('Choose files to send to your phone', true);
    if (!paths.length) return;
    try { await post('/api/transfer/share', { paths }); toast(os('Ready on your phone under “From PC”.'), 'ok'); poll(); } catch (e) { toastError(e); }
  };
  const setDir = async (key, v) => { try { const s = await get('/api/settings'); await put('/api/settings', { ...s, [key]: v }); ctx.reloadBoot(); toast('Saved.', 'ok', 2000); } catch (e) { toastError(e); } };
  const left = sess ? Math.max(0, new Date(sess.expiresAt).getTime() - now) : 0;
  const idle = sess ? Math.max(0, new Date(sess.idleExpires).getTime() - now) : 0;
  const set = ctx.boot.settings;
  return html`<${Page} title="Wireless Transfer" sub="Send files and voice-overs between your Android phone and this PC over your own Wi-Fi. No app, cloud or account — just scan a QR code."
    actions=${sess && html`<${Btn} kind="danger" icon="log-out" onClick=${stop}>End session</${Btn}>`}>
    ${(st && st.pending || []).map((b) => html`<${Banner} kind="warn" icon="smartphone" title=${b.kind === 'recording' ? 'Your phone wants to send a voice recording' : `Your phone wants to send ${b.files.length} file(s) · ${bytes(b.total)}`}
      actions=${html`<label class="chk small"><input type="checkbox" checked=${acceptAll} onChange=${(e) => setAcceptAll(e.target.checked)} />Allow all from this phone until the session ends</label><${Btn} onClick=${() => decide(b, false)}>Decline</${Btn}><${Btn} kind="primary" onClick=${() => decide(b, true)}>Accept</${Btn}>`}>
      ${b.files.slice(0, 6).map((f) => f.relPath || f.name).join(', ')}${b.files.length > 6 ? ` and ${b.files.length - 6} more` : ''} → ${b.kind === 'recording' ? set.recordingsDir : set.transferDir}</${Banner}>`)}
    <div class="grid g3">
      <${Card} cls="span2" title=${sess ? (sess.state === 'active' ? html`<${Icon} n="smartphone" cls="ok" />Connected` : 'Scan to connect') : 'Connect your phone'}>
        ${!sess ? html`
          <ol class="steps"><li>Make sure your phone is on the same Wi-Fi as this PC.</li><li>Click <b>Generate QR code</b> and scan it with your phone's normal camera.</li>
            <li>Tap the link, then type the 6-digit PIN shown here.</li></ol>
          <div class="row wrap mt"><label class="fld">Network<select class="inp" value=${ip} onChange=${(e) => setIp(e.target.value)}><option value="">Automatic</option>${ifs.map((i) => html`<option value=${i.ip}>${i.name} — ${i.ip}</option>`)}</select></label>
            <div style="align-self:flex-end"><${Btn} kind="primary" size="big" icon="qr-code" busy=${busy} onClick=${startSession}>Generate QR code</${Btn}></div></div>
          ${ifs.length === 0 && html`<${Banner} kind="warn" title="No Wi-Fi or Ethernet network found">Connect this PC to your home network first.</${Banner}>`}
          <p class="small muted mt">The connection is encrypted (HTTPS) and only works on your local network. The first time, Windows Firewall may ask whether Jarvis can use private networks — choose <b>Allow</b>.</p>`
        : html`<div class="row top wrap" style="gap:20px">
            ${info && sess.state !== 'active' ? html`<div class="qr"><img src=${'data:image/png;base64,' + info.qrPng} alt="QR code" /></div>` : sess.state === 'active' ? html`<div class="icon-box" style="width:64px;height:64px"><${Icon} n="smartphone" cls="lg" /></div>` : null}
            <div class="col grow">
              ${sess.state === 'waiting' && html`<div><b>Waiting for your phone…</b><p class="muted small">Scan the code with your phone's camera. The code works once.</p></div>`}
              ${sess.state === 'pin' && html`<div><b>Phone found — enter this PIN on your phone</b></div>`}
              ${sess.state !== 'active' && sess.pin && html`<div><div class="faint small">PIN</div><div class="pin">${sess.pin}</div></div>`}
              ${sess.state === 'active' && html`<div><b>${sess.device}</b><div class="muted small">${sess.clientIp} · secure session${sess.acceptAll ? ' · transfers auto-accepted' : ''}</div></div>`}
              <dl class="kv small"><dt>Session ends</dt><dd>in ${duration(left)} (or after ${duration(idle)} idle)</dd>${info && html`<dt>Address</dt><dd class="mono">${info.session.url.replace(/\/p\/.*/, '')}</dd>`}</dl>
              ${info && html`<details class="fold"><summary>Remove Chrome's “not private” warning (optional)</summary>
                <p class="small">Jarvis uses its own certificate. Chrome warns the first time — tap <b>Advanced › Proceed</b>. To remove the warning for good, install Jarvis's certificate on the phone:</p>
                <ol class="steps small"><li>Scan this second code and download the certificate:<div class="qr mt-s" style="width:150px;height:150px"><img style="width:130px;height:130px" src=${'data:image/png;base64,' + info.caQrPng} alt="Certificate QR" /></div></li>
                  <li>On the phone: <b>Settings › Security & privacy › More security settings › Encryption & credentials › Install a certificate › CA certificate</b> (names vary slightly by phone), then pick <b>Jarvis-Local-CA.crt</b>.</li>
                  <li>Check the fingerprint matches: <code class="tiny" style="word-break:break-all">${info.fingerprint}</code></li></ol>
                <p class="tiny faint">This certificate can only vouch for addresses on private home networks, never for real websites.</p></details>`}
            </div></div>`}
      </${Card}>
      <${Card} title="Where files go">
        <label class="fld">Files from your phone<${PathField} value=${set.transferDir} onChange=${(v) => setDir('transferDir', v)} /></label>
        <label class="fld mt">Voice recordings<${PathField} value=${set.recordingsDir} onChange=${(v) => setDir('recordingsDir', v)} /></label>
        <div class="row mt"><${Btn} size="sm" icon="folder-open" onClick=${() => reveal(set.transferDir)}>Open transfers</${Btn}><${Btn} size="sm" icon="folder-open" onClick=${() => reveal(set.recordingsDir)}>Open recordings</${Btn}></div>
        <p class="tiny faint mt">Limit ${set.transferMaxFileGB} GB per file · ${set.transferConfirm ? 'asks before accepting files' : 'accepts files automatically'} · recordings saved as “${set.recordingNamePattern}”</p>
      </${Card}>
    </div>
    ${sess && sess.state === 'active' && html`<div class="grid g2 mt">
      <${Card} title="Receiving" sub=${(st.uploads || []).length ? '' : 'nothing yet'}>
        ${(st.uploads || []).length ? html`<ul class="list">${st.uploads.slice().reverse().map((u) => html`<li style="flex-direction:column;align-items:stretch"><div class="row"><${Icon} n=${u.kind === 'recording' ? 'mic' : 'file'} cls="sm faint" /><span class="grow ellip">${u.name}</span>
          <span class="small muted">${bytes(u.received)} / ${bytes(u.size)}</span><span class=${'pill ' + (u.status === 'done' ? 'ok' : u.status === 'failed' ? 'bad' : 'info')}>${u.status === 'done' ? 'saved · verified' : u.status}</span></div>
          <${Bar} value=${u.received} max=${u.size || 1} kind=${u.status === 'done' ? 'ok' : u.status === 'failed' ? 'bad' : ''} />${u.error && html`<span class="small bad">${u.error}</span>`}</li>`)}</ul>`
          : html`<p class="muted small">On your phone, use <b>Send</b> or <b>Record</b>.</p>`}
      </${Card}>
      <${Card} title="Send to phone" right=${html`<${Btn} size="sm" icon="file" onClick=${() => share(false)}>Files…</${Btn}><${Btn} size="sm" icon="folder" onClick=${() => share(true)}>Folder…</${Btn}>`}>
        ${(st.shares || []).length ? html`<ul class="list">${st.shares.map((s) => html`<li><${Icon} n=${s.isDir ? 'folder' : 'file'} cls="sm faint" /><span class="grow ellip">${s.name}</span><span class="small muted">${bytes(s.size)}</span><span class=${'pill ' + (s.status === 'sent' ? 'ok' : s.status === 'sending' ? 'info' : '')}>${s.status}</span>
          <${Btn} size="sm" kind="ghost" icon="x" title="Stop sharing" onClick=${() => del('/api/transfer/share/' + s.id).then(poll).catch(toastError)} /></li>`)}</ul>`
          : html`<p class="muted small">Pick files or a folder; they appear on your phone under <b>From PC</b>. Folders download as a .zip.</p>`}
      </${Card}></div>`}
    <${Card} cls="mt">
      <${Tabs} value=${tab} onChange=${setTab} tabs=${[{ id: 'recordings', label: 'Voice recordings', icon: 'mic', count: (recs.data || []).length }, { id: 'history', label: 'Transfer history', icon: 'history', count: (hist.data || []).length }]} />
      ${tab === 'recordings' && html`<${Recordings} list=${recs.data || []} reload=${recs.reload} />`}
      ${tab === 'history' && html`<${Table} tall rows=${hist.data || []} empty=${html`<${Empty} icon="wifi" title="No transfers yet" />`} cols=${[
        { key: 'startedAt', label: 'When', render: (t) => when(t.startedAt) },
        { key: 'direction', label: 'Direction', render: (t) => t.direction === 'to_pc' ? os('Phone → PC') : os('PC → phone') },
        { key: 'name', label: 'File', render: (t) => html`${t.kind === 'recording' ? html`<${Icon} n="mic" cls="sm faint" /> ` : ''}${t.relPath && t.relPath !== t.name ? t.relPath : t.name}` },
        { key: 'size', label: 'Size', cls: 'num', render: (t) => bytes(t.size) },
        { key: 'status', label: 'Status', render: (t) => html`<span class=${'pill ' + (t.status === 'done' ? 'ok' : 'warn')}>${t.status}</span>` },
        { key: 'sha256', label: 'SHA-256', cls: 'path', render: (t) => t.sha256 ? html`<span title=${t.sha256}>${t.sha256.slice(0, 12)}…</span>` : '—' },
        { label: '', cls: 'acts', render: (t) => t.path && t.direction === 'to_pc' && html`<${Btn} size="sm" kind="ghost" icon="folder-open" onClick=${() => reveal(t.path)} />` },
      ]} />`}
    </${Card}>
  </${Page}>`;
}

// --- WAV conversion in the desktop's own browser engine (WebView2 can decode WebM/Opus, AAC, MP3)
function encodeWav(buffer, bits) {
  const ch = buffer.numberOfChannels, rate = buffer.sampleRate, len = buffer.length, bps = bits / 8;
  const dataLen = len * ch * bps;
  const out = new ArrayBuffer(44 + dataLen);
  const v = new DataView(out);
  const w = (o, s) => { for (let i = 0; i < s.length; i++) v.setUint8(o + i, s.charCodeAt(i)); };
  w(0, 'RIFF'); v.setUint32(4, 36 + dataLen, true); w(8, 'WAVE'); w(12, 'fmt '); v.setUint32(16, 16, true); v.setUint16(20, 1, true);
  v.setUint16(22, ch, true); v.setUint32(24, rate, true); v.setUint32(28, rate * ch * bps, true); v.setUint16(32, ch * bps, true); v.setUint16(34, bits, true);
  w(36, 'data'); v.setUint32(40, dataLen, true);
  const chans = []; for (let c = 0; c < ch; c++) chans.push(buffer.getChannelData(c));
  let o = 44;
  for (let i = 0; i < len; i++) for (let c = 0; c < ch; c++) {
    let s = Math.max(-1, Math.min(1, chans[c][i]));
    if (bits === 16) { v.setInt16(o, s < 0 ? s * 0x8000 : s * 0x7fff, true); o += 2; }
    else { const x = Math.round(s < 0 ? s * 0x800000 : s * 0x7fffff); v.setUint8(o, x & 0xff); v.setUint8(o + 1, (x >> 8) & 0xff); v.setUint8(o + 2, (x >> 16) & 0xff); o += 3; }
  }
  return out;
}

function Recordings({ list, reload }) {
  const [playing, setPlaying] = useState(null);
  const [conv, setConv] = useState(null);
  const raw = (r) => `/api/recordings/${r.id}/raw?t=${encodeURIComponent(getToken())}`;
  const convert = async (r) => {
    setConv(r.id);
    try {
      const res = await fetch(raw(r));
      if (!res.ok) throw new Error('Could not read the recording');
      const buf = await res.arrayBuffer();
      const ctx = new (window.OfflineAudioContext || window.webkitOfflineAudioContext)(1, 1, 48000);
      const audio = await ctx.decodeAudioData(buf);
      const wav = encodeWav(audio, 24);
      const r2 = await fetch(`/api/recordings/${r.id}/wav`, { method: 'POST', headers: { 'X-Jarvis-Token': getToken() }, body: wav });
      const d = await r2.json();
      if (!r2.ok) throw new Error(d.error || 'Conversion failed');
      toast(`Saved ${base(d.path)} (24-bit WAV, ${audio.sampleRate / 1000} kHz, ${duration(d.durationMs)}).`, 'ok', 8000);
      reload();
    } catch (e) { toastError(e); } finally { setConv(null); }
  };
  if (!list.length) return html`<${Empty} icon="mic" title="No voice recordings yet">On your phone, open the <b>Record</b> tab, record your voice-over and tap <b>Send to PC</b>. WAV recordings arrive ready for Premiere Pro, After Effects and Resolve.</${Empty}>`;
  return html`${playing && html`<div class="row mb"><audio controls autoplay src=${raw(playing)} style="flex:1"></audio><${Btn} size="sm" kind="ghost" icon="x" onClick=${() => setPlaying(null)} /></div>`}
    <${Table} tall rows=${list} cols=${[
      { key: 'name', label: 'Recording', render: (r) => html`<b>${r.name}</b>${!r.exists ? html` <span class="pill bad">moved or deleted</span>` : ''}` },
      { key: 'durationMs', label: 'Length', cls: 'num', render: (r) => duration(r.durationMs) },
      { key: 'format', label: 'Format', render: (r) => html`<span class=${'pill ' + (r.format === 'wav' ? 'ok' : '')}>${r.format.toUpperCase()}</span>${r.sampleRate ? html` <span class="faint small">${r.sampleRate / 1000} kHz</span>` : ''}` },
      { key: 'size', label: 'Size', cls: 'num', render: (r) => bytes(r.size) },
      { key: 'createdAt', label: 'Received', render: (r) => when(r.createdAt) },
      { key: 'convertedPath', label: 'Editing copy', render: (r) => r.format === 'wav' ? html`<span class="faint small">already WAV</span>` : r.convertedPath ? html`<a onClick=${() => reveal(r.convertedPath)}>${base(r.convertedPath)}</a>` : html`<${Btn} size="sm" icon="wand-sparkles" busy=${conv === r.id} disabled=${!r.exists} onClick=${() => convert(r)}>Convert to WAV</${Btn}>` },
      { label: '', cls: 'acts', render: (r) => r.exists && html`<${Btn} size="sm" kind="ghost" icon="play" title="Play" onClick=${() => setPlaying(r)} /><${Btn} size="sm" kind="ghost" icon="folder-open" title="Show in Explorer" onClick=${() => reveal(r.path)} />` },
    ]} />`;
}

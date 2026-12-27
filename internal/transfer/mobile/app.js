'use strict';
// Jarvis Wireless Transfer — phone web app. Runs only on the computer's local HTTPS
// server; nothing is sent to the internet.

const $ = (id) => document.getElementById(id);
const state = { csrf: '', chunkSize: 8 * 1024 * 1024, maxFileBytes: 10 * 1024 ** 3, wavBits: 24, busy: false, expiresAt: null };
let wakeLock = null;

// ------------------------------------------------------------ helpers
function show(screen) {
  for (const s of document.querySelectorAll('.screen')) s.classList.add('hidden');
  $(screen).classList.remove('hidden');
  const main = screen === 's-main';
  $('tabs').classList.toggle('hidden', !main);
  $('btn-disconnect').classList.toggle('hidden', !main);
}
function toast(msg, ms = 2800) {
  const t = $('toast');
  t.textContent = msg;
  t.classList.remove('hidden');
  clearTimeout(toast._t);
  toast._t = setTimeout(() => t.classList.add('hidden'), ms);
}
function fmtBytes(n) {
  if (n >= 1024 ** 3) return (n / 1024 ** 3).toFixed(2) + ' GB';
  if (n >= 1024 ** 2) return (n / 1024 ** 2).toFixed(1) + ' MB';
  if (n >= 1024) return Math.round(n / 1024) + ' KB';
  return n + ' B';
}
function fmtTime(ms) {
  const s = ms / 1000;
  const m = Math.floor(s / 60);
  return String(m).padStart(2, '0') + ':' + (s % 60).toFixed(1).padStart(4, '0');
}
function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
}
async function api(method, path, body, extra = {}) {
  const headers = Object.assign({}, extra.headers || {});
  if (method !== 'GET') headers['X-Jarvis-CSRF'] = state.csrf;
  let payload = body;
  if (body && !(body instanceof Blob) && !(body instanceof ArrayBuffer) && !ArrayBuffer.isView(body)) {
    headers['Content-Type'] = 'application/json';
    payload = JSON.stringify(body);
  }
  const res = await fetch(path, { method, headers, body: payload, credentials: 'same-origin', cache: 'no-store' });
  let data = null;
  try { data = await res.json(); } catch (_) { data = null; }
  if (res.status === 410 || (res.status === 401 && path !== '/api/m/pin')) {
    poll();
  }
  if (!res.ok) {
    const err = new Error((data && data.error) || ('Request failed (' + res.status + ')'));
    err.status = res.status;
    throw err;
  }
  return data;
}
async function sha256Hex(buf) {
  const d = await crypto.subtle.digest('SHA-256', buf);
  return Array.from(new Uint8Array(d), (b) => b.toString(16).padStart(2, '0')).join('');
}
async function keepAwake(on) {
  try {
    if (on && !wakeLock && 'wakeLock' in navigator) {
      wakeLock = await navigator.wakeLock.request('screen');
      wakeLock.addEventListener('release', () => { wakeLock = null; });
    } else if (!on && wakeLock) {
      await wakeLock.release();
      wakeLock = null;
    }
  } catch (_) { /* not critical */ }
}
document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible' && (state.busy || rec.active)) keepAwake(true); });

// ------------------------------------------------------------ pairing
let pollTimer = null;
async function poll() {
  clearTimeout(pollTimer);
  let s;
  try {
    const r = await fetch('/api/m/state', { cache: 'no-store', credentials: 'same-origin' });
    s = await r.json();
  } catch (e) {
    pollTimer = setTimeout(poll, 3000);
    return;
  }
  if (s.state === 'active') {
    state.csrf = s.csrf;
    state.chunkSize = s.chunkSize || state.chunkSize;
    state.maxFileBytes = s.maxFileBytes || state.maxFileBytes;
    state.wavBits = s.wavBits || 24;
    state.expiresAt = s.expiresAt ? new Date(s.expiresAt) : null;
    $('conn').textContent = 'Connected securely to your computer';
    if ($('s-main').classList.contains('hidden')) {
      show('s-main');
      initRecorderUI();
      loadShares();
    }
    if (state.expiresAt) $('expires').textContent = 'Session closes at ' + state.expiresAt.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) + ' or after inactivity.';
    pollTimer = setTimeout(poll, 15000);
  } else if (s.state === 'pin') {
    show('s-pin');
  } else if (s.state === 'ended') {
    $('ended-reason').textContent = s.reason || 'The session has ended.';
    $('conn').textContent = 'Not connected';
    show('s-ended');
  } else {
    show('s-unpaired');
  }
}

$('pin-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const pin = $('pin').value.trim();
  const msg = $('pin-msg');
  if (!/^\d{6}$/.test(pin)) { msg.textContent = 'The PIN has 6 digits.'; msg.className = 'msg err'; return; }
  msg.textContent = 'Checking…'; msg.className = 'msg';
  try {
    const r = await fetch('/api/m/pin', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ pin }), credentials: 'same-origin' });
    const d = await r.json().catch(() => ({}));
    if (!r.ok) { msg.textContent = d.error || 'That PIN didn\'t work.'; msg.className = 'msg err'; $('pin').value = ''; if (r.status === 403) poll(); return; }
    msg.textContent = ''; poll();
  } catch (_) { msg.textContent = 'Couldn\'t reach your computer. Check you\'re on the same Wi-Fi.'; msg.className = 'msg err'; }
});

$('btn-disconnect').addEventListener('click', async () => {
  if (state.busy && !confirm('A transfer is in progress. Disconnect anyway?')) return;
  if (rec.active && !confirm('You are recording. Disconnect anyway?')) return;
  try { await api('POST', '/api/m/disconnect', {}); } catch (_) {}
  setTimeout(poll, 400);
});

for (const b of document.querySelectorAll('#tabs button')) {
  b.addEventListener('click', () => {
    for (const x of document.querySelectorAll('#tabs button')) x.classList.toggle('active', x === b);
    for (const t of document.querySelectorAll('.tab')) t.classList.add('hidden');
    $('tab-' + b.dataset.tab).classList.remove('hidden');
    if (b.dataset.tab === 'pc') loadShares();
    if (b.dataset.tab === 'activity') loadHistory();
  });
}

// ------------------------------------------------------------ uploads
const queue = [];
let running = false;

function addToQueue(files, kind, extra = {}) {
  const list = Array.from(files || []);
  if (!list.length) return;
  for (const f of list) {
    if (f.size > state.maxFileBytes) { toast(f.name + ' is larger than the limit set on your computer.'); continue; }
    const item = { file: f, name: f.name, relPath: f.webkitRelativePath || f.name, kind, label: extra.label || '', durationMs: extra.durationMs || 0,
      sampleRate: extra.sampleRate || 0, sent: 0, status: 'queued', li: null, bar: null, note: null };
    queue.push(item);
    renderItem(item);
  }
  $('queue-card').classList.remove('hidden');
  updateTotals();
  runQueue();
}

function renderItem(it) {
  const li = el('li');
  const top = el('div', 'li-top');
  top.append(el('span', 'li-name', it.relPath), el('span', 'muted small', fmtBytes(it.file.size)));
  const bar = el('div', 'bar');
  const fill = el('i');
  bar.append(fill);
  const note = el('div', 'muted small', it.kind === 'recording' ? 'Voice recording · waiting' : 'Waiting');
  li.append(top, bar, note);
  $('queue').prepend(li);
  it.li = li; it.bar = bar; it.fill = fill; it.note = note;
}

function updateItem(it, text) {
  const pct = it.file.size ? Math.min(100, (it.sent / it.file.size) * 100) : (it.status === 'done' ? 100 : 0);
  it.fill.style.width = pct.toFixed(1) + '%';
  it.bar.classList.toggle('done', it.status === 'done');
  it.bar.classList.toggle('fail', it.status === 'failed');
  if (text) it.note.textContent = text;
  updateTotals();
}

function updateTotals() {
  const total = queue.reduce((a, q) => a + q.file.size, 0);
  const sent = queue.reduce((a, q) => a + (q.status === 'done' ? q.file.size : q.sent), 0);
  $('queue-total').textContent = fmtBytes(sent) + ' / ' + fmtBytes(total);
  $('queue-bar').style.width = (total ? (sent / total) * 100 : 0).toFixed(1) + '%';
}

async function waitForApproval(batchId, statusEl) {
  for (;;) {
    const r = await api('GET', '/api/m/batch/' + batchId);
    if (r.status === 'accepted') return true;
    if (r.status === 'rejected') return false;
    statusEl.textContent = 'Waiting for you to accept on your computer…';
    await new Promise((res) => setTimeout(res, 1500));
  }
}

async function runQueue() {
  if (running) return;
  running = true;
  state.busy = true;
  keepAwake(true);
  const status = $('queue-status');
  try {
    while (true) {
      const pending = queue.filter((q) => q.status === 'queued');
      if (!pending.length) break;
      status.className = 'msg';
      status.textContent = 'Asking your computer…';
      let batch;
      try {
        batch = await api('POST', '/api/m/batch', { files: pending.map((q) => ({ name: q.name, relPath: q.relPath, size: q.file.size, lastModified: q.file.lastModified || 0, kind: q.kind, label: q.label, durationMs: Math.round(q.durationMs), sampleRate: q.sampleRate })) });
      } catch (e) {
        status.textContent = e.message; status.className = 'msg err';
        pending.forEach((q) => { q.status = 'failed'; updateItem(q, e.message); });
        break;
      }
      pending.forEach((q) => { q.status = 'approval'; updateItem(q, 'Waiting for approval on your computer'); });
      const ok = batch.status === 'accepted' || await waitForApproval(batch.id, status);
      if (!ok) {
        status.textContent = 'The computer declined this transfer.'; status.className = 'msg err';
        pending.forEach((q) => { q.status = 'failed'; updateItem(q, 'Declined on the computer'); });
        continue;
      }
      status.textContent = 'Sending…';
      for (let i = 0; i < pending.length; i++) {
        await sendOne(pending[i], batch.id, i);
      }
      const failed = pending.filter((q) => q.status === 'failed').length;
      status.textContent = failed ? failed + ' file(s) failed — tap them to retry by choosing them again.' : 'All files arrived safely on your computer.';
      status.className = failed ? 'msg err' : 'msg ok';
    }
  } finally {
    running = false;
    state.busy = false;
    if (!rec.active) keepAwake(false);
  }
}

async function sendOne(it, batchId, index) {
  it.status = 'sending';
  let attempt = 0;
  for (;;) {
    try {
      await uploadFile(it, batchId, index);
      it.status = 'done';
      updateItem(it, 'Saved on computer as “' + it.savedAs + '” · verified');
      return;
    } catch (e) {
      attempt++;
      if (e.status && e.status < 500 && e.status !== 409 && e.status !== 422 || attempt >= 6) {
        it.status = 'failed';
        updateItem(it, e.message || 'Failed');
        return;
      }
      updateItem(it, 'Connection hiccup — retrying (' + attempt + ')…');
      await new Promise((r) => setTimeout(r, 1500 * attempt));
    }
  }
}

function putChunk(uploadId, n, buf, hash, onProgress) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('PUT', '/api/m/upload/' + uploadId + '/chunk/' + n);
    xhr.setRequestHeader('X-Jarvis-CSRF', state.csrf);
    xhr.setRequestHeader('X-Chunk-SHA256', hash);
    xhr.upload.onprogress = (e) => onProgress(e.loaded);
    xhr.onload = () => {
      if (xhr.status === 204) return resolve();
      let msg = 'Chunk failed (' + xhr.status + ')';
      try { msg = JSON.parse(xhr.responseText).error || msg; } catch (_) {}
      const err = new Error(msg); err.status = xhr.status; reject(err);
    };
    xhr.onerror = () => reject(new Error('Network error'));
    xhr.ontimeout = () => reject(new Error('Timed out'));
    xhr.timeout = 120000;
    xhr.send(buf);
  });
}

async function uploadFile(it, batchId, index) {
  const init = await api('POST', '/api/m/upload/init', { batchId, index });
  const cs = init.chunkSize;
  const total = Math.max(1, Math.ceil(it.file.size / cs));
  const have = new Set(init.received || []);
  const hashes = new Array(it.file.size ? total : 0);
  const inflight = new Map();
  it.sent = 0;
  for (const n of have) it.sent += Math.min(cs, it.file.size - n * cs);
  const resumed = have.size > 0;
  updateItem(it, resumed ? 'Resuming from ' + Math.round((it.sent / it.file.size) * 100) + '%…' : 'Sending…');
  const started = performance.now();
  const base = it.sent;
  let next = 0;
  const worker = async () => {
    while (next < hashes.length) {
      const n = next++;
      const buf = await it.file.slice(n * cs, Math.min(it.file.size, (n + 1) * cs)).arrayBuffer();
      hashes[n] = await sha256Hex(buf);
      if (have.has(n)) continue;
      inflight.set(n, 0);
      await putChunk(init.uploadId, n, buf, hashes[n], (loaded) => {
        inflight.set(n, loaded);
        const live = [...inflight.values()].reduce((a, b) => a + b, 0);
        const secs = (performance.now() - started) / 1000;
        const rate = secs > 0.5 ? (it.sent + live - base) / secs : 0;
        it.liveSent = it.sent + live;
        const pct = Math.round(((it.sent + live) / it.file.size) * 100);
        it.fill.style.width = Math.min(100, ((it.sent + live) / it.file.size) * 100) + '%';
        it.note.textContent = pct + '%' + (rate ? ' · ' + fmtBytes(rate) + '/s' : '');
      });
      inflight.delete(n);
      it.sent += buf.byteLength;
      updateTotals();
    }
  };
  await Promise.all([worker(), worker(), worker()]);
  it.note.textContent = 'Verifying on computer…';
  const manifest = await sha256Hex(new TextEncoder().encode(hashes.join('')));
  const done = await api('POST', '/api/m/upload/' + init.uploadId + '/complete', { manifest });
  it.savedAs = done.name;
  it.sent = it.file.size;
}

$('pick-files').addEventListener('change', (e) => { addToQueue(e.target.files, 'file'); e.target.value = ''; });
$('pick-media').addEventListener('change', (e) => { addToQueue(e.target.files, 'file'); e.target.value = ''; });
$('pick-folder').addEventListener('change', (e) => { addToQueue(e.target.files, 'file'); e.target.value = ''; });
$('pick-audio').addEventListener('change', (e) => { addToQueue(e.target.files, 'file'); e.target.value = ''; });
$('pick-recording').addEventListener('change', (e) => {
  addToQueue(e.target.files, 'recording', { label: $('rec-label').value.trim() });
  e.target.value = '';
  switchTab('send');
});

function switchTab(name) {
  const b = document.querySelector('#tabs button[data-tab="' + name + '"]');
  if (b) b.click();
}

window.addEventListener('beforeunload', (e) => {
  if (state.busy || rec.active || (rec.blob && !rec.sent)) { e.preventDefault(); e.returnValue = ''; }
});

// ------------------------------------------------------------ downloads
async function loadShares() {
  let list = [];
  try { list = await api('GET', '/api/m/shares'); } catch (_) { return; }
  const ul = $('shares');
  ul.textContent = '';
  $('shares-empty').classList.toggle('hidden', list.length > 0);
  for (const s of list) {
    const li = el('li');
    const top = el('div', 'li-top');
    top.append(el('span', 'li-name', s.name), el('span', 'muted small', fmtBytes(s.size)));
    const bar = el('div', 'bar hidden'); const fill = el('i'); bar.append(fill);
    const row = el('div', 'row gap');
    const btn = el('button', 'primary small', 'Download');
    btn.type = 'button';
    const note = el('div', 'muted small', s.sha256 ? 'SHA-256 ' + s.sha256.slice(0, 16) + '…' : '');
    row.append(btn);
    li.append(top, bar, row, note);
    ul.append(li);
    btn.addEventListener('click', () => download(s, btn, bar, fill, note));
  }
}
$('shares-refresh').addEventListener('click', loadShares);

async function download(s, btn, bar, fill, note) {
  const url = '/api/m/download/' + encodeURIComponent(s.id);
  // Large files and folders go through the browser's own download manager
  // (resumable). Smaller files are fetched here so progress is visible.
  if (s.size > 300 * 1024 * 1024 || s.isDir) {
    const a = el('a'); a.href = url; a.download = s.name; document.body.append(a); a.click(); a.remove();
    note.textContent = 'Download started — check your notifications. If it fails, install the Jarvis certificate (see the computer) and try again.';
    return;
  }
  btn.disabled = true; bar.classList.remove('hidden'); state.busy = true; keepAwake(true);
  try {
    const res = await fetch(url, { credentials: 'same-origin' });
    if (!res.ok) throw new Error('Download failed (' + res.status + ')');
    const reader = res.body.getReader();
    const parts = []; let got = 0;
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      parts.push(value); got += value.length;
      fill.style.width = Math.min(100, (got / s.size) * 100) + '%';
      note.textContent = fmtBytes(got) + ' of ' + fmtBytes(s.size);
    }
    const blob = new Blob(parts);
    const expected = res.headers.get('X-Content-SHA256');
    if (expected) {
      const sum = await sha256Hex(await blob.arrayBuffer());
      if (sum !== expected) throw new Error('The download failed its integrity check. Try again.');
      note.textContent = 'Verified (SHA-256 matches) · saving…';
    }
    const a = el('a'); a.href = URL.createObjectURL(blob); a.download = s.name; document.body.append(a); a.click();
    setTimeout(() => { URL.revokeObjectURL(a.href); a.remove(); }, 60000);
    bar.classList.add('done'); note.textContent = (expected ? 'Verified and saved' : 'Saved') + ' to your Downloads.';
  } catch (e) {
    bar.classList.add('fail'); note.textContent = e.message;
  } finally {
    btn.disabled = false; state.busy = false; if (!rec.active) keepAwake(false);
  }
}

async function loadHistory() {
  let list = [];
  try { list = await api('GET', '/api/m/history'); } catch (_) { return; }
  const ul = $('history'); ul.textContent = '';
  $('history-empty').classList.toggle('hidden', list.length > 0);
  for (const h of list) {
    const li = el('li');
    const top = el('div', 'li-top');
    top.append(el('span', 'li-name', h.name), el('span', 'muted small', fmtBytes(h.size)));
    li.append(top, el('div', 'muted small', (h.direction === 'to_pc' ? 'Phone → computer' : 'Computer → phone') + ' · ' + (h.kind === 'recording' ? 'voice recording · ' : '') + h.status));
    ul.append(li);
  }
}
$('hist-refresh').addEventListener('click', loadHistory);

// ------------------------------------------------------------ recorder
const rec = { active: false, paused: false, mode: 'wav', bits: 24, stream: null, ctx: null, node: null, analyser: null, sink: null,
  mr: null, chunks: [], parts: [], cur: null, curLen: 0, dataBytes: 0, peaks: [], peakAcc: 0, peakN: 0, sampleRate: 48000,
  elapsed: 0, lastTick: 0, raf: 0, blob: null, ext: '.wav', mime: 'audio/wav', sent: false, clipAt: 0, flushResolve: null };

function micSupport() {
  if (!window.isSecureContext) return 'Recording needs a secure connection. Install the Jarvis certificate on this phone (instructions on your computer), or use your phone\'s recorder below.';
  if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) return 'This browser can\'t record audio. Use your phone\'s recorder below.';
  return '';
}

function initRecorderUI() {
  const sel = $('rec-format');
  if (sel.options.length) return;
  const opts = [
    ['wav24', 'WAV · 24-bit (best for editing)'],
    ['wav16', 'WAV · 16-bit (smaller)'],
  ];
  if (window.MediaRecorder) {
    if (MediaRecorder.isTypeSupported('audio/webm;codecs=opus')) {
      opts.push(['opus256', 'Compressed · WebM/Opus 256 kbps']);
      opts.push(['opus128', 'Compressed · WebM/Opus 128 kbps']);
    } else if (MediaRecorder.isTypeSupported('audio/mp4')) {
      opts.push(['mp4', 'Compressed · AAC (.m4a)']);
    }
  }
  for (const [v, t] of opts) { const o = el('option', null, t); o.value = v; sel.append(o); }
  sel.value = state.wavBits === 16 ? 'wav16' : 'wav24';
  const why = micSupport();
  if (why) { $('rec-unavailable').textContent = why; $('rec-unavailable').classList.remove('hidden'); $('rec-start').disabled = true; }
  sizeCanvas($('rec-wave')); sizeCanvas($('rec-full'));
}

function sizeCanvas(c) {
  const dpr = window.devicePixelRatio || 1;
  c.width = Math.max(300, c.clientWidth * dpr);
  c.height = (c.getAttribute('height') | 0) * dpr;
}

function setRecState(text, live) {
  const p = $('rec-state'); p.textContent = text; p.classList.toggle('live', !!live);
}

function writeWavHeader(dataBytes, rate, bits) {
  const b = new ArrayBuffer(44); const v = new DataView(b); const bps = bits / 8;
  const w = (o, s) => { for (let i = 0; i < s.length; i++) v.setUint8(o + i, s.charCodeAt(i)); };
  w(0, 'RIFF'); v.setUint32(4, 36 + dataBytes, true); w(8, 'WAVE'); w(12, 'fmt ');
  v.setUint32(16, 16, true); v.setUint16(20, 1, true); v.setUint16(22, 1, true); v.setUint32(24, rate, true);
  v.setUint32(28, rate * bps, true); v.setUint16(32, bps, true); v.setUint16(34, bits, true); w(36, 'data'); v.setUint32(40, dataBytes, true);
  return b;
}

const PART_SAMPLES = 48000 * 5; // ~5 s per Blob part keeps memory low on long takes

function newPart() {
  rec.cur = new Uint8Array(PART_SAMPLES * (rec.bits / 8));
  rec.curLen = 0;
}

function flushPart() {
  if (rec.cur && rec.curLen) rec.parts.push(new Blob([rec.cur.subarray(0, rec.curLen)]));
  newPart();
}

function pushSamples(f32) {
  const bps = rec.bits / 8;
  for (let i = 0; i < f32.length; i++) {
    let s = f32[i];
    if (s > 1) s = 1; else if (s < -1) s = -1;
    const a = Math.abs(s);
    if (a > rec.peakAcc) rec.peakAcc = a;
    if (++rec.peakN === 1024) { rec.peaks.push(rec.peakAcc); rec.peakAcc = 0; rec.peakN = 0; }
    if (a > 0.985) rec.clipAt = performance.now();
    if (rec.curLen + bps > rec.cur.length) flushPart();
    if (bps === 2) {
      const v = s < 0 ? s * 0x8000 : s * 0x7fff;
      const x = Math.round(v);
      rec.cur[rec.curLen++] = x & 0xff; rec.cur[rec.curLen++] = (x >> 8) & 0xff;
    } else {
      const v = s < 0 ? s * 0x800000 : s * 0x7fffff;
      const x = Math.round(v);
      rec.cur[rec.curLen++] = x & 0xff; rec.cur[rec.curLen++] = (x >> 8) & 0xff; rec.cur[rec.curLen++] = (x >> 16) & 0xff;
    }
  }
  rec.dataBytes += f32.length * bps;
}

async function startRecording() {
  const fmt = $('rec-format').value;
  rec.mode = fmt.startsWith('wav') ? 'wav' : 'mr';
  rec.bits = fmt === 'wav16' ? 16 : 24;
  $('rec-msg').textContent = '';
  try {
    rec.stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: $('rec-ns').checked, autoGainControl: $('rec-agc').checked, channelCount: 1 } });
  } catch (e) {
    const w = $('rec-unavailable');
    w.textContent = e && e.name === 'NotAllowedError' ? 'Microphone access was blocked. Allow it in your browser\'s site settings (tap the icon left of the address), or use your phone\'s recorder below.' : 'Couldn\'t open the microphone: ' + (e && e.message ? e.message : e);
    w.classList.remove('hidden');
    return;
  }
  rec.ctx = new (window.AudioContext || window.webkitAudioContext)();
  await rec.ctx.resume();
  rec.sampleRate = rec.ctx.sampleRate;
  const src = rec.ctx.createMediaStreamSource(rec.stream);
  rec.analyser = rec.ctx.createAnalyser();
  rec.analyser.fftSize = 2048;
  src.connect(rec.analyser);
  rec.peaks = []; rec.peakAcc = 0; rec.peakN = 0; rec.parts = []; rec.chunks = []; rec.dataBytes = 0; rec.blob = null; rec.sent = false;
  if (rec.mode === 'wav') {
    newPart();
    rec.sink = rec.ctx.createGain(); rec.sink.gain.value = 0; rec.sink.connect(rec.ctx.destination);
    if (rec.ctx.audioWorklet) {
      await rec.ctx.audioWorklet.addModule('/recorder-worklet.js');
      rec.node = new AudioWorkletNode(rec.ctx, 'jarvis-recorder');
      rec.node.port.onmessage = (e) => {
        if (e.data.flush && rec.flushResolve) { if (!rec.paused) pushSamples(e.data.samples); rec.flushResolve(); rec.flushResolve = null; return; }
        if (rec.active && !rec.paused) pushSamples(e.data.samples);
      };
    } else {
      rec.node = rec.ctx.createScriptProcessor(4096, 1, 1);
      rec.node.onaudioprocess = (e) => { if (rec.active && !rec.paused) pushSamples(new Float32Array(e.inputBuffer.getChannelData(0))); };
    }
    src.connect(rec.node); rec.node.connect(rec.sink);
    rec.ext = '.wav'; rec.mime = 'audio/wav';
  } else {
    let mime = 'audio/webm;codecs=opus', bps = fmt === 'opus256' ? 256000 : 128000;
    if (fmt === 'mp4') { mime = 'audio/mp4'; bps = 192000; }
    rec.mr = new MediaRecorder(rec.stream, { mimeType: mime, audioBitsPerSecond: bps });
    rec.mime = rec.mr.mimeType || mime;
    rec.ext = rec.mime.includes('mp4') ? '.m4a' : rec.mime.includes('ogg') ? '.ogg' : '.webm';
    rec.mr.ondataavailable = (e) => { if (e.data && e.data.size) rec.chunks.push(e.data); };
    rec.mr.start(1000);
  }
  rec.active = true; rec.paused = false; rec.elapsed = 0; rec.lastTick = performance.now();
  keepAwake(true);
  $('rec-start').classList.add('on'); $('rec-start').setAttribute('aria-label', 'Stop');
  $('rec-pause').classList.remove('hidden'); $('rec-stop').classList.remove('hidden'); $('rec-pause').textContent = 'Pause';
  $('rec-format').disabled = true; $('rec-ns').disabled = true; $('rec-agc').disabled = true;
  setRecState('● Recording', true);
  draw();
}

function pauseResume() {
  if (!rec.active) return;
  rec.paused = !rec.paused;
  if (rec.mr) { if (rec.paused) rec.mr.pause(); else rec.mr.resume(); }
  rec.lastTick = performance.now();
  $('rec-pause').textContent = rec.paused ? 'Resume' : 'Pause';
  setRecState(rec.paused ? 'Paused' : '● Recording', !rec.paused);
}

async function stopRecording() {
  if (!rec.active) return;
  cancelAnimationFrame(rec.raf);
  if (rec.mode === 'wav') {
    if (rec.node && rec.node.port) {
      await new Promise((res) => { rec.flushResolve = res; rec.node.port.postMessage('flush'); setTimeout(res, 400); });
    }
    flushPart();
    rec.blob = new Blob([writeWavHeader(rec.dataBytes, rec.sampleRate, rec.bits), ...rec.parts], { type: 'audio/wav' });
    rec.parts = [];
    rec.elapsed = (rec.dataBytes / (rec.bits / 8) / rec.sampleRate) * 1000;
  } else {
    await new Promise((res) => { rec.mr.onstop = res; rec.mr.stop(); });
    rec.blob = new Blob(rec.chunks, { type: rec.mime });
    rec.chunks = [];
  }
  rec.active = false;
  try { rec.stream.getTracks().forEach((t) => t.stop()); } catch (_) {}
  try { await rec.ctx.close(); } catch (_) {}
  rec.node = null; rec.mr = null;
  keepAwake(state.busy);
  $('rec-start').classList.remove('on');
  $('rec-pause').classList.add('hidden'); $('rec-stop').classList.add('hidden');
  $('rec-format').disabled = false; $('rec-ns').disabled = false; $('rec-agc').disabled = false;
  setRecState('Review');
  showReview();
}

function showReview() {
  $('rec-controls').classList.add('hidden');
  $('rec-review').classList.remove('hidden');
  const url = URL.createObjectURL(rec.blob);
  if ($('rec-audio').src) URL.revokeObjectURL($('rec-audio').src);
  $('rec-audio').src = url;
  const name = 'Voice-over ' + new Date().toISOString().slice(0, 19).replace('T', ' ').replace(/:/g, '-') + rec.ext;
  $('rec-save').href = url; $('rec-save').download = name;
  const fmt = rec.mode === 'wav' ? 'WAV ' + rec.bits + '-bit, ' + (rec.sampleRate / 1000) + ' kHz mono' : rec.mime.split(';')[0].replace('audio/', '').toUpperCase() + ' (compressed — Jarvis can convert it to WAV on your computer)';
  $('rec-info').textContent = fmtTime(rec.elapsed) + ' · ' + fmtBytes(rec.blob.size) + ' · ' + fmt;
  sizeCanvas($('rec-full'));
  drawFull();
}

function drawFull() {
  const c = $('rec-full'); const g = c.getContext('2d');
  const cs = getComputedStyle(document.documentElement);
  g.clearRect(0, 0, c.width, c.height);
  g.fillStyle = cs.getPropertyValue('--accent').trim() || '#3f9ff1';
  const peaks = rec.peaks.length ? rec.peaks : [0];
  const mid = c.height / 2;
  for (let x = 0; x < c.width; x++) {
    const i0 = Math.floor((x / c.width) * peaks.length), i1 = Math.max(i0 + 1, Math.floor(((x + 1) / c.width) * peaks.length));
    let m = 0; for (let i = i0; i < i1 && i < peaks.length; i++) m = Math.max(m, peaks[i]);
    const h = Math.max(1, m * mid);
    g.fillRect(x, mid - h, 1, h * 2);
  }
  if (rec.mode !== 'wav') { g.fillStyle = cs.getPropertyValue('--muted'); g.font = (12 * (window.devicePixelRatio || 1)) + 'px system-ui'; }
}

function draw() {
  const c = $('rec-wave'); const g = c.getContext('2d');
  const buf = new Float32Array(rec.analyser.fftSize);
  const cs = getComputedStyle(document.documentElement);
  const accent = cs.getPropertyValue('--accent').trim() || '#3f9ff1';
  const tick = () => {
    const now = performance.now();
    if (!rec.paused) rec.elapsed += now - rec.lastTick;
    rec.lastTick = now;
    $('rec-timer').textContent = fmtTime(rec.elapsed);
    rec.analyser.getFloatTimeDomainData(buf);
    let sum = 0, peak = 0;
    for (let i = 0; i < buf.length; i++) { sum += buf[i] * buf[i]; peak = Math.max(peak, Math.abs(buf[i])); }
    if (rec.mode !== 'wav') { // keep a coarse waveform for compressed takes too
      if (!rec.paused) rec.peaks.push(peak);
      if (peak > 0.985) rec.clipAt = now;
    }
    const db = 20 * Math.log10(Math.sqrt(sum / buf.length) || 1e-6);
    $('rec-level').style.width = Math.max(0, Math.min(100, ((db + 60) / 60) * 100)) + '%';
    $('rec-clip').textContent = now - rec.clipAt < 1500 ? 'Too loud — move the phone a little further away.' : (rec.mode === 'wav' && rec.elapsed > 55 * 60000 ? 'Long take — consider stopping soon to keep memory free.' : '');
    g.clearRect(0, 0, c.width, c.height);
    g.strokeStyle = rec.paused ? cs.getPropertyValue('--muted') : accent;
    g.lineWidth = 2 * (window.devicePixelRatio || 1);
    g.beginPath();
    for (let x = 0; x < c.width; x++) {
      const v = buf[Math.floor((x / c.width) * buf.length)];
      const y = c.height / 2 + v * (c.height / 2) * 0.95;
      if (x) g.lineTo(x, y); else g.moveTo(x, y);
    }
    g.stroke();
    rec.raf = requestAnimationFrame(tick);
  };
  tick();
}

$('rec-start').addEventListener('click', () => { if (rec.active) stopRecording(); else startRecording(); });
$('rec-pause').addEventListener('click', pauseResume);
$('rec-stop').addEventListener('click', stopRecording);
$('rec-redo').addEventListener('click', () => {
  if (rec.blob && !rec.sent && !confirm('Discard this recording and start again?')) return;
  rec.blob = null; rec.peaks = [];
  $('rec-review').classList.add('hidden'); $('rec-controls').classList.remove('hidden');
  $('rec-timer').textContent = '00:00.0'; setRecState('Ready');
  const g = $('rec-wave').getContext('2d'); g.clearRect(0, 0, $('rec-wave').width, $('rec-wave').height);
});
$('rec-send').addEventListener('click', () => {
  if (!rec.blob) return;
  const file = new File([rec.blob], 'recording' + rec.ext, { type: rec.mime, lastModified: Date.now() });
  addToQueue([file], 'recording', { label: $('rec-label').value.trim(), durationMs: rec.elapsed, sampleRate: rec.sampleRate });
  rec.sent = true;
  $('rec-msg').textContent = 'Sending to your computer — see progress on the Send tab.';
  $('rec-msg').className = 'msg ok';
  switchTab('send');
});
window.addEventListener('resize', () => { if (!rec.active) { sizeCanvas($('rec-wave')); if (rec.blob) { sizeCanvas($('rec-full')); drawFull(); } } });

poll();

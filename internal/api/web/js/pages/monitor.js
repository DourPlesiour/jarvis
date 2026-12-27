// Live Monitor: what uses the processor and memory right now.
import { html, isMac, useState, useEffect, useRef, Page, Card, Btn, Icon, Table, ErrorBox, Loading, confirmBox, get, post, bytes, pct, num, uptime, toast, toastError, reveal } from '../core.js';

function Graph({ points, color }) {
  const n = 60, w = 300, h = 64;
  const xy = points.map((p, i) => [w - (points.length - 1 - i) * (w / (n - 1)), h - 2 - (Math.min(100, p) / 100) * (h - 4)]);
  const line = xy.map((p) => p.map((v) => v.toFixed(1)).join(',')).join(' ');
  return html`<div class="live-g"><svg viewBox=${`0 0 ${w} ${h}`} preserveAspectRatio="none" aria-hidden="true"><line x1="0" x2=${w} y1=${h - 1} y2=${h - 1} stroke="var(--border)" />
    ${xy.length > 1 && html`<polygon points=${`${xy[0][0]},${h} ${line} ${w},${h}`} fill=${color} opacity=".13" /><polyline points=${line} fill="none" stroke=${color} stroke-width="2" vector-effect="non-scaling-stroke" />`}</svg></div>`;
}

export function Monitor({ ctx }) {
  const [d, setD] = useState(null);
  const [err, setErr] = useState(null);
  const [paused, setPaused] = useState(false);
  const [q, setQ] = useState('');
  const hist = useRef({ cpu: [], mem: [] });
  const load = async () => {
    try {
      const r = await get('/api/monitor');
      const cpu = Math.min(100, r.programs.reduce((a, p) => a + p.cpu, 0));
      if (!r.warming) hist.current.cpu = [...hist.current.cpu, cpu].slice(-60);
      hist.current.mem = [...hist.current.mem, r.system.memLoad].slice(-60);
      setD({ ...r, cpu }); setErr(null);
    } catch (e) { setErr(e); }
  };
  useEffect(() => {
    if (paused) return undefined;
    let live = true, t;
    const loop = async () => { if (!document.hidden) await load(); if (live) t = setTimeout(loop, 2000); };
    loop();
    return () => { live = false; clearTimeout(t); };
  }, [paused]);
  if (err && !d) return html`<${ErrorBox} err=${err} retry=${load} />`;
  if (!d) return html`<${Loading} />`;
  const s = d.system;
  const end = async (p) => {
    if (!(await confirmBox({ title: `End ${p.name}?`, danger: true, confirmText: 'End program', body: html`<p>${p.count > 1 ? `All ${p.count} processes of this program close at once.` : 'The program closes at once.'} <b>Unsaved work in it is lost.</b></p><p class="mono small muted">${p.path}</p>` }))) return;
    try { await post('/api/monitor/end', { path: p.path }); toast(p.name + ' ended', 'ok'); load(); } catch (e) { toastError(e); }
  };
  const rows = d.programs.filter((p) => !q || (p.name + p.path).toLowerCase().includes(q.toLowerCase()));
  return html`<${Page} title="Live Monitor" sub="Programs grouped together, biggest memory use first. Readings stay on this PC and aren't stored."
    actions=${html`<input class="inp" placeholder="Filter programs" aria-label="Filter programs" value=${q} onInput=${(e) => setQ(e.target.value)} /><${Btn} icon=${paused ? 'play' : 'pause'} onClick=${() => setPaused(!paused)}>${paused ? 'Resume' : 'Pause'}</${Btn}>`}>
    <div class="meters">
      <${Card} cls="stat"><span class="k">Processor</span><span class="v">${d.warming ? '…' : pct(d.cpu)}</span><span class="s">${s.cpuCount} threads</span><${Graph} points=${hist.current.cpu} color="var(--accent)" /></${Card}>
      <${Card} cls="stat"><span class="k">Memory</span><span class="v">${pct(s.memLoad)}</span><span class="s">${bytes(s.memTotal - s.memAvail)} of ${bytes(s.memTotal)}</span><${Graph} points=${hist.current.mem} color="var(--l4)" /></${Card}>
      <${Card} cls="stat"><span class="k">Running</span><span class="v">${num(d.programs.length)} programs</span><span class="s">${num(d.total)} processes · on for ${uptime(s.uptimeSec || 0)}</span>
        ${!isMac && html`<p class="small muted mt">Starting too much with Windows? <a onClick=${() => ctx.nav('startup')}>Review startup programs</a></p>`}</${Card}>
    </div>
    <div class="mt"><${Table} rows=${rows} rowKey=${(p) => p.path || p.name} limit=${60} cols=${[
      { key: 'name', label: 'Program', render: (p) => html`<b>${p.name}</b>${p.count > 1 ? html` <span class="faint">× ${p.count}</span>` : ''}`, title: (p) => p.path },
      { key: 'cpu', label: 'Processor', cls: 'num', desc: true, render: (p) => (d.warming ? '…' : p.cpu >= 0.05 ? p.cpu.toFixed(1) + '%' : '—') },
      { key: 'memory', label: 'Memory', cls: 'num', desc: true, render: (p) => bytes(p.memory) },
      { label: '', cls: 'acts', render: (p) => html`${p.path && html`<${Btn} size="sm" kind="ghost" icon="folder-open" title="Show file" onClick=${() => reveal(p.path)} />`}
        ${p.protected ? html`<span class="faint small" title=${p.why}><${Icon} n="lock" cls="sm" /> Protected</span>` : html`<${Btn} size="sm" kind="ghost danger" onClick=${() => end(p)}>End</${Btn}>`}` }]} /></div>
  </${Page}>`;
}

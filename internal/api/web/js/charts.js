// Charts: hand-made SVG, offline, readable in light and dark.
import { html, useState, Count } from './core.js';

const TAU = Math.PI * 2;
export const slot = (i) => `var(--c${(i % 8) + 1})`;

/** Keeps the largest rows and folds the rest into "Other". */
export function fold(rows, max = 6) {
  const list = rows.filter((r) => r.value > 0).sort((a, b) => b.value - a.value);
  if (list.length <= max) return list.map((r, i) => ({ ...r, color: r.color || slot(i) }));
  const rest = list.slice(max - 1);
  return [...list.slice(0, max - 1).map((r, i) => ({ ...r, color: r.color || slot(i) })),
    { name: `${rest.length} more`, value: rest.reduce((a, r) => a + r.value, 0), color: 'var(--c0)', other: true }];
}

/** Pie chart with a hole: the total in the middle, names and values beside it. */
export function Donut({ rows, format, label = 'Total', max = 6, onPick }) {
  const [at, setAt] = useState(-1);
  const list = fold(rows, max);
  const total = list.reduce((a, r) => a + r.value, 0);
  if (!total) return null;
  const R = 42, L = TAU * R, gap = list.length > 1 ? 1.6 : 0;
  const pct = (v) => { const p = (v / total) * 100; return p < 1 ? '<1%' : Math.round(p) + '%'; };
  let acc = 0;
  const arcs = list.map((r, i) => {
    const len = (r.value / total) * L, off = acc; acc += len;
    return html`<circle cx="50" cy="50" r=${R} stroke=${r.color} class=${at >= 0 && at !== i ? 'dim' : ''} stroke-dasharray=${`${Math.max(0.6, len - gap)} ${L}`} stroke-dashoffset=${-off}
      onMouseEnter=${() => setAt(i)} onMouseLeave=${() => setAt(-1)} onClick=${() => onPick && !r.other && onPick(r)}><title>${r.name}: ${format(r.value)} (${pct(r.value)})</title></circle>`;
  });
  const cur = at >= 0 ? list[at] : null;
  return html`<div class="donut"><div class="pie"><svg viewBox="0 0 100 100" role="img" aria-label=${list.map((r) => `${r.name} ${pct(r.value)}`).join(', ')}><g transform="rotate(-90 50 50)">${arcs}</g></svg>
      <div class="mid"><span class="ellip">${cur ? cur.name : label}</span><b><${Count} v=${format(cur ? cur.value : total, true)} /></b>${cur && html`<span>${pct(cur.value)}</span>`}</div></div>
    <ul class="keys">${list.map((r, i) => html`<li class=${(onPick && !r.other ? 'click ' : '') + (at === i ? 'on' : '')} onMouseEnter=${() => setAt(i)} onMouseLeave=${() => setAt(-1)} onClick=${() => onPick && !r.other && onPick(r)}>
      <i style=${{ background: r.color }}></i><span class="grow ellip" title=${r.name}>${r.name}</span><span class="faint">${pct(r.value)}</span><b>${format(r.value)}</b></li>`)}</ul></div>`;
}

/** Columns per period with one or two series, a tooltip and an optional click. */
export function Columns({ data, series, format, tick, height = 200, onPick, label }) {
  const [at, setAt] = useState(-1);
  const W = 640, H = height, pl = 46, pb = 24, pt = 10, plot = W - pl - 6;
  const top = nice(Math.max(1, ...data.flatMap((d) => series.map((s) => d[s.key] || 0))));
  const least = Math.min(0, ...data.flatMap((d) => series.map((s) => d[s.key] || 0))), low = least < 0 ? -nice(-least) : 0;
  const bw = plot / data.length, y = (v) => H - pb - ((v - low) / (top - low)) * (H - pb - pt), y0 = y(0);
  const w = Math.min(22, Math.max(3, (bw - 8 - 2 * (series.length - 1)) / series.length)), group = w * series.length + 2 * (series.length - 1);
  const col = (x, v, c, cls) => { const h = Math.abs(y0 - y(v)), k = v < 0 ? -1 : 1; if (h <= 0.4) return null; const r = Math.min(4, w / 2, h); return html`<path class=${cls} fill=${c} d=${`M${x},${y0}V${y0 - k * (h - r)}q0,${-k * r} ${r},${-k * r}h${w - 2 * r}q${r},0 ${r},${k * r}V${y0}Z`} />`; };
  const d = data[at];
  return html`<div class="cols"><svg viewBox=${`0 0 ${W} ${H}`} role="img" aria-label=${label} onMouseLeave=${() => setAt(-1)}>
      ${(low ? [low, 0, top].filter((v) => !v || Math.abs(y(v) - y0) > 14) : [0, top / 2, top]).map((v) => html`<g><line x1=${pl} x2=${W - 6} y1=${y(v)} y2=${y(v)} class="gl" /><text x=${pl - 7} y=${y(v) + 3.5} text-anchor="end">${v < 0 ? '−' : ''}${tick(v)}</text></g>`)}
      ${data.map((r, i) => { const x0 = pl + i * bw + (bw - group) / 2; return html`<g class=${(onPick ? 'click ' : '') + (at >= 0 && at !== i ? 'dim' : '')} onMouseEnter=${() => setAt(i)} onClick=${() => onPick && onPick(r)}>
        <rect x=${pl + i * bw} y="0" width=${bw} height=${H} fill="transparent" />${series.map((s, k) => col(x0 + k * (w + 2), r[s.key] || 0, s.color, ''))}
        <text x=${pl + i * bw + bw / 2} y=${H - 7} text-anchor="middle">${r.label}</text></g>`; })}
    </svg>${d && html`<div class="tip" style=${at < data.length / 2 ? { left: `calc(${((pl + (at + 1) * bw) / W) * 100}% + 4px)` } : { right: `calc(${(1 - (pl + at * bw) / W) * 100}% + 4px)` }}><b>${d.title || d.label}</b>
      ${series.map((s) => html`<div><i style=${{ background: s.color }}></i>${s.name}<b>${format(d[s.key] || 0)}</b></div>`)}</div>`}</div>`;
}
const nice = (v) => { const p = 10 ** Math.floor(Math.log10(v)); return [1, 1.5, 2, 3, 4, 5, 6, 8, 10].map((m) => m * p).find((x) => x >= v) || v; };

export function Legend({ series }) { return html`<span class="legend">${series.map((s) => html`<span><i style=${{ background: s.color }}></i>${s.name}</span>`)}</span>`; }

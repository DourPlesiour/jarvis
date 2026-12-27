// Movement: every animation in Jarvis lives here or in the "motion" part of
// styles.css. All of it can be interrupted, none of it hides content, and it
// stops when Windows or the switch in Settings asks for less movement.
import { useEffect, useLayoutEffect, useRef, useState } from '../vendor/hooks.js';

const less = window.matchMedia('(prefers-reduced-motion: reduce)');
export const setCalm = (on) => { document.documentElement.dataset.calm = on ? '1' : ''; };
export const still = () => less.matches || document.documentElement.dataset.calm === '1' || document.hidden;
const EASE = 'cubic-bezier(.22,.8,.24,1)';
const move = (el, frames, o) => (still() || !el.animate ? null : el.animate(frames, { duration: 320, easing: EASE, ...o }));

// the last place you clicked: windows and flying items start there
const at = { x: innerWidth / 2, y: innerHeight / 2, t: 0 };
window.addEventListener('pointerdown', (e) => { at.x = e.clientX; at.y = e.clientY; at.t = Date.now(); }, true);
const origin = () => (Date.now() - at.t < 1500 ? at : { x: innerWidth / 2, y: innerHeight / 2 });

/** Slides a marker under the chosen button. Put it last inside the row. */
export function useGlide(ref) {
  const was = useRef(false);
  const place = () => {
    const i = ref.current, box = i && i.parentElement;
    if (!box) return;
    const on = box.querySelector(':scope > .on');
    if (!on) { i.style.opacity = 0; was.current = false; return; }
    if (!was.current) { i.style.transition = 'none'; }
    i.style.opacity = 1; i.style.width = on.offsetWidth + 'px'; i.style.height = on.offsetHeight + 'px';
    i.style.transform = `translate(${on.offsetLeft}px, ${on.offsetTop}px)`;
    if (!was.current) { i.getBoundingClientRect(); i.style.transition = ''; was.current = true; }
  };
  useLayoutEffect(place);
  useEffect(() => {
    if (!window.ResizeObserver || !ref.current) return undefined;
    const o = new ResizeObserver(() => { was.current = false; place(); });
    o.observe(ref.current.parentElement);
    return () => o.disconnect();
  }, []);
}

/** Counts from the old figure to the new one and always ends on the exact text. */
export function useCount(text) {
  const s = String(text ?? '');
  const [show, setShow] = useState(s);
  const last = useRef(null); // the figure on screen right now
  useLayoutEffect(() => {
    const m = s.match(/\d[\d,]*(\.\d+)?/);
    const to = m ? parseFloat(m[0].replace(/,/g, '')) : NaN;
    const from = last.current == null ? 0 : last.current;
    if (isNaN(to) || from === to || still()) { last.current = isNaN(to) ? null : to; setShow(s); return undefined; }
    const dp = m[1] ? m[1].length - 1 : 0, comma = m[0].includes(',') || to >= 1000, t0 = performance.now(), D = 650;
    const put = (v) => { last.current = v; return s.slice(0, m.index) + v.toLocaleString('en-US', { minimumFractionDigits: dp, maximumFractionDigits: dp, useGrouping: comma }) + s.slice(m.index + m[0].length); };
    let id = 0;
    const step = (t) => {
      const p = Math.min(1, Math.max(0, (t - t0) / D));
      if (p >= 1) { last.current = to; setShow(s); return; }
      setShow(put(from + (to - from) * (1 - (1 - p) ** 4)));
      id = requestAnimationFrame(step);
    };
    setShow(put(from)); id = requestAnimationFrame(step);
    const end = setTimeout(() => { cancelAnimationFrame(id); last.current = to; setShow(s); }, D + 250); // even if the window was hidden
    return () => { cancelAnimationFrame(id); clearTimeout(end); };
  }, [s]);
  return show;
}

/** Rows glide to their new place when the order changes. Rows need data-k. */
export function useFlip(ref, dep) {
  const old = useRef(new Map());
  const seen = useRef(dep);
  useLayoutEffect(() => {
    if (!ref.current) { old.current = new Map(); return; }
    const now = new Map(), rows = [...ref.current.querySelectorAll('[data-k]')].slice(0, 200);
    const go = seen.current !== dep && !still();
    seen.current = dep;
    for (const el of rows) {
      const p = { x: el.offsetLeft, y: el.offsetTop }, o = old.current.get(el.dataset.k);
      now.set(el.dataset.k, p);
      if (go && o && (o.x !== p.x || o.y !== p.y)) move(el, [{ transform: `translate(${o.x - p.x}px, ${o.y - p.y}px)` }, { transform: 'none' }]);
    }
    old.current = now;
  });
}

/** Windows grow from the place you clicked. */
export function growFrom(el) {
  if (!el) return;
  const o = origin(), b = el.getBoundingClientRect();
  el.style.transformOrigin = `${Math.round(o.x - b.left)}px ${Math.round(o.y - b.top)}px`;
}

/** Sends a small icon from where you clicked into a menu item. */
export function fly(target, icon = 'check') {
  const to = document.querySelector(`[data-nav="${target}"]`);
  if (!to || still()) return;
  const o = origin(), b = to.getBoundingClientRect(), tx = b.left + 22, ty = b.top + b.height / 2;
  const el = document.createElement('div');
  el.className = 'flyer'; el.setAttribute('aria-hidden', 'true');
  el.innerHTML = `<svg class="i"><use href="/icons.svg#i-${icon}"/></svg>`;
  document.body.appendChild(el);
  const x = (v) => v - 17, mid = { x: (o.x + tx) / 2, y: Math.min(o.y, ty) - 70 };
  const pt = (p) => { const q = 1 - p; return [q * q * o.x + 2 * q * p * mid.x + p * p * tx, q * q * o.y + 2 * q * p * mid.y + p * p * ty]; };
  const frames = Array.from({ length: 13 }, (_, i) => { const p = i / 12, [px, py] = pt(p); return { transform: `translate(${x(px)}px, ${x(py)}px) scale(${1.1 - p * 0.65})`, opacity: p > 0.92 ? 0.3 : 1 }; });
  const a = move(el, frames, { duration: 620, easing: 'cubic-bezier(.5,.05,.3,1)' });
  const done = () => { el.remove(); };
  if (!a) { done(); return; }
  a.onfinish = () => { done(); move(to, [{ scale: 1 }, { scale: 1.05 }, { scale: 1 }], { duration: 260 }); };
  setTimeout(done, 1500);
}

/** Drag to reorder: calls onMove(from, to) while dragging and onDrop at the end. */
export function dragProps(key, { onMove, onDrop }) {
  return {
    draggable: true,
    onDragStart: (e) => { e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/x-jarvis', String(key)); dragProps.key = key; const el = e.currentTarget; setTimeout(() => el.classList.add('dragging')); },
    onDragOver: (e) => { if (dragProps.key == null) return; e.preventDefault(); e.dataTransfer.dropEffect = 'move'; if (dragProps.key !== key && Date.now() - (dragProps.t || 0) > 170) { dragProps.t = Date.now(); onMove(dragProps.key, key); } },
    onDrop: (e) => { if (dragProps.key != null) e.preventDefault(); },
    onDragEnd: (e) => { e.currentTarget.classList.remove('dragging'); dragProps.key = null; onDrop(); },
  };
}

/* ------------------------------------------------ things that listen everywhere */

// pointer light on cards, and main buttons that lean towards the pointer
let raf = 0, ptr = null, leaning = null;
window.addEventListener('pointermove', (e) => {
  if (e.pointerType === 'touch') return;
  ptr = e; if (!raf) raf = requestAnimationFrame(follow);
}, { passive: true });
function follow() {
  raf = 0;
  const e = ptr, t = e.target;
  if (!t || !t.closest || less.matches || document.documentElement.dataset.calm === '1') return;
  const card = t.closest('.card, .lib-i, .tile');
  if (card) { const b = card.getBoundingClientRect(); card.style.setProperty('--sx', e.clientX - b.left + 'px'); card.style.setProperty('--sy', e.clientY - b.top + 'px'); }
  let best = null, dist = 1;
  for (const b of document.querySelectorAll('.btn.primary:not(:disabled)')) {
    const r = b.getBoundingClientRect(), dx = e.clientX - (r.left + r.width / 2), dy = e.clientY - (r.top + r.height / 2);
    const d = Math.hypot(dx / (r.width / 2 + 26), dy / (r.height / 2 + 22));
    if (d < dist) { dist = d; best = [b, dx, dy, r]; }
  }
  if (leaning && (!best || best[0] !== leaning)) { leaning.style.translate = ''; leaning = null; }
  if (best) { leaning = best[0]; leaning.style.translate = `${Math.max(-4, Math.min(4, best[1] * 0.12)).toFixed(1)}px ${Math.max(-3, Math.min(3, best[2] * 0.16)).toFixed(1)}px`; }
}
document.documentElement.addEventListener('pointerleave', () => { if (leaning) { leaning.style.translate = ''; leaning = null; } });

// cards further down rise as you scroll to them; they are never hidden first
if (window.IntersectionObserver) {
  const io = new IntersectionObserver((list) => {
    for (const x of list) {
      if (!x.isIntersecting) continue;
      io.unobserve(x.target);
      if (x.target._below) move(x.target, [{ opacity: 0, transform: 'translateY(18px)' }, { opacity: 1, transform: 'none' }], { duration: 420 });
    }
  });
  const watch = (el) => { if (el._seen) return; el._seen = true; el._below = el.getBoundingClientRect().top > innerHeight; if (el._below) io.observe(el); };
  new MutationObserver((ms) => {
    for (const m of ms) for (const n of m.addedNodes) {
      if (n.nodeType !== 1 || !n.closest('.content')) continue;
      if (n.classList.contains('card')) watch(n); else n.querySelectorAll('.card').forEach(watch);
    }
  }).observe(document.documentElement, { childList: true, subtree: true });
}

// fields: a tick when an answer is fine, words when it is not
const field = (e) => { const f = e.target.closest && e.target.closest('label.fld'); return f && f.querySelectorAll('.inp').length === 1 && e.target.matches('.inp') && !e.target.readOnly ? f : null; };
window.addEventListener('input', (e) => {
  const f = field(e); if (!f) return;
  const ok = e.target.value !== '' && e.target.validity.valid;
  f.classList.toggle('good', ok);
  if (ok || e.target.value === '') { f.classList.remove('wrong'); delete f.dataset.msg; }
}, true);
window.addEventListener('focusout', (e) => {
  const f = field(e); if (!f || e.target.validity.valid) return;
  f.classList.add('wrong'); f.dataset.msg = e.target.validationMessage;
}, true);

// the page title and its buttons follow you down the page
window.addEventListener('scroll', (e) => { const t = e.target; if (t.classList && t.classList.contains('content')) t.classList.toggle('scrolled', t.scrollTop > 14); }, true);

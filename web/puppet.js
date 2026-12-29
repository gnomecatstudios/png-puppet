// Shared: avatar data helpers and the on-screen puppet used by every page.
export const SLOTS = [
  ['idle', 'Quiet'], ['talk', 'Talking'], ['blink', 'Blinking'], ['blinktalk', 'Blinking + talking'],
];
export const TRIGGERS = [
  ['any', 'Any face'], ['neutral', 'Normal face'], ['happy', 'Smile'], ['surprised', 'Raise eyebrows'], ['angry', 'Frown with brows'],
  ['sad', 'Mouth corners down'], ['pucker', 'Pucker lips'], ['winkLeft', 'Wink left eye'], ['winkRight', 'Wink right eye'], ['wink', 'Wink either eye'], ['eyesShut', 'Hold eyes shut'], ['manual', 'Only when I tap it'],
];
// Left and right are the person's own. An empty list on a layer means any position.
export const HEADS = [
  ['center', 'Center'], ['left', 'Turned left'], ['right', 'Turned right'], ['up', 'Looking up'], ['down', 'Looking down'],
  ['tiltLeft', 'Tilted left'], ['tiltRight', 'Tilted right'],
];
export const uid = () => Array.from(crypto.getRandomValues(new Uint8Array(6)), b => b.toString(16).padStart(2, '0')).join('');
export const emptySlots = () => ({ idle: [], talk: [], blink: [], blinktalk: [] });
export const newLayer = (name, trigger, head = []) => ({ id: uid(), name, trigger, head, overlay: false, slots: emptySlots() });
export const newAvatar = name => ({
  id: uid(), name, fps: 6, bounce: true, follow: true, breathe: true,
  layers: [newLayer('Normal', 'neutral')],
});
export const newConfig = () => { const a = newAvatar('My PNGtuber'); return { avatars: [a], active: a.id }; };
export const activeAvatar = c => c && (c.avatars.find(a => a.id === c.active) || c.avatars[0]);
// Settings of the stream overlay, with a value for everything.
export const overlayOf = c => ({ name: activeAvatar(c)?.name || '', text: '', color: '#ffb35c', frame: 'card', side: 'right', size: 45, ...c.overlay });
export const hasPictures = e => SLOTS.some(([s]) => e.slots[s].length);

export async function api(path, method = 'GET', body) {
  const raw = body instanceof Blob;
  const r = await fetch(path, {
    method, credentials: 'same-origin',
    headers: body && !raw ? { 'Content-Type': 'application/json' } : {},
    body: raw ? body : body && JSON.stringify(body),
  });
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(data.error || 'Request failed'), { status: r.status });
  return data;
}

// Missing pictures fall back to the closest one that exists.
const FALLBACK = {
  idle: ['idle', 'blink', 'talk', 'blinktalk'], talk: ['talk', 'idle', 'blinktalk', 'blink'],
  blink: ['blink', 'idle', 'talk', 'blinktalk'], blinktalk: ['blinktalk', 'talk', 'blink', 'idle'],
};

const headFits = (l, head) => !l.head?.length || l.head.includes(head);
// Which layers show: the one best match, plus every matching "on top" layer.
export function pickLayers(avatar, trig, head, pin) {
  const all = (avatar?.layers || []).filter(hasPictures), base = all.filter(l => !l.overlay);
  const score = l => (l.trigger === trig ? 4 : l.trigger === 'any' ? 1 : l.trigger === 'neutral' ? .5 : l.trigger === 'manual' ? -20 : -10)
    + (!l.head?.length ? 1 : l.head.includes(head) ? 2 : -3);
  const main = base.find(l => l.id === pin) || base.reduce((a, l) => !a || score(l) > score(a) ? l : a, null);
  return all.filter(l => l === main || l.overlay && (l.id === pin || (l.trigger === 'any' || l.trigger === trig) && headFits(l, head)));
}

// Finds the line between the two eyes by comparing the open and closed pictures.
// Returns 0..1 across the picture, or null when only one eye changes.
export function eyeSplit(open, closed) {
  const W = 200, H = Math.max(1, Math.round(W * open.naturalHeight / open.naturalWidth));
  const px = im => { const c = document.createElement('canvas'); c.width = W; c.height = H; const g = c.getContext('2d', { willReadFrequently: true }); g.drawImage(im, 0, 0, W, H); return g.getImageData(0, 0, W, H).data; };
  const a = px(open), b = px(closed), col = new Array(W).fill(0);
  for (let i = 0; i < a.length; i += 4) {
    const d = Math.abs(a[i] - b[i]) + Math.abs(a[i + 1] - b[i + 1]) + Math.abs(a[i + 2] - b[i + 2]) + Math.abs(a[i + 3] - b[i + 3]);
    if (d > 90) col[i / 4 % W]++;
  }
  const n = col.reduce((s, v) => s + v, 0), sum = col.reduce((s, v, x) => s + v * x, 0);
  let best = 0, L = 0, R = 0;
  for (let x = 0, w = 0, s = 0; x < W; x++) { // split into two clusters
    w += col[x]; s += col[x] * x;
    if (!w || w === n) continue;
    const l = s / w, r = (sum - s) / (n - w), v = w * (n - w) * (r - l) ** 2;
    if (v > best) { best = v; L = l; R = r; }
  }
  if (!best) return null;
  const from = Math.round(L), to = Math.round(R), gap = col.slice(from, to + 1), low = Math.min(...gap);
  if (low > .3 * Math.min(Math.max(...col.slice(0, from + 1)), Math.max(...col.slice(to)))) return null;
  const at = gap.map((v, i) => v === low ? from + i : -1).filter(i => i >= 0);
  return (at[Math.floor(at.length / 2)] + .5) / W;
}

export class Puppet {
  constructor(host) {
    this.body = document.createElement('div');
    this.body.className = 'puppet';
    host.append(this.body);
    this.imgs = new Map();
    this.face = { on: false };
    this.test = {};
    this.pin = '';
    this.pos = { x: 0, y: 0, roll: 0, hop: 0 };
    this.clock = new Map(); this.splits = new Map(); this.shown = []; this.visible = []; this.talkUntil = 0;
    this.nextBlink = performance.now() + 3000;
    const tick = t => { this.draw(t); requestAnimationFrame(tick); };
    requestAnimationFrame(tick);
  }
  setConfig(config) {
    this.avatar = activeAvatar(config);
    const want = new Map();
    (this.avatar?.layers || []).forEach((l, z) => { for (const [s] of SLOTS) for (const id of l.slots[s]) want.set(l.id + id, [id, z]); });
    for (const [k, el] of this.imgs) if (!want.has(k)) { el.remove(); this.imgs.delete(k); }
    for (const [k, [id, z]] of want) {
      let el = this.imgs.get(k);
      if (!el) { el = new Image(); el.src = '/img/' + id; el.alt = ''; el.draggable = false; this.imgs.set(k, el); this.body.append(el); }
      el.layerZ = z * 2;
    }
  }
  setFace(f) { this.face = f; }
  // Builds a wink from the layer's open and blinking pictures: [open, closed, clip].
  winkPair(l, talk, side) {
    const s = l.slots, set = talk && s.talk.length && s.blinktalk.length ? ['talk', 'blinktalk'] : s.idle.length && s.blink.length ? ['idle', 'blink'] : null;
    if (!set) return null;
    const open = this.imgs.get(l.id + s[set[0]][0]), closed = this.imgs.get(l.id + s[set[1]][0]);
    if (open === closed || !open.complete || !closed.complete || !open.naturalWidth || !closed.naturalWidth) return null;
    const key = open.src + closed.src;
    if (!this.splits.has(key)) this.splits.set(key, eyeSplit(open, closed));
    const split = this.splits.get(key);
    if (split === null) return [closed]; // only one eye visible: close it
    const W = this.body.clientWidth, H = this.body.clientHeight, w = Math.min(W, H * closed.naturalWidth / closed.naturalHeight);
    const x = (W - w) / 2 + split * w;
    return [open, closed, side === 'left' ? `inset(0 ${W - x}px 0 0)` : `inset(0 0 0 ${x}px)`];
  }
  draw(t) {
    const a = this.avatar, f = this.face;
    if (!a) return;
    if (f.talk && f.on || this.test.talk) this.talkUntil = t + 90; // stops one-frame flicker
    const talk = t < this.talkUntil;
    let blink = this.test.blink || f.on && f.blink;
    if (!f.on) { // nobody tracked: blink now and then so it still looks alive
      if (t > this.nextBlink + 140) this.nextBlink = t + 2500 + Math.random() * 3500;
      blink ||= t > this.nextBlink;
    }
    const layers = pickLayers(a, this.test.trig || f.on && f.trig || 'neutral', this.test.head || f.on && f.head || 'center', this.pin);
    const pretend = { winkLeft: 'left', winkRight: 'right', wink: 'left' }[this.test.trig];
    const wink = !blink && (this.test.wink || pretend || f.on && f.wink);
    this.visible = layers.map(l => l.id);
    const state = blink ? (talk ? 'blinktalk' : 'blink') : talk ? 'talk' : 'idle';
    const lids = new Map(); // closed-eye pictures to lay over one half
    const next = layers.flatMap(l => {
      if (wink && !l.trigger.startsWith('wink')) {
        const pair = this.winkPair(l, talk, wink);
        if (pair) { if (pair[1]) lids.set(pair[1], pair[2]); return pair.slice(0, pair[1] ? 2 : 1); }
      }
      const slot = FALLBACK[state].find(s => l.slots[s].length);
      let c = this.clock.get(l.id);
      if (c?.slot !== slot) this.clock.set(l.id, c = { slot, at: t });
      const frames = l.slots[slot];
      return this.imgs.get(l.id + frames[Math.floor((t - c.at) / 1000 * (a.fps || 6)) % frames.length]);
    });
    if (next.every(el => el?.complete)) { // keep the old picture until the new one is ready
      for (const el of this.shown) if (!next.includes(el)) el.classList.remove('on');
      for (const el of next) {
        el.classList.add('on');
        el.style.clipPath = lids.get(el) || '';
        el.style.zIndex = el.layerZ + (lids.has(el) ? 1 : 0);
      }
      this.shown = next;
    }
    const p = this.pos, go = a.follow && f.on, ease = (k, to, s) => { p[k] += (to - p[k]) * s; };
    ease('x', go ? f.x * 14 : 0, .18); ease('y', go ? f.y * 10 : 0, .18); ease('roll', go ? f.roll * .7 : 0, .18);
    ease('hop', a.bounce && talk ? 2.2 + Math.sin(t / 55) * 1.4 : 0, .3);
    const br = a.breathe ? Math.sin(t / 900) * .006 : 0;
    this.body.style.transform = `translate(${p.x.toFixed(2)}%,${(p.y - p.hop).toFixed(2)}%) rotate(${p.roll.toFixed(2)}deg) scale(${1 - br / 2},${1 + br})`;
  }
}

export function live(on, query = '') {
  const es = new EventSource('/api/events' + query);
  es.onmessage = m => on(JSON.parse(m.data));
  es.onerror = () => on({ type: 'offline' });
}

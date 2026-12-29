// The OBS stream overlay: the PNGtuber with a frame, a name tag and a line of text.
import { overlayOf } from '/puppet.js';
const $ = id => document.getElementById(id);
document.addEventListener('config', e => {
  if (!e.detail) return; // nothing saved yet
  const o = overlayOf(e.detail), b = document.body;
  b.className = `${o.side === 'left' ? 'left' : 'right'} ${o.frame}${o.name ? '' : ' noname'}`;
  const color = /^#[0-9a-f]{6}$/i.test(o.color) ? o.color : '#ffb35c';
  const [r, g, bl] = [1, 3, 5].map(i => parseInt(color.slice(i, i + 2), 16));
  b.style.setProperty('--color', color);
  b.style.setProperty('--ink', r * .299 + g * .587 + bl * .114 > 140 ? '#1c1924' : '#ffffff'); // readable on any color
  b.style.setProperty('--size', Math.min(80, Math.max(20, +o.size || 45)));
  $('name').textContent = o.name; $('text').textContent = o.text;
  b.hidden = false;
});

import { activeAvatar, hasPictures } from '/puppet.js';

// A see-through window with nothing in it can't be seen, so say why it is empty,
// and outline it for a moment when it opens.
document.addEventListener('config', e => {
  document.getElementById('empty').hidden = !!activeAvatar(e.detail)?.layers.some(hasPictures);
});
document.body.classList.add('found');
setTimeout(() => document.body.classList.remove('found'), 4000);

// Moving and resizing the floating window: drag it, or scroll on it.
const tell = m => window.chrome?.webview?.postMessage(m);
const root = document.documentElement;
let held = false;
root.addEventListener('pointerdown', e => { if (e.button) return; held = true; root.setPointerCapture(e.pointerId); tell('grab'); });
root.addEventListener('pointermove', () => { if (held) tell('move'); });
for (const end of ['pointerup', 'pointercancel']) root.addEventListener(end, () => { if (held) { held = false; tell('drop'); } });
addEventListener('wheel', e => { e.preventDefault(); if (e.deltaY) tell(e.deltaY < 0 ? 'bigger' : 'smaller'); }, { passive: false });

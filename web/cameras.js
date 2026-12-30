// The camera switcher, on the control page and in its own small page for OBS.
import { api } from '/puppet.js';
export const cameraName = s => s.name || `Camera ${s.slot}`;
export function drawCameras(box, sources, live) {
  const cams = sources.filter(s => s.kind === 'cam').sort((a, b) => a.slot - b.slot);
  box.replaceChildren(...cams.map(s => {
    const b = document.createElement('button'), name = document.createElement('span'), note = document.createElement('small');
    b.setAttribute('aria-pressed', String(s.slot === live));
    name.textContent = `${s.slot}. ${cameraName(s)}`;
    note.textContent = [s.slot === live && 'On screen', s.face && 'Shows your real face'].filter(Boolean).join(' · ');
    b.append(name, note);
    b.onclick = () => api('/api/live', 'POST', { slot: s.slot }).catch(() => {});
    return b;
  }));
  return cams.length;
}
// Number keys switch too, unless something is being typed.
export function cameraKeys() {
  addEventListener('keydown', e => {
    if (!/^[1-9]$/.test(e.key) || e.ctrlKey || e.altKey || e.metaKey || e.repeat || e.target.closest?.('input,select,textarea')) return;
    api('/api/live', 'POST', { slot: +e.key }).catch(() => {});
  });
}

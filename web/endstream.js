// The "End stream" button on the control page, the phone and the OBS dock.
// It only shows while OBS is streaming.
import { api } from '/puppet.js';
const HOW = 'OBS has to allow this first. In OBS, open the properties of your PNGtuber source, set Page permissions to “Full access to OBS”, then try again.';

// Returns a function to call with every live message.
export function endStream(button, note) {
  let state = { streaming: false, allowed: false }, armedAt = 0, ending = false, timer;
  const say = text => { note.textContent = text; note.hidden = !text; };
  const reset = () => { clearTimeout(timer); armedAt = 0; ending = false; draw(); };
  function draw() {
    button.hidden = !state.streaming;
    button.disabled = ending;
    button.textContent = ending ? 'Ending…' : armedAt ? 'Press again to end' : 'End stream';
    button.classList.toggle('sure', !!armedAt);
  }
  button.onclick = async () => {
    if (!state.allowed) return say(HOW);
    say('');
    // Ending by accident can't be undone, so ask twice. A double-click counts as one press.
    if (!armedAt) { armedAt = Date.now(); timer = setTimeout(reset, 5000); return draw(); }
    if (Date.now() - armedAt < 500) return;
    clearTimeout(timer); armedAt = 0; ending = true; draw();
    timer = setTimeout(() => { reset(); say('OBS is still streaming. If it uses a stream delay it may need longer, otherwise end the stream in OBS.'); }, 15000);
    try { await api('/api/obs/end', 'POST'); } catch (e) { reset(); say(e.status ? e.message : 'Could not reach PNG Puppet. End the stream in OBS.'); }
  };
  draw();
  return m => {
    if (m.type === 'offline') state = { streaming: false, allowed: false };
    else if (m.type === 'hello' || m.type === 'obs') state = m.obs;
    else return;
    if (!state.streaming) { say(''); reset(); return; }
    if (state.allowed && note.textContent === HOW) say('');
    draw();
  };
}

// The OBS camera and microphone sources.
import { obsMessage } from '/obs.js';
import { Receiver, listen } from '/rtc.js';
const out = document.getElementById('out'), button = document.getElementById('listen');
const play = () => out.play().then(() => { if (button) button.hidden = true; })
  .catch(e => { if (button && e.name === 'NotAllowedError') button.hidden = false; }); // ordinary browsers want a click first, OBS doesn't
if (button) button.onclick = play;
const rx = new Receiver(out.dataset.kind, stream => { out.srcObject = stream; if (out.tagName === 'VIDEO') out.hidden = !stream; if (stream) play(); });
listen('watch', m => {
  obsMessage(m);
  if (m.type === 'hello' || m.type === 'media') rx.update(m.sources);
  else if (m.type === 'signal') rx.signal(m.from, m.data).catch(() => rx.retry(1000));
});

import { listen } from '/rtc.js';
import { endStream } from '/endstream.js';
import { cameraKeys, drawCameras } from '/cameras.js';
const box = document.getElementById('cams'), none = document.getElementById('none');
const ending = endStream(document.getElementById('end'), document.getElementById('endnote'));
listen('watch', m => {
  ending(m);
  if (m.type === 'hello' || m.type === 'media') { none.hidden = !!drawCameras(box, m.sources, m.live); none.textContent = 'No cameras yet. Scan the QR code with a phone and choose “Use this phone as a camera only”.'; }
  else if (m.type === 'offline') { box.replaceChildren(); none.hidden = false; none.textContent = 'PNG Puppet is not running.'; }
});
cameraKeys();

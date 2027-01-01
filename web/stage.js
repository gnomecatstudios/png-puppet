import { obsMessage } from '/obs.js';
import { Puppet, api } from '/puppet.js';
import { listen } from '/rtc.js';
const puppet = new Puppet(document.getElementById('stage'));
let version = 0;
async function load() { const s = await api('/api/state'); version = s.version; puppet.pin = s.pin; puppet.setConfig(s.config); document.dispatchEvent(new CustomEvent('config', { detail: s.config })); }
listen('', m => {
  obsMessage(m);
  if (m.type === 'hello') { puppet.pin = m.pin; load().catch(() => {}); if (!m.phone) puppet.setFace({ on: false }); }
  else if (m.type === 'state' && m.version !== version) load().catch(() => {});
  else if (m.type === 'pin') puppet.pin = m.id;
  else if (m.type === 'face') puppet.setFace(m.face);
  else if (m.type === 'phone' && !m.on || m.type === 'offline') puppet.setFace({ on: false });
});

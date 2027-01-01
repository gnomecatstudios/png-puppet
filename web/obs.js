// Runs in the pages that are sources inside OBS. Tells PNG Puppet whether OBS is
// streaming, and ends the stream when asked. OBS only allows that while the
// source's "Page permissions" are set to "Full access to OBS".
import { api } from '/puppet.js';
import { me } from '/rtc.js';
const ALL = 5; // the permission level OBS wants for ending a stream
const obs = window.obsstudio; // missing in ordinary browsers
let told = '', connected = false;

const tell = (streaming, allowed) => {
  const now = JSON.stringify({ streaming, allowed });
  if (!connected || now === told) return;
  told = now;
  api('/api/obs', 'POST', { id: me, streaming, allowed }).catch(() => { told = ''; }); // the next check repeats it
};
function check() {
  obs.getControlLevel(level => {
    if (level < 1) return tell(false, false); // may not even see whether OBS is streaming
    obs.getStatus(s => tell(!!s?.streaming, level >= ALL));
  });
}
if (obs?.getControlLevel && obs.getStatus) {
  // Checking now and then also notices changed permissions, which have no event.
  setInterval(check, 2000);
  for (const e of ['obsStreamingStarted', 'obsStreamingStopped']) addEventListener(e, check);
}

// Call with every live message.
export function obsMessage(m) {
  if (!obs?.getControlLevel || !obs.getStatus) return;
  if (m.type === 'hello') { connected = true; told = ''; check(); }
  else if (m.type === 'offline') connected = false;
  else if (m.type === 'endstream') obs.stopStreaming?.();
}

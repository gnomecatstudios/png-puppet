// Phone microphone and camera, sent straight to the OBS pages over the local network.
import { api, live, uid } from '/puppet.js';

export const me = uid();
export const listen = (role, on) => live(on, `?id=${me}&role=${role}`);
const signal = (to, data) => api('/api/signal', 'POST', { to, from: me, data });

// No outside servers are involved, so finding the addresses takes a moment at most.
const gathered = pc => pc.iceGatheringState === 'complete' ? null : new Promise(ok => {
  setTimeout(ok, 1500);
  pc.addEventListener('icegatheringstatechange', () => pc.iceGatheringState === 'complete' && ok());
});

export class Sender {
  // about(kind) gives the details sent along with a track, like the camera's name.
  constructor(onchange, about) { this.tracks = {}; this.peers = new Map(); this.onchange = onchange; this.about = about; }
  // Offer a track (or null to stop). Kinds: mic, cam.
  async set(kind, track, extra) {
    if (track) this.tracks[kind] = track; else delete this.tracks[kind];
    for (const [k, p] of this.peers) if (p.kind === kind) { p.pc.close(); this.peers.delete(k); }
    this.onchange?.();
    await this.publish(kind, extra);
  }
  publish(kind, extra) {
    const on = !!this.tracks[kind];
    return api('/api/media', 'POST', { ...on && this.about?.(kind), ...extra, id: me, kind, on }).then(r => on && this.onslot?.(kind, r.slot)).catch(() => {});
  } // offline: hello() repeats it
  hello(sources) {
    for (const kind of ['mic', 'cam']) if (!!this.tracks[kind] !== sources.some(s => s.id === me && s.kind === kind)) this.publish(kind);
  }
  async signal(from, d) {
    const key = from + d.kind;
    if (d.answer) {
      const p = this.peers.get(key);
      if (p?.sid === d.sid) await p.pc.setRemoteDescription({ type: 'answer', sdp: d.answer });
      return;
    }
    const track = d.want && this.tracks[d.kind];
    if (!track) return;
    this.peers.get(key)?.pc.close();
    const pc = new RTCPeerConnection();
    this.peers.set(key, { pc, sid: d.sid, kind: d.kind });
    pc.onconnectionstatechange = () => {
      if (pc.connectionState === 'failed') { pc.close(); if (this.peers.get(key)?.pc === pc) this.peers.delete(key); }
    };
    const out = pc.addTrack(track, new MediaStream([track]));
    await pc.setLocalDescription(await pc.createOffer());
    try { // home Wi-Fi has room for far better quality than the defaults
      const q = out.getParameters();
      if (q.encodings?.length) { q.encodings[0].maxBitrate = d.kind === 'cam' ? 8e6 : 128e3; await out.setParameters(q); }
    } catch {}
    if (d.kind === 'cam') try { // a slower picture beats a blurry one
      const q = out.getParameters(); q.degradationPreference = 'maintain-resolution'; await out.setParameters(q);
    } catch {}
    await gathered(pc);
    if (pc.signalingState !== 'closed') await signal(from, { kind: d.kind, sid: d.sid, offer: pc.localDescription.sdp });
  }
}

export class Receiver {
  constructor(kind, show) { this.kind = kind; this.show = show; this.key = ''; }
  update(sources) { this.use(sources.filter(x => x.kind === this.kind).at(-1)); }
  use(s) {
    const key = s ? s.id + s.rev : '';
    if (key === this.key) return;
    this.key = key; this.from = s?.id;
    if (s) this.connect(); else { this.close(); this.show(null); }
  }
  close() { clearTimeout(this.timer); this.pc?.close(); this.pc = null; this.sid = ''; }
  retry(ms) { clearTimeout(this.timer); this.timer = setTimeout(() => this.key && this.connect(), ms); }
  connect() {
    this.close();
    this.sid = uid();
    this.retry(7000);
    signal(this.from, { want: true, kind: this.kind, sid: this.sid }).catch(() => {});
  }
  async signal(from, d) {
    if (!d.offer || d.sid !== this.sid || this.pc) return;
    const pc = this.pc = new RTCPeerConnection();
    pc.ontrack = e => this.show(new MediaStream([e.track]));
    pc.onconnectionstatechange = () => {
      if (pc !== this.pc) return;
      if (pc.connectionState === 'connected') clearTimeout(this.timer);
      else if (pc.connectionState === 'failed') this.retry(500);
      else if (pc.connectionState === 'disconnected') this.retry(4000);
    };
    await pc.setRemoteDescription({ type: 'offer', sdp: d.offer });
    await pc.setLocalDescription(await pc.createAnswer());
    await gathered(pc);
    if (pc === this.pc) await signal(from, { kind: d.kind, sid: d.sid, answer: pc.localDescription.sdp });
  }
}

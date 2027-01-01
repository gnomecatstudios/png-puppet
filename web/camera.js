// The OBS camera source. /camera shows whichever camera is switched on screen,
// /camera?n=2 always shows camera 2.
import { obsMessage } from '/obs.js';
import { Receiver, listen } from '/rtc.js';
import { turn } from '/turn.js';
const fixed = +new URLSearchParams(location.search).get('n') || 0;
let shown = null, next = null; // the picture on screen, and the one taking over

function open(s) {
  const video = Object.assign(document.createElement('video'), { autoplay: true, muted: true, playsInline: true, hidden: true });
  const view = { video, key: s.id + s.rev, face: s.face, rx: null };
  view.rx = new Receiver('cam', stream => { video.srcObject = stream; if (stream) video.play().catch(() => {}); });
  // Keep the old picture until the new one has something to show, so a switch never flashes black.
  video.onloadeddata = () => { if (next !== view) return; close(shown); shown = view; next = null; video.hidden = false; };
  video.onresize = () => pose(view); // the phone was turned
  document.body.append(video);
  view.rx.use(s);
  return view;
}
const pose = v => turn(v.video, v.look);
function close(v) { if (v) { clearTimeout(v.timer); v.rx.close(); v.rx.key = ''; v.video.srcObject = null; v.video.remove(); } }

function update(sources, live) {
  const cams = sources.filter(s => s.kind === 'cam');
  // A fixed camera never shows a face, even if that phone starts tracking one.
  const s = fixed ? cams.find(c => c.slot === fixed && !c.face) : cams.find(c => c.slot === live);
  const key = s ? s.id + s.rev : '';
  if (shown && shown.key !== key && (!s || shown.face || !cams.some(c => c.id + c.rev === shown.key))) { close(shown); shown = null; }
  if (next && next.key !== key) { close(next); next = null; }
  if (s && shown?.key !== key && !next) {
    const view = next = open(s);
    view.timer = setTimeout(() => { if (next === view) { close(shown); shown = null; } }, 4000); // don't leave the wrong camera up
  }
  for (const v of [shown, next]) if (v && v.key === key) { v.look = s; pose(v); }
}
addEventListener('resize', () => { for (const v of [shown, next]) if (v) pose(v); });
listen('watch', m => {
  obsMessage(m);
  if (m.type === 'hello' || m.type === 'media') update(m.sources, m.live);
  else if (m.type === 'signal') for (const v of [shown, next]) v?.rx.signal(m.from, m.data).catch(() => v.rx.retry(1000));
});

import { HEADS, Puppet, TRIGGERS, activeAvatar, api, hasPictures } from '/puppet.js';
import { FaceLandmarker, FilesetResolver } from '/lib/vision_bundle.mjs';

const $ = id => document.getElementById(id);
const puppet = new Puppet($('puppet')), video = $('cam');
let config, version = 0, pin = '', marker, running = false, face = { on: false }, base = null, wantBase = false;
let audio, analyser, stream, lock;

const prefs = { source: 'mouth', gate: 35, sens: 100, turn: 16, showcam: true, back: false };
try { Object.assign(prefs, JSON.parse(localStorage.getItem('prefs') || '{}')); } catch {}
// Each camera sees you from its own angle, so each keeps its own normal face.
const faceKey = () => prefs.back ? 'face-back' : 'face';
function loadBase() { base = null; try { base = JSON.parse(localStorage.getItem(faceKey()) || 'null'); } catch {} if (base && !('eye' in base)) base = null; }
loadBase();
const keep = (k, v) => { try { localStorage.setItem(k, JSON.stringify(v)); } catch {} };

function message(text, button) { $('msg').hidden = !text; $('msgtext').textContent = text || ''; $('start').hidden = !button; if (button) $('start').textContent = button; }
function status(on, text) { $('status').classList.toggle('on', on); $('status').textContent = text; }

async function loadState() {
  const s = await api('/api/state');
  version = s.version; pin = s.pin; config = s.config; puppet.pin = pin; puppet.setConfig(config); chips();
}
function chips() {
  const list = (activeAvatar(config)?.layers || []).filter(hasPictures);
  const known = list.some(e => e.id === pin) ? pin : '';
  $('chips').replaceChildren(...[{ id: '', name: 'Auto' }, ...list].map(e => {
    const b = document.createElement('button');
    b.className = 'chip'; b.textContent = e.name; b.setAttribute('aria-pressed', String(known === e.id));
    b.onclick = () => { pin = puppet.pin = e.id; chips(); api('/api/pin', 'POST', { id: e.id }).catch(() => {}); };
    return b;
  }));
}

/* ---------- reading the face ---------- */
const avg = (s, n) => (s[n + 'Left'] + s[n + 'Right']) / 2;
const DEG = 180 / Math.PI;
function measure(s, pts, mat, w, hgt) {
  const at = i => ({ x: pts[i].x * w, y: pts[i].y * hgt });
  const a = at(33), b = at(263), nose = at(1);
  return {
    jaw: s.jawOpen, eye: s.eyeBlinkLeft - s.eyeBlinkRight, smile: avg(s, 'mouthSmile'), brow: s.browInnerUp * .7 + (s.browOuterUpLeft + s.browOuterUpRight) * .25 + avg(s, 'eyeWide') * .4,
    down: avg(s, 'browDown'), frown: avg(s, 'mouthFrown'), pucker: s.mouthPucker,
    // Degrees. Positive yaw = the person's own left, positive pitch = down.
    // Roll and x are mirrored so the puppet moves like a mirror; positive roll = tilted to the person's right.
    yaw: Math.asin(Math.max(-1, Math.min(1, -mat[2]))) * DEG, pitch: Math.atan2(mat[6], mat[10]) * DEG,
    roll: -Math.atan2(b.y - a.y, b.x - a.x) * DEG, x: 1 - 2 * nose.x / w, y: 2 * nose.y / hgt - 1,
  };
}
const ZERO = { jaw: .02, eye: 0, smile: 0, brow: .05, down: 0, frown: 0, pucker: 0, yaw: 0, pitch: 0, roll: 0, x: 0, y: 0 };
let head = 'center', headAt = 0, trig = 'neutral', trigAt = 0, shutSince = 0, talking = false, blinking = false, wink = '', winkSince = 0;

function read(s, m, now) {
  const b = base || ZERO, d = k => m[k] - b[k], g = prefs.sens / 100;
  const L = s.eyeBlinkLeft, R = s.eyeBlinkRight, both = Math.min(L, R);
  // A wink: one eye clearly more shut than usual compared with the other, held a moment
  // so the uneven start of a normal blink doesn't count. Turned heads need a bigger gap.
  const gap = d('eye'), need = ((wink ? .2 : .32) + Math.abs(d('yaw')) * .006) / g;
  const side = Math.abs(gap) > need && Math.max(L, R) > .35 ? (gap > 0 ? 'left' : 'right') : '';
  winkSince = side ? winkSince || now : 0;
  wink = side && (wink === side || now - winkSince > 90) ? side : '';
  blinking = !side && both > (blinking ? .35 : .5);
  shutSince = blinking ? shutSince || now : 0;
  const score = {
    happy: d('smile') / .42 * g, surprised: d('brow') / .45 * g, angry: d('down') / .32 * g, sad: d('frown') / .25 * g, pucker: d('pucker') / .55 * g,
    winkLeft: wink === 'left' ? 4 : 0, winkRight: wink === 'right' ? 4 : 0, wink: wink ? 3 : 0, eyesShut: shutSince && now - shutSince > 1200 ? 3 : 0,
  };
  const layers = (activeAvatar(config)?.layers || []).filter(hasPictures), has = new Set(layers.map(e => e.trigger));
  let best = 'neutral', top = 1;
  for (const k in score) { const v = score[k] * (k === trig ? 1.35 : 1); if (has.has(k) && v > top) { best = k; top = v; } }
  if (best !== trig && now - trigAt > 280) { trig = best; trigAt = now; }

  // Only positions this PNGtuber uses compete, so a tilt can't hide a turn.
  const uses = new Set(layers.flatMap(e => e.head || [])), T = prefs.turn;
  const pos = { left: d('yaw') / T, right: -d('yaw') / T, up: -d('pitch') / (T * .75), down: d('pitch') / (T * .75), tiltLeft: -d('roll') / (T * .9), tiltRight: d('roll') / (T * .9) };
  let where = 'center', most = 1;
  for (const k in pos) { const v = pos[k] * (k === head ? 1.3 : 1); if (uses.has(k) && v > most) { where = k; most = v; } }
  if (where !== head && now - headAt > 200) { head = where; headAt = now; }
  const label = (l, k) => l.find(([v]) => v === k)?.[1];
  $('seen').textContent = `${label(TRIGGERS, wink ? wink === 'left' ? 'winkLeft' : 'winkRight' : trig)}, ${label(HEADS, head).toLowerCase()}`;

  const mouth = d('jaw') > (talking ? .05 : .09), loud = micLevel() > prefs.gate;
  talking = prefs.source === 'mic' ? loud : prefs.source === 'mouth' ? mouth : mouth || loud;
  return { on: true, talk: talking, blink: blinking, wink, trig, head, roll: +d('roll').toFixed(1), x: +d('x').toFixed(3), y: +d('y').toFixed(3) };
}
function micLevel() {
  if (!analyser) return 0;
  const buf = new Float32Array(analyser.fftSize); analyser.getFloatTimeDomainData(buf);
  const rms = Math.sqrt(buf.reduce((a, v) => a + v * v, 0) / buf.length);
  const level = Math.max(0, Math.min(100, (20 * Math.log10(rms + 1e-6) + 60) * 2));
  $('level').style.transform = `scaleX(${level / 100})`;
  return level;
}

/* ---------- camera ---------- */
async function start() {
  try {
    message('Loading face tracking…');
    if (!navigator.mediaDevices?.getUserMedia) throw new Error('This browser blocked the camera. Open the page in Safari or Chrome.');
    stream?.getTracks().forEach(t => t.stop());
    stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: prefs.back ? 'environment' : 'user', width: { ideal: 640 }, height: { ideal: 480 }, frameRate: { ideal: 30 } } });
    video.srcObject = stream; await video.play();
    if (!marker) {
      const files = await FilesetResolver.forVisionTasks('/lib');
      const make = delegate => FaceLandmarker.createFromOptions(files, { baseOptions: { modelAssetPath: '/lib/face_landmarker.task', delegate }, runningMode: 'VIDEO', numFaces: 1, outputFaceBlendshapes: true, outputFacialTransformationMatrixes: true });
      marker = await make('GPU').catch(() => make('CPU'));
    }
    if (prefs.source !== 'mouth') await startMic().catch(() => {});
    video.classList.toggle('back', prefs.back); steady = 0;
    message(''); video.hidden = !prefs.showcam;
    awake();
    if (!running) { running = true; requestAnimationFrame(loop); }
  } catch (e) {
    message(e.name === 'NotAllowedError' ? 'Camera access was turned down. Allow it in the browser settings for this page, then try again.' : e.message, 'Try again');
  }
}
async function startMic() {
  if (analyser) return;
  const m = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: true, autoGainControl: false } });
  audio = new AudioContext(); await audio.resume();
  analyser = audio.createAnalyser(); analyser.fftSize = 1024;
  audio.createMediaStreamSource(m).connect(analyser);
}
async function awake() { try { lock = await navigator.wakeLock?.request('screen'); } catch {} }

let lastFrame = -1, seen = 0, steady = 0;
function loop(now) {
  requestAnimationFrame(loop);
  if (video.readyState < 2 || video.currentTime === lastFrame) return;
  lastFrame = video.currentTime;
  let r;
  try { r = marker.detectForVideo(video, now); } catch { return; }
  if (r.faceLandmarks.length && r.faceBlendshapes.length) {
    if (!steady || now - seen > 400) steady = now;
    seen = now;
    const s = Object.fromEntries(r.faceBlendshapes[0].categories.map(c => [c.categoryName, c.score]));
    const m = measure(s, r.faceLandmarks[0], r.facialTransformationMatrixes[0].data, video.videoWidth, video.videoHeight);
    // With the back camera, wait for a steady face so you can finish placing the phone.
    if (wantBase || !base && (!prefs.back || now - steady > 2500)) { base = m; keep(faceKey(), m); wantBase = false; }
    face = read(s, m, now);
  } else if (now - seen > 400) face = { ...face, on: true, blink: false, wink: '', trig: 'neutral', head: 'center', talk: prefs.source !== 'mouth' && micLevel() > prefs.gate };
  puppet.setFace(face);
}

/* ---------- sending to the PC ---------- */
// One request at a time, always with the newest face, so slow Wi-Fi never builds up a delay.
async function sender() {
  let last = '', lastAt = 0;
  for (;;) {
    await new Promise(r => setTimeout(r, 30));
    if (!running || document.hidden) continue;
    const now = JSON.stringify(face);
    if (now === last && Date.now() - lastAt < 500) continue;
    try {
      const r = await api('/api/face', 'POST', face);
      last = now; lastAt = Date.now(); status(true, 'Live on your PC');
      if (r.version !== version) await loadState();
      else if (r.pin !== pin) { pin = puppet.pin = r.pin; chips(); }
    } catch (e) {
      status(false, e.status === 401 ? 'Scan the QR code again' : 'Lost the PC, retrying…');
      await new Promise(r => setTimeout(r, 1000));
    }
  }
}

/* ---------- controls ---------- */
$('start').onclick = start;
let counting = false;
$('neutral').onclick = async () => {
  if (counting) return;
  counting = true;
  const wait = ms => new Promise(r => setTimeout(r, ms));
  // The screen faces away with the back camera, so leave time to look into the lens.
  if (prefs.back) for (let i = 5; i; i--) { $('neutral').textContent = `Look at the lens… ${i}`; await wait(1000); }
  wantBase = true; $('neutral').textContent = 'Saved'; await wait(1200);
  $('neutral').textContent = 'Set my normal face'; counting = false;
};
const flipText = () => { $('flip').textContent = prefs.back ? 'Use front camera' : 'Use back camera'; };
flipText();
$('flip').onclick = async () => {
  prefs.back = !prefs.back; keep('prefs', prefs); wantBase = false; loadBase(); flipText();
  if (!running) return;
  $('flip').disabled = true;
  await start();
  $('flip').disabled = false;
};
for (const k of ['source', 'gate', 'sens', 'turn', 'showcam']) {
  const el = $(k), check = el.type === 'checkbox';
  check ? el.checked = prefs[k] : el.value = prefs[k];
  el.oninput = () => {
    prefs[k] = check ? el.checked : k === 'source' ? el.value : +el.value; keep('prefs', prefs);
    video.hidden = !running || !prefs.showcam; $('micset').hidden = prefs.source === 'mouth';
    if (k === 'source' && prefs.source !== 'mouth') startMic().catch(() => status(false, 'Microphone access was turned down'));
  };
}
$('micset').hidden = prefs.source === 'mouth';
document.addEventListener('visibilitychange', () => {
  if (document.hidden || !running) return;
  awake(); audio?.resume();
  if (stream.getVideoTracks()[0].readyState === 'ended') start(); else video.play().catch(() => {});
});

try {
  const key = location.hash.slice(1);
  if (key) { await api('/api/pair', 'POST', { key }); history.replaceState(null, '', '/phone'); }
  await loadState();
  status(false, 'Paired with your PC');
  message('Prop the phone up facing you and look at the screen with a relaxed face.', 'Start camera');
  sender();
} catch (e) {
  message(e.status === 401 ? 'Scan the QR code on your PC to connect.' : 'Could not reach your PC. Check that PNG Puppet is running, then reload.');
}

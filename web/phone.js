import { endStream } from '/endstream.js';
import { HEADS, Puppet, TRIGGERS, activeAvatar, api, hasPictures } from '/puppet.js';
import { Sender, listen, me } from '/rtc.js';
import { sideways, turn } from '/turn.js';
import { FaceLandmarker, FilesetResolver } from '/lib/vision_bundle.mjs';

const $ = id => document.getElementById(id);
const puppet = new Puppet($('puppet')), video = $('cam');
let config, version = 0, pin = '', marker, running = false, face = { on: false }, base = null, wantBase = false;
let audio, analyser, micStream, stream, lock, mode = '', facing = 'environment', camOn = false, micOn = false, confirmUntil = 0;

const prefs = { source: 'mouth', gate: 35, sens: 100, turn: 16, showcam: true, sendmic: false, back: false, dev: '', slot: 0, camname: '', camflip: false, camshape: '', autoturn: false };
try { Object.assign(prefs, JSON.parse(localStorage.getItem('prefs') || '{}')); } catch {}
// Each camera sees you from its own angle, so each keeps its own normal face.
const faceKey = () => prefs.back ? 'face-back' : 'face';
function loadBase() { base = null; try { base = JSON.parse(localStorage.getItem(faceKey()) || 'null'); } catch {} if (base && !('eye' in base)) base = null; }
loadBase();
const keep = (k, v) => { try { localStorage.setItem(k, JSON.stringify(v)); } catch {} };
if (!prefs.dev) { prefs.dev = me; keep('prefs', prefs); } // lets this phone keep its camera number

function message(text, button) { $('msg').hidden = !text; $('msgtext').textContent = text || ''; $('start').hidden = $('sendonly').hidden = !button; if (button) $('start').textContent = button; }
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
const VIDEO = {
  track: { width: { ideal: 640 }, height: { ideal: 480 } }, // plenty for tracking, easy on the battery
  trackSend: { width: { ideal: 1280 }, height: { ideal: 720 } },
  send: { width: { ideal: 1920 }, height: { ideal: 1080 } },
};
async function openCamera() {
  stream?.getTracks().forEach(t => t.stop());
  const size = mode === 'send' ? VIDEO.send : camOn ? VIDEO.trackSend : VIDEO.track;
  stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: mode === 'send' ? facing : prefs.back ? 'environment' : 'user', ...size, frameRate: { ideal: 30 } } });
  video.classList.toggle('back', mode === 'track' && prefs.back); steady = 0;
  video.srcObject = stream; await video.play();
  if (camOn) sender.set('cam', stream.getVideoTracks()[0]);
}
async function start() {
  if (mode === 'send') return startSending();
  mode = 'track';
  try {
    message('Loading face tracking…');
    if (!navigator.mediaDevices?.getUserMedia) throw new Error('This browser blocked the camera. Open the page in Safari or Chrome.');
    await openCamera();
    if (!marker) {
      const files = await FilesetResolver.forVisionTasks('/lib');
      const make = delegate => FaceLandmarker.createFromOptions(files, { baseOptions: { modelAssetPath: '/lib/face_landmarker.task', delegate }, runningMode: 'VIDEO', numFaces: 1, outputFaceBlendshapes: true, outputFacialTransformationMatrixes: true });
      marker = await make('GPU').catch(() => make('CPU'));
    }
    if (prefs.source !== 'mouth') await startMic().catch(() => {});
    message(''); video.hidden = !prefs.showcam; $('send').hidden = false;
    if (prefs.sendmic && !micOn) await toggleMic();
    awake();
    if (!running) { running = true; requestAnimationFrame(loop); }
  } catch (e) { cameraFailed(e); }
}
// Camera only: no face tracking, full picture, either camera. For a second phone.
async function startSending() {
  if (mode !== 'send') camOn = true;
  mode = 'send'; document.body.classList.add('sendmode');
  try {
    message('Starting the camera…');
    if (!navigator.mediaDevices?.getUserMedia) throw new Error('This browser blocked the camera. Open the page in Safari or Chrome.');
    await openCamera();
    message(''); video.hidden = false; $('send').hidden = false;
    awake(); showSending(); tellCamera(); status(true, 'Connected to your PC');
  } catch (e) { cameraFailed(e); }
}
function cameraFailed(e) {
    message(e.name === 'NotAllowedError' ? 'Camera access was turned down. Allow it in the browser settings for this page, then try again.' : e.message, 'Try again');
}
async function startMic() {
  if (analyser) return;
  const m = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: true, autoGainControl: false } });
  micStream = m; micTrack().onended = () => { stopMic(); if (micOn) restartMic(); };
  audio = new AudioContext(); await audio.resume();
  analyser = audio.createAnalyser(); analyser.fftSize = 1024;
  audio.createMediaStreamSource(m).connect(analyser);
}
const micTrack = () => micStream?.getAudioTracks()[0];
function stopMic() { micStream?.getTracks().forEach(t => t.stop()); audio?.close(); micStream = audio = analyser = null; }
async function restartMic() {
  try { await startMic(); await sender.set('mic', micTrack()); }
  catch { micOn = false; await sender.set('mic', null); }
}

/* ---------- sending sound and video to OBS ---------- */
const sender = new Sender(showSending, kind => kind === 'cam' ? { dev: prefs.dev, slot: prefs.slot, name: prefs.camname, flip: mode === 'send' && flipped(), shape: mode === 'send' ? prefs.camshape : '', face: mode === 'track' } : null);
sender.onslot = (kind, slot) => { if (kind === 'cam' && slot) { prefs.slot = slot; keep('prefs', prefs); $('camname').placeholder = `Camera ${slot}`; } };
let onScreen = false;
function tally(m) {
  onScreen = m.sources.some(s => s.id === me && s.kind === 'cam' && s.slot === m.live);
  if (mode === 'send') status(true, onScreen ? 'On screen in OBS' : 'Connected, not on screen');
}
// A sideways picture gets a clockwise quarter turn, which is upside down when the phone
// lies on its other side. The tilt sensor says which side is up: 1 right, -1 left, 0 unknown.
let upSide = 0, toldFlip = null;
const flipped = () => prefs.camflip !== (sideways(video, prefs.camshape) && upSide === (facing === 'user' ? -1 : 1));
function tilted({ beta, gamma }) {
  if (beta === null || gamma === null) return;
  const x = -Math.cos(beta / DEG) * Math.sin(gamma / DEG);
  if (Math.abs(x) < .4 || Math.sign(x) === upSide) return; // upright or aimed straight down: keep the last answer
  upSide = Math.sign(x);
  // An upside down setting from before this was automatic would now undo it.
  if (!prefs.autoturn) { prefs.autoturn = true; prefs.camflip = false; }
  tellCamera();
}
// iPhones only ask for the sensor during a tap, so call this first in a click.
let sensing = false;
async function senseTilt() {
  if (sensing || !window.DeviceOrientationEvent) return;
  try { if (await DeviceOrientationEvent.requestPermission?.() === 'denied') return; } catch { return; }
  if (!sensing) { sensing = true; addEventListener('deviceorientation', tilted); }
}
function pose() {
  const box = video.parentElement, turned = sideways(video, prefs.camshape);
  // Full screen on a phone with its rotation locked: the picture as it comes already is
  // the right way up for someone holding the phone sideways, and it fits the screen.
  if (full && video.videoWidth > video.videoHeight === box.clientWidth > box.clientHeight) turn(video, { flip: prefs.camflip && !turned });
  else turn(video, mode === 'send' ? { flip: flipped(), shape: prefs.camshape } : {});
}

/* ---------- landscape fills the screen ---------- */
let full = false, wasShape = false, wasHeld = false;
// Asks the screen, not the page, because an open keyboard can make the page wider than tall.
const heldSideways = () => screen.orientation ? screen.orientation.type.startsWith('landscape') : matchMedia('(orientation: landscape)').matches;
function setFull(on) {
  full = on;
  document.body.classList.toggle('full', on);
  $('fill').textContent = on ? '✕' : 'Full screen'; $('fill').setAttribute('aria-label', on ? 'Exit full screen' : 'Full screen');
  // Also hides the browser's own bars where the browser can. iPhones can't, so the picture just fills the page.
  const root = document.documentElement;
  if (on && !document.fullscreenElement) root.requestFullscreen?.({ navigationUI: 'hide' }).then(() => { if (!full) document.exitFullscreen().catch(() => {}); }, () => {});
  else if (!on && document.fullscreenElement) document.exitFullscreen().catch(() => {});
  pose();
}
// Fills when Landscape is tapped or the phone is turned sideways. Once left, it stays left until either happens again.
function fit() {
  const shape = mode === 'send' && prefs.camshape === 'landscape', held = mode === 'send' && prefs.camshape !== 'portrait' && heldSideways();
  const enter = shape && !wasShape || held && !wasHeld;
  wasShape = shape; wasHeld = held; $('fill').hidden = !shape && !held;
  if (enter && !full) setFull(true); else if (full && !shape && !held) setFull(false); else pose();
}
$('fill').onclick = () => setFull(!full);
document.addEventListener('fullscreenchange', () => { if (full && !document.fullscreenElement) setFull(false); }); // the phone's own back gesture
addEventListener('keydown', e => { if (full && e.key === 'Escape') setFull(false); });
// Any direction counts, because up is sideways to the page when the rotation is locked.
let swipe = null;
$('view').addEventListener('pointerdown', e => { swipe = e.isPrimary ? [e.clientX, e.clientY] : null; });
$('view').addEventListener('pointerup', e => {
  if (full && swipe && e.isPrimary && Math.hypot(e.clientX - swipe[0], e.clientY - swipe[1]) > 50) setFull(false);
  swipe = null;
});
video.onresize = () => { pose(); if (mode === 'send' && toldFlip !== null && toldFlip !== flipped()) tellCamera(); }; addEventListener('resize', fit);
function describe() {
  $('camflip').setAttribute('aria-pressed', String(prefs.camflip));
  for (const s of ['landscape', 'portrait']) $(s).setAttribute('aria-pressed', String(prefs.camshape === s));
  fit();
}
$('camname').value = prefs.camname;
const tellCamera = () => { keep('prefs', prefs); describe(); toldFlip = flipped(); if (camOn) api('/api/camera', 'POST', { id: me, name: prefs.camname, flip: mode === 'send' && toldFlip, shape: prefs.camshape }).catch(() => {}); };
$('camname').onchange = () => { prefs.camname = $('camname').value.trim(); tellCamera(); };
$('camflip').onclick = () => { prefs.camflip = !prefs.camflip; tellCamera(); };
// Tapping the one that is on goes back to following the phone.
for (const s of ['landscape', 'portrait']) $(s).onclick = () => { senseTilt(); prefs.camshape = prefs.camshape === s ? '' : s; tellCamera(); };
function showSending(note) {
  for (const [id, name, on] of [['sendmic', 'Microphone', micOn], ['sendcam', 'Camera', camOn]]) {
    $(id).textContent = `${name} ${on ? 'live' : 'off'}`; $(id).setAttribute('aria-pressed', String(on));
  }
  $('sendnote').textContent = note || (mode === 'track' && camOn ? 'Your real face is being sent to OBS.' : '');
}
async function toggleMic() {
  const on = !micOn;
  if (on) try { await startMic(); } catch { return showSending('Microphone access was turned down. Allow it in the browser settings for this page.'); }
  micOn = on;
  await sender.set('mic', on ? micTrack() : null);
  if (!on && (prefs.source === 'mouth' || mode === 'send')) stopMic();
}
async function toggleCam() {
  // While tracking, this camera sees the person's real face, so ask twice.
  if (!camOn && mode === 'track' && Date.now() > confirmUntil) {
    confirmUntil = Date.now() + 5000;
    return showSending('This shows your real face in OBS. Tap Camera again to send it.');
  }
  confirmUntil = 0; camOn = !camOn;
  const track = stream.getVideoTracks()[0];
  if (mode === 'track') await track.applyConstraints({ ...(camOn ? VIDEO.trackSend : VIDEO.track), frameRate: { ideal: 30 } }).catch(() => {});
  await sender.set('cam', camOn ? track : null, camOn && mode === 'track' ? { choose: true } : null);
}
$('sendmic').onclick = async () => { await toggleMic(); if (mode === 'track') { prefs.sendmic = micOn; keep('prefs', prefs); } };
$('sendcam').onclick = toggleCam;
$('flip').onclick = async () => {
  facing = facing === 'user' ? 'environment' : 'user';
  try { await openCamera(); tellCamera(); } catch (e) { cameraFailed(e); }
};
$('sendonly').onclick = async () => { await senseTilt(); startSending(); };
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
async function sendFaces() {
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
const flipText = () => { $('trackflip').textContent = prefs.back ? 'Use front camera' : 'Use back camera'; };
flipText();
$('trackflip').onclick = async () => {
  prefs.back = !prefs.back; keep('prefs', prefs); wantBase = false; loadBase(); flipText();
  if (!running) return;
  $('trackflip').disabled = true;
  await start();
  $('trackflip').disabled = false;
};
for (const k of ['source', 'gate', 'sens', 'turn', 'showcam']) {
  const el = $(k), check = el.type === 'checkbox';
  check ? el.checked = prefs[k] : el.value = prefs[k];
  el.oninput = () => {
    prefs[k] = check ? el.checked : k === 'source' ? el.value : +el.value; keep('prefs', prefs);
    video.hidden = !running || !prefs.showcam; $('micset').hidden = prefs.source === 'mouth';
    if (k === 'source' && prefs.source === 'mouth' && !micOn) stopMic();
    if (k === 'source' && prefs.source !== 'mouth') startMic().catch(() => status(false, 'Microphone access was turned down'));
  };
}
$('micset').hidden = prefs.source === 'mouth';
document.addEventListener('visibilitychange', () => {
  if (document.hidden || !stream) return;
  awake(); audio?.resume();
  if (micOn && micTrack()?.readyState !== 'live') { stopMic(); restartMic(); }
  if (stream.getVideoTracks()[0].readyState === 'ended') start(); else video.play().catch(() => {});
});

try {
  const key = location.hash.slice(1);
  if (key) { await api('/api/pair', 'POST', { key }); history.replaceState(null, '', '/phone'); }
  await loadState();
  status(false, 'Paired with your PC');
  message('Prop the phone up facing you and look at the screen with a relaxed face.', 'Start camera');
  sendFaces();
  const ending = endStream($('end'), $('endnote'));
  listen('send', m => {
    ending(m);
    if (m.type === 'hello') { sender.hello(m.sources); tally(m); }
    else if (m.type === 'media') tally(m);
    else if (m.type === 'signal') sender.signal(m.from, m.data).catch(() => {});
    else if (m.type === 'offline' && mode === 'send') status(false, 'Lost the PC, retrying…');
  });
} catch (e) {
  message(e.status === 401 ? 'Scan the QR code on your PC to connect.' : 'Could not reach your PC. Check that PNG Puppet is running, then reload.');
}

import { cameraKeys, drawCameras } from '/cameras.js';
import { endStream } from '/endstream.js';
import { HEADS, Puppet, SLOTS, TRIGGERS, activeAvatar, api, emptySlots, hasPictures, live, newAvatar, newConfig, newLayer, overlayOf } from '/puppet.js';
import { sortFiles } from '/sort.js';
import { qrcode } from '/lib/qrcode.mjs';

const $ = id => document.getElementById(id);
function h(tag, props = {}, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k in el && k !== 'list') el[k] = v; else el.setAttribute(k, v);
  }
  el.append(...kids.flat().filter(k => k != null && k !== false));
  return el;
}

let config, version = 0, pin = '', selected = null, undo = [], toastTimer, saving = Promise.resolve();
const ACCEPT = 'image/png,image/gif,image/webp,image/jpeg';

/* ---------- layout ---------- */
const box = h('div', { className: 'box' });
const puppet = new Puppet(box);
const hold = (key, text, on = true) => h('button', {
  onpointerdown: () => { puppet.test[key] = on; }, onpointerup: () => { puppet.test[key] = false; }, onpointerleave: () => { puppet.test[key] = false; },
}, text);
const pretend = (key, label, opts) => h('select', { 'aria-label': label, onchange: e => { puppet.test[key] = e.target.value; } },
  h('option', { value: '' }, label + '…'), opts.map(([v, t]) => h('option', { value: v }, t)));
const bar = h('div', { className: 'bar' }), motion = h('div', { className: 'motion' }), list = h('div', { className: 'list' }), pins = h('div', { className: 'chips' });
const overlayForm = h('div', { className: 'overlayform' });
const overlay = h('details', { className: 'overlay', ontoggle: () => { // the preview only runs while it is open
  if (!overlay.open) overlay.querySelector('iframe')?.remove();
  else if (!overlay.querySelector('iframe')) overlay.lastChild.prepend(h('iframe', { src: '/overlay', title: 'Stream overlay preview' }));
} }, h('summary', {}, 'Stream overlay'), h('div', { className: 'overlaybody' }, overlayForm));
const floater = h('div', { className: 'float', hidden: true });
$('editor').append(bar, h('div', { className: 'preview' }, box,
  h('div', { className: 'side' }, h('h2', {}, 'Try it'), h('div', { className: 'row' }, hold('talk', 'Hold to talk'), hold('blink', 'Hold to blink'), hold('wink', 'Wink left', 'left'), hold('wink', 'Wink right', 'right'), pretend('trig', 'Pretend face', TRIGGERS.filter(([t]) => t !== 'any' && t !== 'manual')), pretend('head', 'Pretend head position', HEADS)),
    h('h2', {}, 'Keep showing'), pins, h('h2', {}, 'Movement'), motion, floater)), overlay, list);

/* ---------- saving + undo ---------- */
function toast(text, withUndo) {
  $('toast').replaceChildren(text, withUndo ? h('button', { onclick: doUndo }, 'Undo') : '');
  $('toast').hidden = false;
  clearTimeout(toastTimer); toastTimer = setTimeout(() => { $('toast').hidden = true; }, 6000);
}
async function load() {
  const s = await api('/api/state');
  version = s.version; pin = s.pin; config = s.config || newConfig();
  render();
}
function save() {
  const doc = structuredClone(config);
  saving = saving.then(async () => {
    try { version = (await api('/api/state', 'PUT', { base: version, config: doc })).version; }
    catch (e) {
      if (e.status === 409) { undo = []; await load(); toast('This was edited on another screen, so the latest version was loaded.'); }
      else toast('Could not save. Is PNG Puppet still running?');
    }
  });
}
function change(fn, message) {
  undo.push(JSON.stringify(config)); if (undo.length > 50) undo.shift();
  fn(); save(); render();
  if (message) toast(message, true);
}
function doUndo() {
  if (!undo.length) return;
  config = JSON.parse(undo.pop()); selected = null; save(); render(); toast('Undone.');
}

/* ---------- pictures ---------- */
async function upload(files) {
  const ids = [];
  for (const f of files) ids.push((await api('/api/image', 'POST', f)).id);
  return ids;
}
function choose(multiple, done) {
  const i = h('input', { type: 'file', accept: ACCEPT, multiple, onchange: () => i.files.length && done([...i.files]) });
  i.click();
}
const attempt = fn => fn().catch(e => toast(e.message));
const find = id => activeAvatar(config).layers.find(e => e.id === id);
// Rendering replaces elements, so look the expression up again after an upload.
const setSlot = (eid, slot, files) => attempt(async () => {
  const ids = await upload(files);
  if (find(eid)) change(() => { find(eid).slots[slot] = ids; selected = { e: eid, slot, i: 0 }; });
});
const addFrames = (eid, slot, files) => attempt(async () => {
  const ids = await upload(files);
  if (find(eid)) change(() => { find(eid).slots[slot].push(...ids); });
});
const swapFrame = (sel, files) => attempt(async () => {
  const [id] = await upload(files.slice(0, 1));
  if (find(sel.e)?.slots[sel.slot][sel.i]) change(() => { find(sel.e).slots[sel.slot][sel.i] = id; });
});
const importSet = files => attempt(async () => {
  files = files.filter(f => /\.(png|gif|webp|jpe?g)$/i.test(f.name));
  if (!files.length) return toast('No pictures found there.');
  toast(`Adding ${files.length} picture${files.length > 1 ? 's' : ''}…`);
  const groups = sortFiles(files);
  // One lone picture is always the quiet pose.
  if (files.length === 1) Object.assign(groups[0], { name: 'Normal', trigger: 'neutral', head: [] }), groups[0].items[0].slot = 'idle';
  for (const g of groups) for (const it of g.items) [it.id] = await upload([it.file]);
  change(() => {
    const a = activeAvatar(config);
    for (const g of groups) {
      let e = a.layers.find(x => !x.overlay && (x.name.toLowerCase() === g.name.toLowerCase() || g.trigger !== 'manual' && x.trigger === g.trigger && String(x.head) === String(g.head)) || !hasPictures(x) && g.trigger === 'neutral');
      if (!e) a.layers.push(e = newLayer(g.name, g.trigger, g.head));
      else if (!hasPictures(e)) Object.assign(e, { name: g.name, head: g.head });
      const fresh = emptySlots();
      for (const it of g.items) fresh[it.slot].push(it.id);
      for (const [s] of SLOTS) if (fresh[s].length) e.slots[s] = fresh[s];
    }
  }, `Sorted ${files.length} picture${files.length > 1 ? 's' : ''} into ${groups.length} layer${groups.length > 1 ? 's' : ''}.`);
});
async function dropped(ev) { // also opens dropped folders
  const entries = [...ev.dataTransfer.items].map(i => i.webkitGetAsEntry?.()).filter(Boolean);
  if (!entries.length) return [...ev.dataTransfer.files];
  const out = [];
  const walk = async en => {
    if (en.isFile) return out.push(await new Promise((ok, no) => en.file(ok, no)));
    const rd = en.createReader();
    for (;;) { const b = await new Promise((ok, no) => rd.readEntries(ok, no)); if (!b.length) break; for (const x of b) await walk(x); }
  };
  for (const en of entries) await walk(en);
  return out;
}
function droppable(el, done) {
  el.addEventListener('dragover', e => { e.preventDefault(); e.stopPropagation(); el.classList.add('over'); });
  el.addEventListener('dragleave', () => el.classList.remove('over'));
  el.addEventListener('drop', e => { e.preventDefault(); e.stopPropagation(); el.classList.remove('over'); attempt(async () => { const f = await dropped(e); if (f.length) done(f); }); });
  return el;
}
addEventListener('dragover', e => e.preventDefault());
addEventListener('drop', e => e.preventDefault());

/* ---------- deleting ---------- */
function removeSelected() {
  if (!selected) return;
  const a = activeAvatar(config), s = selected, e = find(s.e);
  if (!e) return;
  selected = null;
  if (s.slot) change(() => { e.slots[s.slot].splice(s.i, 1); }, 'Picture deleted.');
  else change(() => {
    a.layers = a.layers.filter(x => x !== e);
    if (!a.layers.length) a.layers.push(newLayer('Normal', 'neutral'));
  }, `“${e.name}” deleted.`);
}
addEventListener('keydown', e => {
  if (e.target.closest?.('input,textarea,select,[contenteditable]')) return;
  if (e.key === 'Delete' && selected) { e.preventDefault(); removeSelected(); }
  else if (e.key === 'Escape') { selected = null; render(); }
  else if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'z') { e.preventDefault(); doUndo(); }
});
addEventListener('click', e => { if (selected && !e.target.closest('.expr,#toast')) { selected = null; render(); } });

/* ---------- drawing the editor ---------- */
function move(e, by) {
  const ls = activeAvatar(config).layers, i = ls.indexOf(e), j = i + by;
  if (ls[j]) change(() => { ls.splice(i, 1); ls.splice(j, 0, e); });
}
setInterval(() => document.querySelectorAll('.expr').forEach(el => el.classList.toggle('live', puppet.visible.includes(el.dataset.id))), 150);
function setPin(id) { pin = id; puppet.pin = id; api('/api/pin', 'POST', { id }).catch(() => {}); render(); }
function select(s) { selected = s; render(); }

function slotView(e, [slot, label]) {
  const ids = e.slots[slot], sel = selected && selected.e === e.id && selected.slot === slot ? selected : null;
  const pick = ev => { ev.stopPropagation(); choose(true, f => setSlot(e.id, slot, f)); };
  const body = ids.length
    ? ids.map((id, i) => h('button', {
      className: 'pic' + (sel?.i === i ? ' sel' : ''), title: 'Click to select, double-click to replace',
      'aria-label': `${e.name}, ${label}, picture ${i + 1}`, 'aria-pressed': String(sel?.i === i),
      onclick: ev => { ev.stopPropagation(); if (ev.detail < 2) select({ e: e.id, slot, i }); else choose(false, f => swapFrame({ e: e.id, slot, i }, f)); },
    }, h('img', { src: '/img/' + id, alt: '' })))
    : h('button', { className: 'add', 'aria-label': `Add picture: ${e.name}, ${label}`, onclick: pick }, '+');
  return droppable(h('div', { className: 'slot' }, h('span', { className: 'cap' }, label), h('div', { className: 'pics' + (ids.length > 1 ? ' many' : '') }, body),
    sel && h('div', { className: 'tools' },
      h('button', { onclick: ev => { ev.stopPropagation(); choose(false, f => swapFrame(sel, f)); } }, 'Replace'),
      h('button', { onclick: ev => { ev.stopPropagation(); choose(true, f => addFrames(e.id, slot, f)); } }, 'Add frame'),
      h('button', { onclick: ev => { ev.stopPropagation(); removeSelected(); } }, 'Delete'))), f => setSlot(e.id, slot, f));
}
function render() {
  const a = activeAvatar(config);
  puppet.pin = pin; puppet.setConfig(config);
  const empty = !a.layers.some(hasPictures);
  box.classList.toggle('empty', empty);

  bar.replaceChildren(
    config.avatars.length > 1 && h('select', { 'aria-label': 'Which PNGtuber', onchange: e => { selected = null; change(() => { config.active = e.target.value; }); } },
      config.avatars.map(x => h('option', { value: x.id, selected: x === a }, x.name))) || '',
    h('input', { value: a.name, maxLength: 60, 'aria-label': 'PNGtuber name', onchange: e => change(() => { a.name = e.target.value.trim() || 'My PNGtuber'; }) }),
    h('button', { onclick: () => choose(true, importSet) }, 'Import a set'),
    h('button', { onclick: () => { selected = null; change(() => { const n = newAvatar('PNGtuber ' + (config.avatars.length + 1)); config.avatars.push(n); config.active = n.id; }); } }, 'New PNGtuber'),
    config.avatars.length > 1 ? h('button', { onclick: () => { selected = null; change(() => { config.avatars = config.avatars.filter(x => x !== a); config.active = config.avatars[0].id; }, `“${a.name}” deleted.`); } }, 'Delete PNGtuber') : '');

  const chip = (id, text) => h('button', { className: 'chip', 'aria-pressed': String((pin && a.layers.some(e => e.id === pin) ? pin : '') === id), onclick: () => setPin(id) }, text);
  pins.replaceChildren(chip('', 'Auto'), ...a.layers.filter(hasPictures).map(e => chip(e.id, e.name)));

  const check = (key, text) => h('label', { className: 'check' }, h('input', { type: 'checkbox', checked: a[key], onchange: e => change(() => { a[key] = e.target.checked; }) }), text);
  motion.replaceChildren(check('follow', 'Follow my head'), check('bounce', 'Bounce when talking'), check('breathe', 'Breathe'),
    h('label', { className: 'field' }, 'Frames per second, for spots with several pictures',
      h('input', { type: 'number', min: 1, max: 30, value: a.fps, onchange: e => change(() => { a.fps = Math.min(30, Math.max(1, +e.target.value || 6)); }) })));

  overlay.hidden = empty;
  const o = overlayOf(config), setO = (key, value) => change(() => { config.overlay = { ...config.overlay, [key]: value }; });
  const field = (text, el) => h('label', { className: 'field' }, text, el);
  const choice = (key, opts) => h('select', { onchange: e => setO(key, e.target.value) }, opts.map(([v, t]) => h('option', { value: v, selected: o[key] === v }, t)));
  overlayForm.replaceChildren(
    field('Name tag', h('input', { value: o.name, maxLength: 40, placeholder: 'No name tag', onchange: e => setO('name', e.target.value.trim()) })),
    field('Text', h('textarea', { value: o.text, maxLength: 100, rows: 2, placeholder: 'No text', onchange: e => setO('text', e.target.value.trim()) })),
    field('Frame', choice('frame', [['none', 'None'], ['line', 'Outline only'], ['card', 'Dark card']])),
    field('Color', h('input', { type: 'color', value: o.color, onchange: e => setO('color', e.target.value) })),
    h('p', { className: 'hint' }, 'Add it in OBS as a Browser source, 400 wide and 400 high, then drag it where you want it. The address is under “Set up OBS”. It already has your PNGtuber in it, so hide the separate PNGtuber source.'));

  if (empty) {
    list.replaceChildren(droppable(h('div', { className: 'start' }, h('h2', {}, 'Add your PNGtuber'),
      h('p', {}, 'Drop one picture here to start, then swap in others for talking and blinking. Or drop a whole folder: names like happy_talk.png get sorted for you.'),
      h('button', { className: 'main', onclick: () => choose(true, importSet) }, 'Choose pictures')), importSet));
    return;
  }
  list.replaceChildren(...a.layers.map(e => h('section', {
    'data-id': e.id, className: 'expr' + (selected?.e === e.id && !selected.slot ? ' sel' : ''),
    onclick: ev => { if (!ev.target.closest('input,select,button,label')) select({ e: e.id }); },
  }, h('div', { className: 'head' },
    h('input', { value: e.name, maxLength: 40, 'aria-label': 'Layer name', onchange: ev => change(() => { e.name = ev.target.value.trim() || 'Layer'; }) }),
    h('span', { className: 'now' }, 'Showing now'),
    h('button', { className: 'quiet first', 'aria-label': `Move ${e.name} back`, title: 'Move back', onclick: () => move(e, -1) }, '↑'),
    h('button', { className: 'quiet', 'aria-label': `Move ${e.name} forward`, title: 'Move forward', onclick: () => move(e, 1) }, '↓'),
    h('button', { className: 'quiet', onclick: () => { selected = { e: e.id }; removeSelected(); } }, 'Delete layer')),
    h('div', { className: 'cond' }, h('h3', {}, 'Show this layer when'),
      h('label', { className: 'field' }, 'Face', h('select', { onchange: ev => change(() => { e.trigger = ev.target.value; }) },
        TRIGGERS.map(([v, t]) => h('option', { value: v, selected: e.trigger === v }, t)))),
      h('div', { className: 'field', role: 'group', 'aria-label': 'Head position' }, 'Head position', h('div', { className: 'heads' },
        [['', 'Any'], ...HEADS].map(([v, t]) => h('button', {
          'aria-pressed': String(v ? e.head.includes(v) : !e.head.length), disabled: e.trigger === 'manual',
          onclick: () => change(() => { e.head = !v ? [] : e.head.includes(v) ? e.head.filter(x => x !== v) : [...e.head, v]; }),
        }, t)))),
      h('label', { className: 'check' }, h('input', { type: 'checkbox', checked: e.overlay, onchange: ev => change(() => { e.overlay = ev.target.checked; }) }), 'Show together with other layers (hats, props)')),
    h('div', { className: 'slots' }, SLOTS.map(s => slotView(e, s))))),
    h('button', { className: 'more', onclick: () => change(() => {
      const free = TRIGGERS.slice(1).find(([t]) => !a.layers.some(e => e.trigger === t)) || TRIGGERS.at(-1);
      a.layers.push(newLayer('Layer ' + (a.layers.length + 1), free[0]));
    }) }, 'Add layer'),
    h('p', { className: 'hint' }, 'Several pictures in one spot play as an animation. Click a picture or layer and press Delete to remove it. Ctrl+Z undoes.'));
}

/* ---------- updates ---------- */
let updating = false;
function updates(current) {
  const say = t => { $('updatetext').textContent = t; };
  say(`You have version ${current}.`);
  const busy = on => { updating = on; for (const id of ['update', 'check', 'fromfile']) $(id).disabled = on; };
  const check = async quiet => {
    if (!quiet) say('Checking…');
    try {
      const { update } = await api('/api/update' + (quiet ? '?quiet=1' : ''));
      $('update').hidden = !update;
      if (update) { $('update').textContent = `Update to ${update.version}`; $('update').title = update.notes; say(`Version ${update.version} is ready. You have ${current}.`); }
      else if (!quiet) say(`No newer version has been published. You have ${current}.`);
    } catch (e) { if (!quiet) say(e.message); }
  };
  const install = async (path, body, text) => {
    busy(true); $('updates').open = true; say(text);
    try {
      await saving;
      const { version } = await api(path, 'POST', body);
      say(`Starting version ${version}…`);
      await new Promise(r => setTimeout(r, 1500));
      for (const end = Date.now() + 30000; ;) {
        if (await api('/api/hello').then(() => true, () => false)) return location.reload();
        if (Date.now() > end) throw new Error('The new version did not start by itself. Open PNG Puppet again.');
        await new Promise(r => setTimeout(r, 500));
      }
    } catch (e) { busy(false); say(e.message); }
  };
  $('check').onclick = () => check(false);
  $('update').onclick = () => install('/api/update', undefined, 'Downloading the update…');
  $('fromfile').onclick = () => {
    const i = h('input', { type: 'file', accept: '.zip,.exe', onchange: () => i.files.length && install('/api/update/file', i.files[0], 'Installing…') });
    i.click();
  };
  check(true);
}

/* ---------- password to end the stream ---------- */
function drawPassword(locked) {
  $('passtext').textContent = locked ? 'Phones have to enter your password to end the stream. This PC never needs it. To change it, type a new one.' : 'Any phone you connected can end the stream. Set a password if phones should enter it first. This PC never needs it.';
  $('nopass').hidden = !locked;
}
const setPassword = (password, done) => attempt(async () => { await api('/api/obs/password', 'POST', { password }); $('password').value = ''; toast(done); });
$('passform').onsubmit = e => { e.preventDefault(); setPassword($('password').value, 'Password saved.'); };
$('nopass').onclick = () => setPassword('', 'Password removed.');

/* ---------- floating window ---------- */
let float = { on: false, through: false };
function drawFloat(busy) {
  const set = next => attempt(async () => {
    drawFloat(true);
    try { float = await api('/api/float', 'POST', next); } finally { drawFloat(); }
  });
  floater.replaceChildren(h('h2', {}, 'Always on top'),
    h('div', { className: 'row' }, h('button', { disabled: !!busy, 'aria-pressed': String(float.on), onclick: () => set({ on: !float.on, through: float.through }) },
      busy ? 'One moment…' : float.on ? 'Close floating window' : 'Open floating window')),
    h('label', { className: 'check' }, h('input', { type: 'checkbox', disabled: !!busy, checked: float.through, onchange: e => {
      if (float.on) set({ on: true, through: e.target.checked }); else float.through = e.target.checked;
    } }), 'Let clicks go through it'),
    h('p', { className: 'hint' }, float.on && float.through ? 'Untick this to move, resize or right-click it.' : 'Shows only your PNGtuber, above your other apps. It opens by itself when PNG Puppet starts, unless you close it here. Drag it to move it, scroll on it to resize it, right-click it for its menu.'));
}

/* ---------- phone connection ---------- */
let info, way = '';
// Shows the code for Wi-Fi or for the cable. Plugging in a phone switches to the cable.
function network(next) {
  if (next.usb.length && !info?.usb.length) way = 'usb';
  info = next; way ||= 'wifi';
  const wired = way === 'usb', ips = wired ? info.usb : info.ips, old = $('ip').value;
  $('connect').classList.toggle('wired', wired);
  $('bywifi').setAttribute('aria-pressed', String(!wired)); $('byusb').setAttribute('aria-pressed', String(wired));
  $('qr').hidden = !ips.length; $('nocode').hidden = !!ips.length;
  $('nocode').textContent = ips.length ? '' : wired ? 'Waiting for a phone on a cable. The code appears here once its connection is shared.' : 'This PC is not on a network. Connect it, or use a USB cable.';
  $('ip').replaceChildren(...ips.map(i => h('option', { value: i }, i)));
  if (ips.includes(old)) $('ip').value = old;
  $('ipwrap').hidden = ips.length < 2;
  if (ips.length) draw();
}
function draw() {
  const q = qrcode(0, 'M');
  q.addData(`https://${$('ip').value}:${info.port}/phone#${info.key}`); q.make();
  $('qr').innerHTML = q.createSvgTag({ cellSize: 4, margin: 0, scalable: true });
}
for (const [id, w] of [['bywifi', 'wifi'], ['byusb', 'usb']]) $(id).onclick = () => { way = w; network(info); };
$('ip').onchange = draw;
const recheck = () => info && api('/api/info').then(network).catch(() => {});
function media(sources, live) {
  $('cameras').hidden = !drawCameras($('cams'), sources, live);
  const on = [['mic', 'microphone'], ['cam', 'camera']].filter(([k]) => sources.some(s => s.kind === k)).map(([, t]) => t);
  $('live').hidden = !on.length; $('live').textContent = `Phone ${on.join(' and ')} live`;
}
function phone(on) { $('status').textContent = on ? 'Phone connected' : 'Phone not connected'; $('status').classList.toggle('on', on); if (!on) puppet.setFace({ on: false }); }
async function connect() {
  const first = await api('/api/info').catch(() => null);
  if (!first) { $('back').hidden = false; document.body.classList.add('remote'); return; } // opened on the phone
  $('connect').hidden = false;
  for (const row of document.querySelectorAll('.copy')) {
    const [code, btn] = row.children;
    code.textContent = first.home + code.textContent;
    btn.onclick = async () => { await navigator.clipboard.writeText(code.textContent); btn.textContent = 'Copied'; setTimeout(() => { btn.textContent = 'Copy'; }, 1500); };
  }
  updates(first.version); cameraKeys();
  floater.hidden = !first.canFloat; drawFloat();
  network(first);
}
try {
  await load(); await connect();
  const ending = endStream($('end'), $('endnote'));
  live(m => {
    ending(m);
    if ('locked' in m) drawPassword(m.locked);
    if (m.type === 'hello') { recheck(); phone(m.phone); media(m.sources, m.live); float = m.float; drawFloat(); if (m.version !== version) saving.then(() => m.version > version && load()); }
    else if (m.type === 'state') saving.then(() => { if (m.version > version) { undo = []; load(); } });
    else if (m.type === 'pin') { if (pin !== m.id) { pin = m.id; render(); } }
    else if (m.type === 'face') { puppet.setFace(m.face); if (!$('status').classList.contains('on')) phone(true); }
    else if (m.type === 'phone') phone(m.on);
    else if (m.type === 'network') recheck();
    else if (m.type === 'float') { float = m.float; drawFloat(); }
    else if (m.type === 'media') media(m.sources, m.live);
    else if (m.type === 'offline') { phone(false); media([]); $('status').textContent = updating ? 'Updating…' : 'PNG Puppet is not running'; }
  });
} catch (e) { document.querySelector('main').textContent = e.status === 401 ? 'Scan the QR code on your PC first.' : 'Could not load: ' + e.message; }

// Works out where each picture goes from its file name,
// e.g. "6_happy_talk.png" -> expression "Happy", Talking.
const TALK = /^(talk|talking|speak|speaking|open|mouthopen)$/, BLINK = /^(blink|blinking|closed|eyesclosed)$/;
const PLAIN = /^(idle|quiet|silent|normal|default|neutral|base|hinged|eyes|mouth|\d+)$/;
const FACE = [
  ['happy', /happy|smile|joy|grin|laugh/], ['surprised', /shock|surpris|wow|gasp/], ['angry', /angry|mad|rage/],
  ['sad', /sad|cry/], ['pucker', /kiss|pucker/], ['winkLeft', /^winkleft$/], ['winkRight', /^winkright$/], ['wink', /wink/], ['eyesShut', /sleep/],
];
const HEAD = { front: 'center', center: 'center', left: 'left', right: 'right', up: 'up', down: 'down', flipped: 'right' };
const HEAD_NAME = { left: 'left', right: 'right', up: 'up', down: 'down', center: 'front' };
export function sortFiles(files) {
  const rows = files.map(f => ({ file: f, words: f.name.replace(/\.[^.]+$/, '').replace(/([a-z])([A-Z])/g, '$1 $2').toLowerCase().split(/[^a-z0-9]+/).filter(Boolean) }));
  // In "wink_left", left means the eye, not the head.
  for (const r of rows) {
    const i = r.words.findIndex(w => /^wink(ing)?$/.test(w)), j = r.words.findIndex(w => w === 'left' || w === 'right');
    if (i >= 0 && j >= 0) { r.words[i] = 'wink' + r.words[j]; r.words.splice(j, 1); }
  }
  // Words in every name are the character's name, not an expression.
  const shared = rows.length > 1 ? rows[0].words.filter(w => rows.every(r => r.words.includes(w))) : [];
  // A front view next to plain and "flipped" ones means the plain one is the side view.
  const sided = rows.some(r => r.words.includes('front')) && rows.some(r => r.words.includes('flipped'));
  const groups = new Map();
  for (const r of rows) {
    const talk = r.words.some(w => TALK.test(w)), blink = r.words.some(w => BLINK.test(w));
    const rest = r.words.filter(w => !TALK.test(w) && !BLINK.test(w) && !PLAIN.test(w) && !shared.includes(w) && !(w in HEAD)).join(' ');
    const hw = r.words.find(w => w in HEAD && !shared.includes(w) && (w !== 'flipped' || sided));
    const head = hw ? HEAD[hw] : sided ? 'left' : '', key = rest + '|' + head;
    if (!groups.has(key)) groups.set(key, { rest, head, items: [] });
    groups.get(key).items.push({ file: r.file, slot: blink ? (talk ? 'blinktalk' : 'blink') : talk ? 'talk' : 'idle' });
  }
  return [...groups.values()].sort((a, b) => a.rest.localeCompare(b.rest)).map(({ rest, head, items }) => {
    const trigger = rest ? FACE.find(([, re]) => rest.split(' ').some(w => re.test(w)))?.[0] || 'manual' : 'neutral';
    items.sort((a, b) => a.file.name.localeCompare(b.file.name, undefined, { numeric: true }));
    const name = rest ? rest[0].toUpperCase() + rest.slice(1).replace(/^ink(left|right)/, 'ink $1') : 'Normal';
    return { name: head ? `${name} ${HEAD_NAME[head]}` : name, trigger, head: head ? [head] : [], items };
  });
}

// Turns a camera picture inside its box, on the phone and in OBS alike.
// shape is landscape (16:9, a YouTube video), portrait (9:16, a YouTube Short) or ''
// for whatever the phone sends. A phone with its rotation locked sends a sideways
// picture, so one of the wrong shape gets a quarter turn. Anything beyond the shape is cut off.
export const sideways = ({ videoWidth: w, videoHeight: h }, shape) => !!shape && w !== h && (w > h) !== (shape === 'landscape');
export function turn(video, { flip = false, shape = '' } = {}) {
  const { style } = video, box = video.parentElement;
  const quarter = sideways(video, shape);
  if (shape) {
    const W = box.clientWidth, H = box.clientHeight, ratio = shape === 'landscape' ? 16 / 9 : 9 / 16;
    const fw = Math.min(W, H * ratio), fh = fw / ratio, [vw, vh] = quarter ? [fh, fw] : [fw, fh];
    Object.assign(style, { inset: 'auto', left: `${(W - vw) / 2}px`, top: `${(H - vh) / 2}px`, width: `${vw}px`, height: `${vh}px`, objectFit: 'cover' });
  } else Object.assign(style, { inset: '', width: '', height: '', objectFit: '' });
  const angle = (quarter ? 90 : 0) + (flip ? 180 : 0);
  style.transform = angle ? `rotate(${angle}deg)` : '';
}

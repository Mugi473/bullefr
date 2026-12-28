// Marges : chaque bord de chaque page est examiné seul. On ne coupe qu'une bande unie, blanche ou noire,
// et on s'arrête au premier trait. Dans le doute, la page reste entière.
import { mime, grey, diff } from './sources.mjs';
const cv = (w, h) => new OffscreenCanvas(Math.max(1, w), Math.max(1, h)), W = 1000, TOL = 26;
const px = (src, sx, sy, sw, sh, w, h) => { const c = cv(w, h), g = c.getContext('2d', { willReadFrequently: true }); g.fillStyle = '#fff'; g.fillRect(0, 0, w, h); g.imageSmoothingQuality = 'high'; g.drawImage(src, sx, sy, sw, sh, 0, 0, w, h); const o = g.getImageData(0, 0, w, h).data; c.width = c.height = 0; return o; };
// couleur de fond d'une ligne : blanc ou noir seulement, sinon rien
const ground = (d, idx, n) => { const m = [0, 1, 2].map(k => { const v = []; for (let i = 0; i < n; i++) v.push(d[idx(i) + k]); return v.sort((a, b) => a - b)[n >> 1]; }), lo = Math.min(...m), hi = Math.max(...m); return lo >= 226 ? m : hi <= 30 ? m : null; };
const dev = (d, o, g) => Math.max(Math.abs(d[o] - g[0]), Math.abs(d[o + 1] - g[1]), Math.abs(d[o + 2] - g[2]));
const odd = (d, idx, n, g) => { let c = 0; for (let i = 0; i < n; i++) if (dev(d, idx(i), g) > TOL) c++; return c; };

// Marges mesurées, en fractions de la page : { l, t, r, b, blank, dense, w, h }
export function analyse(bm) {
  const { width: w0, height: h0 } = bm, base = { l: 0, t: 0, r: 0, b: 0, w: w0, h: h0, dense: true, blank: false }; if (h0 / w0 > 2.6 || w0 < 200 || h0 < 200) return base;
  const s = Math.min(1, W / Math.min(w0, h0)), w = Math.round(w0 * s), h = Math.round(h0 * s), d = px(bm, 0, 0, w0, h0, w, h); let L = 0, T = 0, R = w, B = h; const hard = {}, G = {};
  const line = { t: i => [x => (i * w + L + x) * 4, R - L], b: i => [x => ((h - 1 - i) * w + L + x) * 4, R - L], l: i => [y => ((T + y) * w + i) * 4, B - T], r: i => [y => ((T + y) * w + w - 1 - i) * 4, B - T] };
  const cut = (k, from, max) => { const [f0, n0] = line[k](from); if (n0 < 8) return from; const g = ground(d, f0, n0); if (!g || (G[k] && dev([...G[k]], 0, g) > TOL)) return from; let i = from; for (; i < max; i++) { const [f, n] = line[k](i), o = odd(d, f, n, g); if (o > 1) { hard[k] = Math.max(o, i + 1 < max ? odd(d, ...line[k](i + 1), g) : 0) > n * .45; break; } } if (i > from) G[k] = g; return i; };
  for (let k = 0; k < 2; k++) { T = cut('t', T, B); if (T >= B) return { ...base, blank: true }; B = h - cut('b', h - B, h - T); L = cut('l', L, R); if (L >= R) return { ...base, blank: true }; R = w - cut('r', w - R, w - L); }
  // bord exact à la vraie définition ; un dessin au trait garde un petit souffle, une image pleine est coupée net
  const fine = (k, c, len) => { if (c < len * .008) return 0; const real = k === 't' || k === 'b' ? h0 : w0, q = real / len, y = k === 't' || k === 'b'; if (!hard[k]) return Math.max(0, c / len - .006);
    const a = Math.max(0, Math.floor((c - 3) * q)), n = Math.min(Math.ceil(8 * q), real - a), v = k === 't' || k === 'l' ? a : real - a - n, wide = 400, D = y ? px(bm, L * q, v, (R - L) * q, n, wide, n) : px(bm, v, T * q, n, (B - T) * q, n, wide);
    let i = 0; for (; i < n; i++) { const p = k === 't' || k === 'l' ? i : n - 1 - i, o = odd(D, y ? x => (p * wide + x) * 4 : x => (x * n + p) * 4, wide, G[k]); if (o > wide * .3) break; } return i >= n ? c / len : Math.min((a + i + (q > 1.2 ? 1 : 0)) / real, (c + 3) / len); };
  const o = { ...base, t: fine('t', T, h), b: fine('b', h - B, h), l: fine('l', L, w), r: fine('r', w - R, w) };
  // une vraie image remplit son cadre ; un titre seul au milieu d'une page, non
  const kw = R - L, kh = B - T, N = 24; let full = 0; for (let y = 0; y < N; y++) for (let x = 0; x < N; x++) { let hit = 0; for (let j = 0; j < 5 && !hit; j++) for (let i = 0; i < 5; i++) { const p = (Math.min(h - 1, T + ((y + (j + .5) / 5) * kh / N | 0)) * w + Math.min(w - 1, L + ((x + (i + .5) / 5) * kw / N | 0))) * 4; if (dev(d, p, G.t || G.l || G.b || G.r || [255, 255, 255]) > TOL) { hit = 1; break; } } full += hit; }
  o.dense = full / (N * N) > .82 && kw * kh > w * h * .3; return o; }
// --- Webtoon : une longue bande découpée en images. On ne touche jamais au haut ni au bas.
// bandes unies à gauche et à droite, à la largeur réelle ; null si l'image est unie (elle ne dit rien)
export function sides(bm) { const w0 = bm.width, h0 = bm.height, w = Math.min(w0, 1200), h = Math.max(8, Math.min(Math.round(h0 * w / w0), 6000)), d = px(bm, 0, 0, w0, h0, w, h);
  const run = f => { let g = null, i = 0; for (; i < w; i++) { const idx = y => (y * w + f(i)) * 4; g ??= ground(d, idx, h); if (!g || odd(d, idx, h, g) > 1) break; } return i; }; const l = run(i => i); if (l >= w) return null; return { l: l / w, r: run(i => w - 1 - i) / w }; }
// une seule largeur pour tout le chapitre : la plus petite bande trouvée
export function band(list) { const l = list.filter(Boolean), m = k => { const v = l.length ? Math.min(...l.map(a => a[k])) : 0; return v < .01 ? 0 : v; }; return { l: m('l'), r: m('r'), t: 0, b: 0 }; }
// bande très haute, ou images qui se continuent l'une dans l'autre
export async function isWebtoon(s) { const n = Math.min(s.n, 9), a = s.n > n + 2 ? 2 : 0, R = [], edge = (bm, y) => px(bm, 0, y, bm.width, 1, 200, 1); let prev = null, w = 0, sameW = true, join = 0, cutoff = 0;
  for (let i = a; i < a + n; i++) { const bm = await decode((await s.page(i)).blob); if (!bm) { prev = null; continue; } R.push(bm.height / bm.width); if (w && w !== bm.width) sameW = false; w = bm.width; const top = edge(bm, 0);
    if (prev) { let mean = 0, sd = 0, df = 0; for (let x = 0; x < 200; x++) mean += prev[x * 4 + 1] / 200; for (let x = 0; x < 200; x++) { sd += Math.abs(prev[x * 4 + 1] - mean) / 200; df += (Math.abs(prev[x * 4] - top[x * 4]) + Math.abs(prev[x * 4 + 1] - top[x * 4 + 1]) + Math.abs(prev[x * 4 + 2] - top[x * 4 + 2])) / 600; } if (sd > 12) df < sd * .4 ? join++ : cutoff++; } prev = edge(bm, bm.height - 1); bm.close(); }
  if (!R.length) return false; R.sort((x, y) => x - y); return R[R.length >> 1] > 2.3 || (sameW && join > 1 && join > cutoff); }
// une bande trop haute pour un seul canevas ressort en plusieurs images qui se suivent
export async function finishStrip(blob, bm, c, name) { if (!bm || !cuts(c)) return [await finish(blob, bm, { l: 0, t: 0, r: 0, b: 0 }, name)]; const x = Math.round(c.l * bm.width), w = bm.width - x - Math.round(c.r * bm.width), out = [], H = Math.min(12000, Math.floor(15e6 / w));
  for (let y = 0; y < bm.height; y += H) { const h = Math.min(H, bm.height - y), k = cv(w, h), g = k.getContext('2d', { alpha: false }); g.drawImage(bm, x, y, w, h, 0, 0, w, h); out.push([await k.convertToBlob({ type: 'image/jpeg', quality: .95 }), '.jpg']); k.width = k.height = 0; } return out; }
export const cuts = a => a.l + a.t + a.r + a.b > 0;
export const small = a => !a.dense && (1 - a.l - a.r < .72 || 1 - a.t - a.b < .72);
// marges habituelles du fichier, pour ne pas zoomer à l'extrême sur une page presque vide
export function usual(list) { const l = list.filter(a => a && !a.blank && !small(a)), m = k => { const v = l.map(a => a[k]).sort((x, y) => x - y); return v.length ? v[v.length >> 1] : 0; }; return { l: Math.min(m('l'), m('r')), r: Math.min(m('l'), m('r')), t: m('t'), b: m('b') }; }
export function decide(a, u) { if (!a || a.blank) return { l: 0, t: 0, r: 0, b: 0 }; if (!small(a)) return a; return Object.fromEntries(['l', 't', 'r', 'b'].map(k => [k, Math.min(a[k], u[k])])); }
export async function decode(blob) { try { return await createImageBitmap(blob); } catch { return null; } }
// page finale : les octets d'origine tant que rien n'est coupé
export async function finish(blob, bm, c, name) {
  const type = blob.type || mime(name || 'a.jpg'), ext = { 'image/jpeg': '.jpg', 'image/png': '.png', 'image/webp': '.webp' }[type]; if (!bm) { if (ext) return [blob, ext, true]; throw Error('image illisible'); } if (!cuts(c) && ext) return [blob, ext];
  const x = Math.round(c.l * bm.width), y = Math.round(c.t * bm.height), w = bm.width - x - Math.round(c.r * bm.width), h = bm.height - y - Math.round(c.b * bm.height), k = cv(w, h), g = k.getContext('2d', { alpha: false }); g.fillStyle = '#fff'; g.fillRect(0, 0, w, h); g.drawImage(bm, -x, -y); const o = await k.convertToBlob({ type: 'image/jpeg', quality: .95 }); k.width = k.height = 0; return [o, '.jpg']; }
export const print = (bm, c) => grey(bm, [c.l * bm.width, c.t * bm.height, (1 - c.l - c.r) * bm.width, (1 - c.t - c.b) * bm.height]);
export const same = (a, b) => diff(a, b) < 9;
export async function thumb(bm, w = 220, k = { l: 0, t: 0, r: 0, b: 0 }, q = .8) { const sw = bm.width * (1 - k.l - k.r), sh = Math.min(bm.height * (1 - k.t - k.b), sw * 3), W = Math.round(Math.min(w, sw)), h = Math.round(sh * W / sw), c = cv(W, h), g = c.getContext('2d', { alpha: false }); g.fillStyle = '#fff'; g.fillRect(0, 0, W, h); g.imageSmoothingQuality = 'high'; g.drawImage(bm, k.l * bm.width, k.t * bm.height, sw, sh, 0, 0, W, h); const o = await c.convertToBlob({ type: 'image/jpeg', quality: q }); c.width = c.height = 0; return o; }

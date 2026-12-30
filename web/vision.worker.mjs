// Détection des bulles, lecture du texte (OCR) et effacement
import * as ort from './lib/ort.wasm.min.mjs';
import { FONTS, loadFonts, spec, addUserFont } from './fonts.mjs';
ort.env.wasm.wasmPaths = new URL('./lib/', import.meta.url).href;
ort.env.wasm.numThreads = self.crossOriginIsolated ? Math.max(1, Math.min(8, (navigator.hardwareConcurrency || 2) - 1)) : 1;
let det, rec, chars, allowed, native = false;
const S = 1024;
const buf = async f => new Uint8Array(await (await fetch(f)).arrayBuffer());

// un refus passager (app en arrière-plan, mémoire pleine) ne doit pas condamner la puce pour toute la séance
let mesure = { puce: 0 }; // où part le temps, pour l'écran des temps
const ask = async (k, b) => { const t = performance.now(), m = mesure; try { return await ask1(k, b); } finally { m.puce += performance.now() - t; } };
const ask1 = async (k, b) => { for (let i = 0; ; i++) { const r = await fetch('/api/vision/' + k, { method: 'POST', headers: { 'Content-Type': 'application/x-bulle' }, body: b }).catch(() => null); if (r?.ok) return r.arrayBuffer(); if (!r || r.status !== 500 || i > 2) throw Error('calcul natif absent'); await new Promise(n => setTimeout(n, 400 * (i + 1))); } };
async function sessions() { if (rec) return; const o = { executionProviders: ['wasm'], graphOptimizationLevel: 'all' }; det = await ort.InferenceSession.create(await buf('models/detect.onnx'), o); rec = await ort.InferenceSession.create(await buf('models/rec.onnx'), o); }
const slow = async () => { try { await sessions(); native = false; } catch { throw Error('La lecture des bulles a échoué. Réessaie dans un instant.'); } };
async function init() {
  await loadFonts(self.fonts).catch(() => {});
  // sur iPad et iPhone, l'app fait ces calculs sur la puce IA ; sinon, ou en cas d'échec, tout se fait ici
  native = await ask('pret', new Uint8Array(1)).then(() => true, () => false);
  if (!native) await sessions();
  chars = await (await fetch('models/chars.json')).json();
  // On ne garde que les caractères utiles à l'anglais
  const ok = new Set("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789!?.,'\"-:;()&%$#*/+~…’‘“”—–éèêÉ");
  allowed = [0]; chars.forEach((c, i) => ok.has(c) && allowed.push(i + 1)); allowed.push(chars.length + 1);
}
const lum = (d, i) => d[i] * .299 + d[i + 1] * .587 + d[i + 2] * .114;
const median = a => { if (!a.length) return 0; a = Float32Array.from(a).sort(); return a[a.length >> 1]; };

// --- Détection sur une portion de l'image, coordonnées ramenées à la page
async function detectTile(src, tx, ty, tw, th) {
  const r = Math.min(S / tw, S / th, 2), w = Math.round(tw * r), h = Math.round(th * r);
  const c = new OffscreenCanvas(S, S), g = c.getContext('2d', { willReadFrequently: true });
  g.fillStyle = '#000'; g.fillRect(0, 0, S, S); g.imageSmoothingQuality = 'high';
  g.drawImage(src, tx, ty, tw, th, 0, 0, w, h);
  const d = g.getImageData(0, 0, S, S).data, n = S * S; let b, mask;
  if (native) try { const a = await ask('detecte', d), k = new Float32Array(a, 0, 1)[0], u = new Uint8Array(a, 4 + k * 28); b = new Float32Array(a, 4, k * 7); mask = new Float32Array(n); for (let i = 0; i < n; i++) mask[i] = u[i] / 255; } catch { mask = null; await slow(); }
  if (!mask) { const x = new Float32Array(3 * n);
    for (let i = 0; i < n; i++) { x[i] = d[i * 4] / 255; x[n + i] = d[i * 4 + 1] / 255; x[2 * n + i] = d[i * 4 + 2] / 255; }
    const out = await det.run({ images: new ort.Tensor('float32', x, [1, 3, S, S]) }); b = out.blk.data; mask = out.seg.data; }
  const boxes = [];
  for (let i = 0; i < b.length; i += 7) {
    const s = b[i + 4] * Math.max(b[i + 5], b[i + 6]); if (s < .2) continue;
    boxes.push({ x: tx + (b[i] - b[i + 2] / 2) / r, y: ty + (b[i + 1] - b[i + 3] / 2) / r, w: b[i + 2] / r, h: b[i + 3] / r, s });
  }
  return { boxes, seg: { data: mask, x: tx, y: ty, w: tw, h: th, r } };
}
// Textes vus par le masque mais hors de tout bloc détecté
function leftovers(seg, bs) {
  const C = 8, N = S / C, on = new Uint8Array(N * N), R = 2;
  for (let y = 0; y < N; y++) for (let x = 0; x < N; x++) {
    const X = seg.x + (x + .5) * C / seg.r, Y = seg.y + (y + .5) * C / seg.r; if (X > seg.x + seg.w || Y > seg.y + seg.h) continue;
    if (bs.some(b => X > b.x - 8 && X < b.x + b.w + 8 && Y > b.y - 8 && Y < b.y + b.h + 8)) continue;
    let k = 0; for (let v = 0; v < C; v += 2) for (let u = 0; u < C; u += 2) k += seg.data[(y * C + v) * S + x * C + u] > .3; if (k > 2) on[y * N + x] = 1; }
  const seen = new Uint8Array(N * N), out = [];
  for (let i = 0; i < N * N; i++) { if (!on[i] || seen[i]) continue; seen[i] = 1; const st = [i]; let x0 = N, y0 = N, x1 = 0, y1 = 0, n = 0;
    while (st.length) { const j = st.pop(), x = j % N, y = (j / N) | 0; n++; x0 = Math.min(x0, x); x1 = Math.max(x1, x); y0 = Math.min(y0, y); y1 = Math.max(y1, y);
      for (let v = -R; v <= R; v++) for (let u = -R; u <= R; u++) { const X = x + u, Y = y + v, k = Y * N + X; if (X >= 0 && Y >= 0 && X < N && Y < N && on[k] && !seen[k]) { seen[k] = 1; st.push(k); } } }
    if (n > 5 && x1 - x0 > 2 && x1 - x0 < N * .7 && y1 - y0 < N * .3) out.push({ x: seg.x + x0 * C / seg.r, y: seg.y + y0 * C / seg.r, w: (x1 - x0 + 1) * C / seg.r, h: (y1 - y0 + 1) * C / seg.r, s: .1, seg, strict: true }); }
  return out.sort((a, b) => b.w * b.h - a.w * a.h).slice(0, 25);
}
const inter = (a, b) => Math.max(0, Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x)) * Math.max(0, Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y));
function nms(bs) {
  bs.sort((a, b) => b.s - a.s); const k = [];
  for (const b of bs) {
    const o = k.find(a => inter(a, b) > .45 * Math.min(a.w * a.h, b.w * b.h));
    if (!o) k.push({ ...b });
    else if (b.s > .5) { const x = Math.min(o.x, b.x), y = Math.min(o.y, b.y); o.w = Math.max(o.x + o.w, b.x + b.w) - x; o.h = Math.max(o.y + o.h, b.y + b.h) - y; o.x = x; o.y = y; }
  }
  return k;
}

// --- Découpe d'un bloc en lignes
function analyseBlock(G, W, H, seg, box) {
  const p = Math.max(4, Math.min(box.w, box.h) * .06);
  const x0 = Math.max(0, Math.floor(box.x - p)), y0 = Math.max(0, Math.floor(box.y - p));
  const x1 = Math.min(W, Math.ceil(box.x + box.w + p)), y1 = Math.min(H, Math.ceil(box.y + box.h + p)), w = x1 - x0, h = y1 - y0;
  if (w < 6 || h < 6) return null;
  const im = G.getImageData(x0, y0, w, h), d = im.data;
  const m = new Uint8Array(w * h); let cnt = 0;
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) {
    const u = Math.round((x + x0 - seg.x) * seg.r), v = Math.round((y + y0 - seg.y) * seg.r);
    if (u >= 0 && v >= 0 && u < S && v < S && seg.data[v * S + u] > .25) { m[y * w + x] = 1; cnt++; }
  }
  const useSeg = cnt > w * h * .02, A = [], B = [];
  for (let i = 0; i < w * h; i++) { const l = lum(d, i * 4); (useSeg ? m[i] : 0) ? A.push(l) : B.push(l); }
  const bg = median(B);
  // texte = zones du masque nettement différentes du fond
  let far = 0; for (const l of (useSeg ? A : B)) far = Math.max(far, Math.abs(l - bg));
  const T = Math.max(28, far * .42), fg = new Uint8Array(w * h);
  let sum = [0, 0, 0], ns = 0;
  for (let i = 0; i < w * h; i++) if ((!useSeg || m[i]) && Math.abs(lum(d, i * 4) - bg) > T) { fg[i] = 1; if (Math.abs(lum(d, i * 4) - bg) > far * .75) { sum[0] += d[i * 4]; sum[1] += d[i * 4 + 1]; sum[2] += d[i * 4 + 2]; ns++; } }
  const rows = new Float32Array(h); for (let y = 0; y < h; y++) { let c = 0; for (let x = 0; x < w; x++) c += fg[y * w + x]; rows[y] = c; }
  const peak = Float32Array.from(rows).sort()[Math.floor(h * .9)] || 1, thr = Math.max(.5, peak * .05);
  let segs = [], a = -1;
  for (let y = 0; y <= h; y++) { const on = y < h && rows[y] > thr; if (on && a < 0) a = y; if (!on && a >= 0) { segs.push([a, y]); a = -1; } }
  if (!segs.length) return null;
  const big = segs.map(s => s[1] - s[0]).filter(v => v > 4); let mh = median(big.length ? big : [h]);
  // recolle accents/points aux lignes, coupe les lignes collées
  for (let i = 0; i < segs.length && segs.length > 1;) {
    const s = segs[i], sh = s[1] - s[0];
    if (sh < mh * .45) {
      const up = i ? s[0] - segs[i - 1][1] : 1e9, dn = i < segs.length - 1 ? segs[i + 1][0] - s[1] : 1e9;
      if (Math.min(up, dn) < mh * .5) { if (up <= dn) { segs[i - 1][1] = s[1]; segs.splice(i, 1); } else { segs[i + 1][0] = s[0]; segs.splice(i, 1); } continue; }
      if (sh < mh * .2) { segs.splice(i, 1); continue; }
    } i++;
  }
  const small = Math.min(...segs.map(s => s[1] - s[0]).filter(v => v >= mh * .6));
  segs = segs.flatMap(s => {
    const sh = s[1] - s[0], n = segs.length > 1 ? Math.round(sh / (small * 1.15)) : 1; if (n < 2) return [s];
    const cuts = [s[0]];
    for (let k = 1; k < n; k++) { const c = s[0] + sh * k / n; let best = c | 0; for (let y = Math.floor(c - small * .3); y <= c + small * .3; y++) if (rows[y] < rows[best]) best = y; cuts.push(best); }
    cuts.push(s[1]); return cuts.slice(1).map((c, i) => [cuts[i], c]);
  });
  const lines = [];
  for (const [ya, yb] of segs) {
    let l = w, r = -1; for (let y = ya; y < yb; y++) for (let x = 0; x < w; x++) if (fg[y * w + x]) { if (x < l) l = x; if (x > r) r = x; }
    if (r - l < 3) continue; lines.push({ x: x0 + l, y: y0 + ya, w: r - l + 1, h: yb - ya });
  }
  if (!lines.length) return null;
  const col = ns ? sum.map(v => v / ns) : [0, 0, 0];
  return { x0, y0, w, h, im, m: useSeg ? m : fg, lines, lineH: median(lines.map(l => l.h)), bg, col };
}

// Une ligne de texte ramenée à 48 pixels de haut
function strip(cv, l) {
  const p = Math.max(2, l.h * .18), H = 48, sx = l.x - p, sy = l.y - p, sw = l.w + 2 * p, sh = l.h + 2 * p;
  const w = Math.max(16, Math.min(native ? 960 : 1600, Math.round(sw * H / sh))), W = Math.max(64, Math.ceil(w / 8) * 8);
  const c = new OffscreenCanvas(W, H), g = c.getContext('2d', { willReadFrequently: true });
  g.imageSmoothingQuality = 'high'; g.fillStyle = '#7f7f7f'; g.fillRect(0, 0, W, H); g.drawImage(cv, sx, sy, sw, sh, 0, 0, w, H);
  return { W, d: g.getImageData(0, 0, W, H).data };
}
// B : caractère utile le plus probable, P : sa probabilité, M : la plus forte, toutes écritures confondues
function decode(T, B, P, M) {
  let s = '', last = 0, conf = 0, k = 0, foreign = 0;
  for (let t = 0; t < T; t++) { const b = B(t), bv = P(t); if (M(t) > bv * 3) foreign++; if (b && b !== last) { s += b === chars.length + 1 ? ' ' : chars[b - 1]; conf += bv; k++; } last = b; }
  return { text: s.trim(), conf: k ? conf / k : 0, k, foreign };
}
async function readLines(cv, ls) {
  if (!ls.length) return [];
  if (native) try { const l = ls.map(x => strip(cv, x)), b = new Uint8Array(4 + l.reduce((a, x) => a + 4 + x.d.length, 0)), v = new DataView(b.buffer); let o = 4; v.setUint32(0, l.length, true);
    for (const x of l) { v.setUint32(o, x.W, true); b.set(x.d, o + 4); o += 4 + x.d.length; }
    const f = new Float32Array(await ask('lit', b)); let q = 0; return l.map(() => { const T = f[q++], z = q; q += T * 3; return decode(T, t => allowed[f[z + t * 3]], t => f[z + t * 3 + 1], t => f[z + t * 3 + 2]); });
  } catch { await slow(); }
  const out = []; for (const l of ls) out.push(await readLine(cv, l)); return out;
}
async function readLine(cv, l) {
  const { W, d } = strip(cv, l), H = 48, n = W * H, x = new Float32Array(3 * n);
  for (let i = 0; i < n; i++) { x[i] = d[i * 4 + 2] / 127.5 - 1; x[n + i] = d[i * 4 + 1] / 127.5 - 1; x[2 * n + i] = d[i * 4] / 127.5 - 1; }
  const o = Object.values(await rec.run({ x: new ort.Tensor('float32', x, [1, 3, H, W]) }))[0], [, T, C] = o.dims, D = o.data, B = [], P = [], M = [];
  for (let t = 0; t < T; t++) { let b = 0, bv = -1, tv = 0; const q = t * C; for (const i of allowed) if (D[q + i] > bv) { bv = D[q + i]; b = i; } for (let i = 0; i < C; i++) if (D[q + i] > tv) tv = D[q + i]; B.push(b); P.push(bv); M.push(tv); }
  return decode(T, t => B[t], t => P[t], t => M[t]);
}
function joinLines(ls) {
  let s = '';
  for (const t of ls) { if (!t) continue; if (/[A-Za-z]-$/.test(s) && /^[A-Za-z]/.test(t) && !/--$/.test(s)) s = s.slice(0, -1) + t; else s += (s ? ' ' : '') + t; }
  return s.replace(/[’‘]/g, "'").replace(/[“”]/g, '"').replace(/\s+([,.!?])/g, '$1').replace(/\.{3,}|…/g, '...').replace(/([,!?])(?=[A-Za-z])/g, '$1 ').replace(/\.\.\.(?=[A-Za-z])/g, '... ').replace(/([a-z])\.(?=[A-Z])/g, '$1. ').replace(/([a-z])1\b/g, '$1 I').replace(/(^|[\s"(])[1l|](?=(?:'(?:m|ll|ve|d)|\s+(?:am|was|have|had|will|can|can't|don't|didn't|know|think|want|need|just|won't))\b)/gi, '$1I').replace(/\s+/g, ' ').trim();
}

// --- Efface le texte : fond uni si possible, sinon remplissage par les pixels voisins
function erase(b) {
  const { w, h, im, m, lineH } = b, d = im.data, R = Math.max(2, Math.round(lineH * .14));
  let e = m; // dilatation séparable
  for (const [dx, dy] of [[1, 0], [0, 1]]) { const o = new Uint8Array(w * h);
    for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) if (e[y * w + x]) for (let k = -R; k <= R; k++) { const X = x + k * dx, Y = y + k * dy; if (X >= 0 && Y >= 0 && X < w && Y < h) o[Y * w + X] = 1; } e = o; }
  const ch = [[], [], []]; for (let i = 0; i < w * h; i++) if (!e[i]) for (let c = 0; c < 3; c++) ch[c].push(d[i * 4 + c]);
  if (ch[0].length < 20) for (let c = 0; c < 3; c++) ch[c].push(b.bg);
  const med = ch.map(median); let near = 0; for (let i = 0; i < ch[0].length; i++) if (Math.abs(ch[0][i] - med[0]) + Math.abs(ch[1][i] - med[1]) + Math.abs(ch[2][i] - med[2]) < 36) near++;
  const uniform = near / ch[0].length > .72, out = new Uint8ClampedArray(d);
  if (uniform) { for (let i = 0; i < w * h; i++) if (e[i]) { out[i * 4] = med[0]; out[i * 4 + 1] = med[1]; out[i * 4 + 2] = med[2]; } }
  else {
    const f = new Float32Array(w * h * 3), known = new Uint8Array(w * h); let todo = [];
    for (let i = 0; i < w * h; i++) { if (e[i]) todo.push(i); else known[i] = 1; for (let c = 0; c < 3; c++) f[i * 3 + c] = e[i] ? med[c] : d[i * 4 + c]; }
    const all = todo.slice();
    while (todo.length) { const next = [], fill = [];
      for (const i of todo) { const x = i % w, y = (i / w) | 0; let n = 0, r = 0, g = 0, bl = 0;
        for (let v = -1; v <= 1; v++) for (let u = -1; u <= 1; u++) { const X = x + u, Y = y + v; if (X < 0 || Y < 0 || X >= w || Y >= h) continue; const j = Y * w + X; if (known[j]) { n++; r += f[j * 3]; g += f[j * 3 + 1]; bl += f[j * 3 + 2]; } }
        if (n) { fill.push(i); f[i * 3] = r / n; f[i * 3 + 1] = g / n; f[i * 3 + 2] = bl / n; } else next.push(i); }
      if (!fill.length) break; for (const i of fill) known[i] = 1; todo = next; }
    for (let it = 0; it < 40; it++) for (const i of all) { const x = i % w, y = (i / w) | 0; const N = [x ? i - 1 : i, x < w - 1 ? i + 1 : i, y ? i - w : i, y < h - 1 ? i + w : i]; for (let c = 0; c < 3; c++) f[i * 3 + c] = (f[N[0] * 3 + c] + f[N[1] * 3 + c] + f[N[2] * 3 + c] + f[N[3] * 3 + c]) / 4; }
    for (const i of all) for (let c = 0; c < 3; c++) out[i * 4 + c] = f[i * 3 + c];
  }
  return { patch: new ImageData(out, w, h), med, uniform };
}

// --- Zone libre autour du texte, pour y loger le français
function grow(G, W, H, t, med, uniform) {
  if (!uniform) return { x: t.x - t.w * .06, y: t.y - t.h * .06, w: t.w * 1.12, h: t.h * 1.12 };
  const mx = Math.max(t.w * .2, t.lineH * 1.2), my = Math.max(t.h * .4, t.lineH * 1.3);
  const X0 = Math.max(0, Math.floor(t.x - mx)), Y0 = Math.max(0, Math.floor(t.y - my)), X1 = Math.min(W, Math.ceil(t.x + t.w + mx)), Y1 = Math.min(H, Math.ceil(t.y + t.h + my));
  const w = X1 - X0, d = G.getImageData(X0, Y0, w, Y1 - Y0).data;
  const ok = (x, y) => { const i = ((y - Y0) * w + x - X0) * 4; return Math.abs(d[i] - med[0]) + Math.abs(d[i + 1] - med[1]) + Math.abs(d[i + 2] - med[2]) < 70; };
  let l = Math.max(X0, Math.floor(t.x)), r = Math.min(X1 - 1, Math.ceil(t.x + t.w)), u = Math.max(Y0, Math.floor(t.y)), b = Math.min(Y1 - 1, Math.ceil(t.y + t.h));
  const colOK = x => { let k = 0; for (let y = u; y <= b; y++) k += !ok(x, y); return k <= 1; }, rowOK = y => { let k = 0; for (let x = l; x <= r; x++) k += !ok(x, y); return k <= 1; };
  let go = true; while (go) { go = false;
    if (l > X0 && colOK(l - 1)) { l--; go = true; } if (r < X1 - 1 && colOK(r + 1)) { r++; go = true; }
    if ((b - u) < t.h + 2 * my) { if (u > Y0 && rowOK(u - 1)) { u--; go = true; } if (b < Y1 - 1 && rowOK(b + 1)) { b++; go = true; } } }
  // marge intérieure, sans descendre sous la taille du texte d'origine
  const pad = t.lineH * .22, nx = Math.min(t.x, l + pad), ny = Math.min(t.y, u + pad);
  return { x: nx, y: ny, w: Math.max(t.x + t.w, r - pad) - nx, h: Math.max(t.y + t.h, b - pad) - ny };
}

// --- Vraie forme de la bulle : pour chaque rangée, la place libre de part et d'autre du texte.
// G contient déjà la page sans son texte. La marge évite de toucher le trait, et bouche les petites ouvertures du contour.
function shape(G, W, H, t, med, lines, others) {
  const big = [Math.max(t.w * .7, t.lineH * 3), Math.max(t.h * .9, t.lineH * 3.5)], cap = [Math.max(t.w * .2, t.lineH * 1.2), Math.max(t.h * .4, t.lineH * 1.3)];
  const X0 = Math.max(0, Math.floor(t.x - big[0])), Y0 = Math.max(0, Math.floor(t.y - big[1])), X1 = Math.min(W, Math.ceil(t.x + t.w + big[0])), Y1 = Math.min(H, Math.ceil(t.y + t.h + big[1])), w = X1 - X0, h = Y1 - Y0;
  const d = G.getImageData(X0, Y0, w, h).data, wall = new Uint8Array(w * h);
  for (let i = 0; i < w * h; i++) wall[i] = Math.abs(d[i * 4] - med[0]) + Math.abs(d[i * 4 + 1] - med[1]) + Math.abs(d[i * 4 + 2] - med[2]) > 84;
  // distance au trait le plus proche ; le bord de la page compte comme un trait
  const w2 = w + 2, D2 = new Int32Array(w2 * (h + 2)), far = 1e6, D = new Int32Array(w * h);
  for (let y = 0; y < h + 2; y++) { D2[y * w2] = X0 ? far : 0; D2[y * w2 + w + 1] = X1 === W ? 0 : far; }
  for (let x = 0; x < w2; x++) { const e = (x === 0 && !X0) || (x === w + 1 && X1 === W); D2[x] = !Y0 || e ? 0 : far; D2[(h + 1) * w2 + x] = Y1 === H || e ? 0 : far; }
  const lone = i => { let k = 0; const x = i % w, y = (i / w) | 0; for (let v = -1; v <= 1; v++) for (let u = -1; u <= 1; u++) if (x + u >= 0 && y + v >= 0 && x + u < w && y + v < h) k += wall[(y + v) * w + x + u]; return k < 4; };
  for (let y = 0, i = 0; y < h; y++) for (let x = 0, j = (y + 1) * w2 + 1; x < w; x++, i++, j++) { if (wall[i] && !lone(i)) { D2[j] = 0; continue; } let m = D2[j - 1] + 3, v = D2[j - w2] + 3; if (v < m) m = v; if ((v = D2[j - w2 - 1] + 4) < m) m = v; if ((v = D2[j - w2 + 1] + 4) < m) m = v; D2[j] = m; }
  for (let y = h - 1; y >= 0; y--) for (let x = w - 1, i = y * w + x, j = (y + 1) * w2 + w; x >= 0; x--, i--, j--) { let m = D2[j], v; if (m) { if ((v = D2[j + 1] + 3) < m) m = v; if ((v = D2[j + w2] + 3) < m) m = v; if ((v = D2[j + w2 + 1] + 4) < m) m = v; if ((v = D2[j + w2 - 1] + 4) < m) m = v; D2[j] = m; } D[i] = m; }
  const R = 3 * Math.max(2, t.lineH * .3), on = new Uint8Array(w * h), st = [];
  // un autre texte dans la même bulle : chacun garde sa moitié
  let lx = X0, rx = X1, uy = Y0, by = Y1; for (const o of others) { const ox = Math.min(t.x + t.w, o.x + o.w) - Math.max(t.x, o.x), oy = Math.min(t.y + t.h, o.y + o.h) - Math.max(t.y, o.y); if (oy > ox || ox <= 0 && oy > -t.lineH) { if (o.x + o.w / 2 < t.x + t.w / 2) lx = Math.max(lx, (o.x + o.w + t.x) / 2); else rx = Math.min(rx, (t.x + t.w + o.x) / 2); } else if (ox > 0) { if (o.y + o.h / 2 < t.y + t.h / 2) uy = Math.max(uy, (o.y + o.h + t.y) / 2); else by = Math.min(by, (t.y + t.h + o.y) / 2); } }
  const free = i => { if (on[i] || D[i] <= R) return false; const x = i % w + X0, y = ((i / w) | 0) + Y0; return x >= lx && x < rx && y >= uy && y < by; };
  const push = i => { if (free(i)) { on[i] = 1; st.push(i); } };
  for (const l of lines) { const y = Math.round(l.y + l.h / 2) - Y0; for (let x = Math.round(l.x) - X0; x < l.x + l.w - X0; x += 2) if (x >= 0 && x < w && y >= 0 && y < h) push(y * w + x); }
  let open = false; while (st.length) { const i = st.pop(), x = i % w, y = (i / w) | 0; if ((!x && X0) || (!y && Y0) || (x === w - 1 && X1 < W) || (y === h - 1 && Y1 < H)) open = true; if (x) push(i - 1); if (x < w - 1) push(i + 1); if (y) push(i - w); if (y < h - 1) push(i + w); }
  // pas de contour fermé : on reste près du texte d'origine
  const bx0 = open ? Math.max(0, Math.floor(t.x - cap[0]) - X0) : 0, bx1 = open ? Math.min(w - 1, Math.ceil(t.x + t.w + cap[0]) - X0) : w - 1, by0 = open ? Math.max(0, Math.floor(t.y - cap[1]) - Y0) : 0, by1 = open ? Math.min(h - 1, Math.ceil(t.y + t.h + cap[1]) - Y0) : h - 1;
  const mid = lines.map(l => l.x + l.w / 2).sort((a, b) => a - b), cx = Math.round(mid[mid.length >> 1]), cy = t.y + t.h / 2, c = cx - X0, q = Math.max(1, Math.round(t.lineH / 8)), l = [], r = [];
  for (let y = by0; y <= by1; y += q) { let a = 0, b = w; for (let v = y; v < Math.min(y + q, by1 + 1); v++) { if (!on[v * w + c]) { a = 1; b = 0; break; } let m = c, n = c; while (m > bx0 && on[v * w + m - 1]) m--; while (n < bx1 && on[v * w + n + 1]) n++; a = Math.max(a, m); b = Math.min(b, n); } l.push(b > a ? a + X0 : 0); r.push(b > a ? b + X0 : 0); }
  const k = Math.round((cy - Y0 - by0) / q); if (!(r[k] > l[k])) return null; // texte posé hors d'une bulle nette
  let u = k, z = k; while (u > 0 && r[u - 1] > l[u - 1]) u--; while (z < r.length - 1 && r[z + 1] > l[z + 1]) z++;
  return { cx, cy: Math.round(cy), y: Y0 + by0 + u * q, q, l: l.slice(u, z + 1), r: r.slice(u, z + 1), open };
}

// --- Police la plus proche : on réécrit la même ligne dans chaque police et on compare l'encre
const FH = 36, STY = Object.keys(FONTS).flatMap(id => [[id, 0], [id, 1]]);
const tcv = new OffscreenCanvas(1400, 110), tg = tcv.getContext('2d', { willReadFrequently: true }), ncv = new OffscreenCanvas(700, FH), ng = ncv.getContext('2d', { willReadFrequently: true });
function inkOf(cv, l, bg) { // ligne d'origine ramenée à FH pixels de haut, encre entre 0 et 1
  const w = Math.min(700, Math.max(20, Math.round(l.w * FH / l.h))); ng.clearRect(0, 0, 700, FH); ng.imageSmoothingQuality = 'high'; ng.drawImage(cv, l.x, l.y, l.w, l.h, 0, 0, w, FH); const d = ng.getImageData(0, 0, w, FH).data, o = new Float32Array(w * FH); let m = 1; for (let i = 0; i < o.length; i++) m = Math.max(m, o[i] = Math.abs(lum(d, i * 4) - bg)); for (let i = 0; i < o.length; i++) o[i] = Math.min(1, o[i] / (m * .85)); return { o, w }; }
function likeness(ref, text, id, it) {
  tg.clearRect(0, 0, 1400, 110); tg.font = spec(id, it, 60); tg.fillStyle = '#000'; const m = tg.measureText(text), l = m.actualBoundingBoxLeft, W = l + m.actualBoundingBoxRight, U = m.actualBoundingBoxAscent, H = U + m.actualBoundingBoxDescent; if (!(W > 4 && H > 4)) return -1; const z = Math.min(1, 1390 / W); if (z < 1) tg.font = spec(id, it, 60 * z);
  tg.fillText(text, l * z, U * z); ng.clearRect(0, 0, 700, FH); ng.drawImage(tcv, 0, 0, W * z, H * z, 0, 0, ref.w, FH); const d = ng.getImageData(0, 0, ref.w, FH).data, r = ref.o; let ab = 0, aa = 0, bb = 0, sa = 0, sb = 0; const n = r.length; for (let i = 0; i < n; i++) { const b = d[i * 4 + 3] / 255, a = r[i]; ab += a * b; aa += a * a; bb += b * b; sa += a; sb += b; }
  const cor = (ab - sa * sb / n) / Math.sqrt(Math.max(1e-6, (aa - sa * sa / n) * (bb - sb * sb / n))), ar = Math.abs(Math.log((W / H) / (ref.w / FH))), ink = Math.abs(Math.log((sa + 1) / (sb + 1))); return cor - ar * 1.2 - ink * .25; }
const TYPED = new Set(['bangers', 'lucky', 'anton', 'marker', 'creep', 'elite', 'garam4', 'garam7', 'open4', 'open7']); // styles très différents, toujours essayés
function styleScores(cv, b, L, only) { const T = L.map((l, i) => ({ t: l.text, l: b.lines[i], c: l.conf })).filter(x => x.t.length > 3 && x.t.length < 45 && x.c > .75).sort((a, b) => b.t.length - a.t.length).slice(0, 2); if (!T.length) return null; const s = new Float32Array(STY.length).fill(-9); let k = 0; T.forEach((x, n) => { const r = inkOf(cv, x.l, b.bg), w = x.t.length; STY.forEach(([id, it], i) => { if (only && !only.has(i)) return; const v = w * likeness(r, x.t, id, it); s[i] = n ? s[i] + v : v; }); k += w; }); return { s: s.map(v => v / k), k: Math.min(60, k) }; }
// Le plus long texte est comparé à tout, les suivants aux styles plausibles. Une série garde le même lettrage : une fois reconnu, il suffit de le confirmer.
const LETTERING = new Map(), top1 = a => a.reduce((m, v, i) => v > a[m] ? i : m, 0);
function styleAll(cv, res, serie) { const l = [...res].sort((a, b) => b.en.length - a.en.length), tot = new Float32Array(STY.length), sum = r => { if (r.sty) r.sty.s.forEach((v, i) => tot[i] += v * r.sty.k); }; if (!l.length) return;
  const few = (t, n) => new Set([...[...t.keys()].sort((a, b) => t[b] - t[a]).slice(0, n), ...[...STY.keys()].filter(i => (TYPED.has(STY[i][0]) || STY[i][0][1] === '-') && !STY[i][1])]);
  let M = serie ? LETTERING.get(serie) : null; if (M && M.t.length !== STY.length) M = null;
  let from = 0, only = null;
  if (M?.n >= 3) { only = few(M.t, 5); const r = l[0]; r.sty = styleScores(cv, r.b, r.L, only); from = 1;
    // le lettrage habituel ne convient plus : on recommence avec toutes les polices
    if (r.sty && r.sty.s[top1(r.sty.s)] < M.best - .15) { only = null; from = 0; } else sum(r); }
  for (let i = from; i < l.length; i++) { const r = l[i], full = !only && i < 2; r.sty = styleScores(cv, r.b, r.L, full ? null : only ??= few(tot, 10)); sum(r); }
  if (serie && l.some(r => r.sty)) { const g = l.filter(r => r.sty), k = g.reduce((a, r) => a + r.sty.k, 0), m = tot.map(v => v / k), best = m[top1(m)]; if (LETTERING.size > 20) LETTERING.clear(); if (!M) LETTERING.set(serie, { t: m, n: 1, best }); else { for (let i = 0; i < m.length; i++) if (m[i] > -5) M.t[i] = M.t[i] * .7 + m[i] * .3; M.best = M.best * .7 + best * .3; M.n++; } } }
function chooseFonts(res) { // même lettrage sur toute la page, sauf si une bulle s'en écarte nettement
  const tot = new Float32Array(STY.length); for (const r of res) if (r.sty) r.sty.s.forEach((v, i) => tot[i] += v * r.sty.k); const top = a => a.reduce((m, v, i) => v > a[m] ? i : m, 0), pg = top(tot);
  for (const r of res) { let i = pg; if (r.sty) { const j = top(r.sty.s); if (r.sty.s[j] - r.sty.s[pg] > .18 && r.sty.s[j] > (r.sty.k > 14 ? .2 : .5)) i = j; } if (res.some(x => x.sty)) { r.font = STY[i][0]; r.ital = STY[i][1]; } } }

async function analyse({ bitmap, region, serie }) {
  const T0 = performance.now(), D0 = { puce: 0 }; mesure = D0;
  const W = bitmap.width, H = bitmap.height, cv = new OffscreenCanvas(W, H), G = cv.getContext('2d', { willReadFrequently: true });
  G.fillStyle = '#fff'; G.fillRect(0, 0, W, H); G.drawImage(bitmap, 0, 0); bitmap.close();
  const jobs = [];
  if (region) {
    const p = Math.max(region.w, region.h) * .25, x = Math.max(0, region.x - p), y = Math.max(0, region.y - p), w = Math.min(W, region.x + region.w + p) - x, h = Math.min(H, region.y + region.h + p) - y;
    // la zone entourée à la main est large : on se resserre sur le texte trouvé dedans, sans le trait de la bulle
    const { boxes, seg } = await detectTile(cv, x, y, w, h), inside = nms(boxes.filter(b => { const X = b.x + b.w / 2, Y = b.y + b.h / 2; return X > region.x && Y > region.y && X < region.x + region.w && Y < region.y + region.h; }));
    if (inside.length > 1) for (const b of inside) jobs.push({ box: b, seg });
    else { let x0 = 1e9, y0 = 1e9, x1 = -1, y1 = -1; for (let v = 0; v < S; v += 2) for (let u = 0; u < S; u += 2) { if (seg.data[v * S + u] < .5) continue; const X = seg.x + u / seg.r, Y = seg.y + v / seg.r; if (X < region.x || Y < region.y || X > region.x + region.w || Y > region.y + region.h) continue; x0 = Math.min(x0, X); x1 = Math.max(x1, X); y0 = Math.min(y0, Y); y1 = Math.max(y1, Y); }
      if (inside[0]) { const b = inside[0]; x1 = Math.max(x1, b.x + b.w); y1 = Math.max(y1, b.y + b.h); x0 = Math.min(x0, b.x); y0 = Math.min(y0, b.y); }
      jobs.push({ box: x1 - x0 > 8 && y1 - y0 > 6 ? { ...region, x: x0, y: y0, w: x1 - x0, h: y1 - y0 } : region, seg }); }
  } else {
    const tiles = []; const L = Math.max(W, H), s = Math.min(W, H);
    if (L / s <= 1.9) tiles.push([0, 0, W, H]);
    else { const t = s * 1.45, step = t * .82; for (let o = 0; ; o += step) { const q = Math.min(o, L - t); tiles.push(H >= W ? [0, q, W, t] : [q, 0, t, H]); if (o >= L - t) break; } }
    let bs = [], segs = [];
    for (const t of tiles) { const { boxes, seg } = await detectTile(cv, ...t); bs.push(...boxes.map(b => ({ ...b, seg }))); segs.push(seg); }
    bs = nms(bs); const strong = bs.filter(b => b.s > .35 || b.w * b.h < W * H * .06); bs = strong.slice(); for (const s of segs) for (const x of leftovers(s, bs)) if (!strong.some(b => inter(x, b) > 0)) { bs.push(x); strong.push(x); }
    for (const b of bs) jobs.push({ box: b, seg: b.seg });
  }
  const res = [], all = [];
  for (const { box, seg } of jobs) {
    const b = analyseBlock(G, W, H, seg, box); if (!b) continue;
    // deux bulles collées prises pour une seule : les lignes ne sont plus l'une sous l'autre
    const cut = region || box.part ? -1 : b.lines.findIndex((l, i) => { const o = b.lines[i - 1]; return o && Math.min(l.x + l.w, o.x + o.w) - Math.max(l.x, o.x) < Math.min(l.w, o.w) * .1; });
    if (cut > 0) { for (const L of [b.lines.slice(0, cut), b.lines.slice(cut)]) { const x = Math.min(...L.map(l => l.x)), y = L[0].y, e = b.lineH * .12; jobs.push({ box: { ...box, x: x - e, y: y - e, w: Math.max(...L.map(l => l.x + l.w)) - x + 2 * e, h: L.at(-1).y + L.at(-1).h - y + 2 * e, part: 1 }, seg }); } continue; }
    all.push({ box, b });
  }
  const T1 = performance.now(); D0.trouver = T1 - T0;
  // le fond est refait pendant que la puce lit les lignes
  const lit = readLines(cv, all.flatMap(x => x.b.lines)); lit.catch(() => {}); for (const x of all) x.er = erase(x.b);
  const read = await lit, T2 = performance.now(); let at = 0; D0.lire = T2 - T1;
  for (const { box, b, er } of all) {
    const L = read.slice(at, at += b.lines.length);
    const n = L.reduce((a, l) => a + l.k, 0), conf = n ? L.reduce((a, l) => a + l.conf * l.k, 0) / n : 0, foreign = L.reduce((a, l) => a + l.foreign, 0);
    const en = joinLines(L.map(l => l.text));
    if (!region && /all rights reserved|copyright|https?:|www\.|\.(com|net|org)\b/i.test(en)) continue;
    const unit = /^\*\s*(?:about |approx\.? |roughly )?\d[\d.,]*\s*(?:feet|foot|ft|inch(?:es)?|miles?|yards?|pounds?|lbs?|ounces?)\.?$/i.test(en) && conf > .6;
    const letters = (en.match(/[A-Za-z]/g) || []).length;
    if (!region && !unit && (!letters || conf < .55 || foreign > n * .5 || letters < en.replace(/[\s.!?]/g, '').length * .5)) continue;
    if (box.s < .35 && !region && !unit && (conf < (box.strict ? .85 : .75) || foreign > n * .2 || letters < 6 || (box.strict && !/[A-Za-z']{2,}\s+[A-Za-z']+/.test(en)))) continue;
    const lx = Math.min(...b.lines.map(l => l.x)), ly = Math.min(...b.lines.map(l => l.y));
    res.push({ b, L, er, en, conf, unit, t: { x: lx, y: ly, w: Math.max(...b.lines.map(l => l.x + l.w)) - lx, h: Math.max(...b.lines.map(l => l.y + l.h)) - ly, lineH: b.lineH } });
  }
  styleAll(cv, res, serie); chooseFonts(res); const T3 = performance.now(); D0.police = T3 - T2;
  for (const r of res) G.putImageData(r.er.patch, r.b.x0, r.b.y0);
  const lumc = c => c[0] * .299 + c[1] * .587 + c[2] * .114;
  const fin = res.map(({ b, er, en, conf, unit, t, font, ital }, me) => {
    let col = b.col.map(Math.round); const bgL = lumc(er.med);
    if (Math.max(...col) - Math.min(...col) < 45) col = lumc(col) > bgL ? [255, 255, 255] : [0, 0, 0];
    const z = grow(G, W, H, t, er.med, er.uniform);
    const f = er.uniform ? shape(G, W, H, t, er.med, b.lines, res.filter((_, i) => i !== me).map(r => r.t)) : null; if (f) Object.assign(f, { bx: z.x, by: z.y, bw: z.w, bh: z.h });
    const up = (en.match(/[A-Z]/g) || []).length, lo = (en.match(/[a-z]/g) || []).length;
    return { f, patch: er.patch, px: b.x0, py: b.y0, en, conf, unit, x: z.x, y: z.y, w: z.w, h: z.h, lineH: t.lineH, pitch: b.lines.length > 1 ? median(b.lines.slice(1).map((l, i) => l.y + l.h / 2 - b.lines[i].y - b.lines[i].h / 2)) : 0, lines: b.lines.length, upper: up > lo, font, ital, color: `rgb(${col})`, halo: er.uniform ? null : (lumc(col) > 127 ? '#000' : '#fff'), oy: t.y };
  });
  D0.forme = performance.now() - T3; fin.temps = D0; return fin;
}
let q = Promise.resolve();
onmessage = ({ data }) => { q = q.then(async () => {
  try { const r = data.init ? await init() : data.font ? (await addUserFont(self.fonts, data.font), STY.push([data.font.id, 0], [data.font.id, 1]), 1) : await analyse(data); postMessage({ id: data.id, r }); } catch (e) { postMessage({ id: data.id, err: String(e?.message || e) }); } }); };

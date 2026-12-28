// Lecture des fichiers à convertir, page par page : ZIP, EPUB, TAR, RAR, 7Z, PDF, images
export const IMG = /\.(jpe?g|png|webp|gif|bmp|avif)$/i, ARCH = /\.(cbz|zip|cbr|rar|cb7|7z|cbt|tar|epub|pdf)$/i;
const coll = new Intl.Collator('fr', { numeric: true, sensitivity: 'base' }), L1 = new TextDecoder('latin1');
export const mime = n => ({ png: 'image/png', webp: 'image/webp', gif: 'image/gif', bmp: 'image/bmp', avif: 'image/avif' })[n.split('.').pop().toLowerCase()] || 'image/jpeg';
const bytes = async (f, a, b) => new Uint8Array(await f.slice(a, b).arrayBuffer()), bad = n => /__MACOSX|(^|\/)\._/.test(n);
export class NeedPassword extends Error {}

// --- ZIP lu par morceaux, sans charger tout le fichier
async function zipList(f) {
  const tail = await bytes(f, Math.max(0, f.size - 66000), f.size); let e = -1; for (let i = tail.length - 22; i >= 0; i--) if (tail[i] === 0x50 && tail[i + 1] === 0x4b && tail[i + 2] === 5 && tail[i + 3] === 6) { e = i; break; } if (e < 0) throw Error('archive incomplète ou abîmée');
  const v = new DataView(tail.buffer), big = (d, o) => Number(d.getBigUint64(o, true)); let n = v.getUint16(e + 10, true), size = v.getUint32(e + 12, true), off = v.getUint32(e + 16, true);
  if (off === 0xffffffff || n === 0xffff || size === 0xffffffff) { const q = e - 20; if (q < 0 || v.getUint32(q, true) !== 0x07064b50) throw Error('archive non reconnue'); const d = new DataView((await bytes(f, big(v, q + 8), big(v, q + 8) + 56)).buffer); n = big(d, 32); size = big(d, 40); off = big(d, 48); }
  const c = await bytes(f, off, off + size), d = new DataView(c.buffer), out = [], U = new TextDecoder(); let p = 0;
  for (let i = 0; i < n && p + 46 <= c.length; i++) { if (d.getUint32(p, true) !== 0x02014b50) throw Error('archive abîmée'); const fl = d.getUint16(p + 8, true), m = d.getUint16(p + 10, true), nl = d.getUint16(p + 28, true), xl = d.getUint16(p + 30, true), cl = d.getUint16(p + 32, true); let cs = d.getUint32(p + 20, true), us = d.getUint32(p + 24, true), lo = d.getUint32(p + 42, true); const raw = c.subarray(p + 46, p + 46 + nl);
    for (let x = p + 46 + nl; x + 4 <= p + 46 + nl + xl;) { const id = d.getUint16(x, true), l = d.getUint16(x + 2, true); if (id === 1) { let y = x + 4; if (us === 0xffffffff) { us = big(d, y); y += 8; } if (cs === 0xffffffff) { cs = big(d, y); y += 8; } if (lo === 0xffffffff) lo = big(d, y); } x += 4 + l; }
    let name = U.decode(raw); if (name.includes('\ufffd')) name = L1.decode(raw); name = name.replace(/\\/g, '/'); if (!name.endsWith('/') && !bad(name)) out.push({ name, m, cs, lo, enc: fl & 1 }); p += 46 + nl + xl + cl; }
  return out; }
async function zipGet(f, e) { if (e.enc) throw Error('fichier protégé par un mot de passe'); const h = new DataView((await bytes(f, e.lo, e.lo + 30)).buffer), a = e.lo + 30 + h.getUint16(26, true) + h.getUint16(28, true), b = f.slice(a, a + e.cs); if (e.m === 0) return b; if (e.m !== 8) throw Error('compression non gérée'); return new Response(b.stream().pipeThrough(new DecompressionStream('deflate-raw'))).blob(); }
const typed = async (b, n) => new Blob([b], { type: mime(n) });

// --- EPUB : l'ordre vient du livre, pas des noms de fichiers
async function epubOrder(f, list) {
  const by = new Map(list.map(e => [e.name.toLowerCase(), e])), txt = async n => { const e = by.get(n.toLowerCase()); return e ? (await zipGet(f, e)).text() : ''; }, X = t => new DOMParser().parseFromString(t, 'text/html'), res = (base, h) => { try { return decodeURIComponent(new URL(h, 'http://x/' + base).pathname.slice(1)); } catch { return ''; } };
  const enc = await txt('META-INF/encryption.xml'); if (by.has('meta-inf/rights.xml') || /EncryptedData/i.test(enc) && [...enc.matchAll(/CipherReference[^>]*URI="([^"]+)"/gi)].some(m => !/\.(otf|ttf|woff2?)$/i.test(m[1]))) throw Error('livre protégé (DRM) : je ne peux pas l\'ouvrir');
  const opf = (await txt('META-INF/container.xml')).match(/full-path="([^"]+)"/)?.[1]; if (!opf) return null; const o = new DOMParser().parseFromString(await txt(opf), 'application/xml'), man = new Map([...o.getElementsByTagNameNS('*', 'item')].map(i => [i.getAttribute('id'), res(opf, i.getAttribute('href') || '')])), out = []; let words = 0, n = 0;
  for (const r of o.getElementsByTagNameNS('*', 'itemref')) { const p = man.get(r.getAttribute('idref')); if (!p) continue; n++; if (IMG.test(p)) { const e = by.get(p.toLowerCase()); if (e) out.push(e); continue; } const d = X(await txt(p)); words += (d.body?.textContent || '').trim().length; for (const i of d.querySelectorAll('img, image')) { const h = i.getAttribute('src') || i.getAttribute('xlink:href') || i.getAttribute('href'), e = h && by.get(res(p, h).toLowerCase()); if (e && !out.includes(e)) out.push(e); } }
  if (words > 400 * Math.max(1, out.length) && words > 20000) throw Error('c\'est un livre de texte, pas un manga en images'); return out.length >= n * .5 ? out : null; }

async function tarList(f) { const out = []; let p = 0, long = ''; const T = new TextDecoder(), str = (h, a, n) => T.decode(h.subarray(a, a + n)).replace(/\0[\s\S]*$/, ''); while (p + 512 <= f.size) { const h = await bytes(f, p, p + 512); if (!h[0]) break; const size = h[124] & 0x80 ? Number(new DataView(h.buffer).getBigUint64(128)) : parseInt(str(h, 124, 12).trim() || '0', 8), t = String.fromCharCode(h[156]); if (!(size >= 0)) throw Error('archive abîmée'); const a = p + 512;
    if (t === 'L') long = T.decode(await bytes(f, a, a + size)).replace(/\0[\s\S]*$/, ''); else if (t === 'x') long = T.decode(await bytes(f, a, a + size)).match(/\d+ path=(.*)\n/)?.[1] || long; else { const pre = str(h, 257, 5) === 'ustar' ? str(h, 345, 155) : '', name = long || (pre ? pre + '/' : '') + str(h, 0, 100); long = ''; if ((t === '0' || t === '\0') && !bad(name)) out.push({ name, a, size }); } p = a + Math.ceil(size / 512) * 512; } return out; }
const unpack = (file, kind, list) => new Promise((ok, ko) => { const w = new Worker('unpack.worker.mjs', { type: 'module' }), out = []; w.onmessage = ({ data: d }) => { if (d.err) { w.terminate(); ko(Error(d.err)); } else if (d.names) { w.terminate(); ok(d.names.map(name => ({ name }))); } else if (d.end) { w.terminate(); ok(out); } else out.push({ name: d.name, blob: new Blob([d.buf], { type: mime(d.name) }) }); }; w.onerror = e => { w.terminate(); ko(Error(e.message || 'archive illisible')); }; w.postMessage({ file, kind, list }); });

// --- PDF
// Images JPEG rangées telles quelles dans le PDF : les reprendre évite toute perte
async function jpegIndex(f) { const S = 8 << 20, K = 6000, out = []; let p = 0;
  while (p < f.size) { const t = L1.decode(await bytes(f, p, Math.min(f.size, p + S + K))), end = Math.min(S, t.length); let i = 0, jump = 0;
    while ((i = t.indexOf('/DCTDecode', i)) >= 0 && i < end) { const s = t.indexOf('stream', i), o = t.lastIndexOf('obj', i); if (s < 0 || o < 0 || s - o > K) { i += 10; continue; } const d = t.slice(o + 3, s), num = k => +(d.match(new RegExp('/' + k + '\\s+(\\d+)(?!\\s+\\d+\\s+R)'))?.[1] || 0); let a = s + 6; if (t[a] === '\r') a++; if (t[a] === '\n') a++; const len = num('Length');
      if (/\/Subtype\s*\/Image/.test(d) && /\/Filter\s*(\[\s*)?\/DCTDecode\s*(\]|\/|>)/.test(d) && !/\/(SMask|Mask|Decode)\b|DeviceCMYK/.test(d) && num('Width') && num('Height')) out.push({ w: num('Width'), h: num('Height'), a: p + a, len }); i = a; if (len) { if (a + len >= end) { jump = a + len; break; } i = a + len; } }
    p += Math.max(jump, end); } return out; }
async function jpegGet(f, j) { let n = j.len; if (!n) { let q = j.a; for (;;) { const t = L1.decode(await bytes(f, q, q + (1 << 20) + 16)), i = t.indexOf('endstream'); if (i >= 0) { n = q + i - j.a; break; } q += 1 << 20; if (q > f.size) return null; } } const h = await bytes(f, j.a, j.a + 3); return h[0] === 0xff && h[1] === 0xd8 && h[2] === 0xff ? f.slice(j.a, j.a + n, 'image/jpeg') : null; }
const canvas = (w, h) => new OffscreenCanvas(Math.max(1, Math.round(w)), Math.max(1, Math.round(h)));
const grey = (src, r) => { const k = canvas(48, 64), g = k.getContext('2d', { willReadFrequently: true }); g.fillStyle = '#fff'; g.fillRect(0, 0, 48, 64); g.imageSmoothingQuality = 'high'; g.drawImage(src, ...(r || [0, 0, src.width, src.height]), 0, 0, 48, 64); const d = g.getImageData(0, 0, 48, 64).data; k.width = k.height = 0; const o = new Float32Array(3072); for (let i = 0; i < 3072; i++) o[i] = d[i * 4] * .3 + d[i * 4 + 1] * .59 + d[i * 4 + 2] * .11; return o; };
export const diff = (a, b) => { let s = 0; for (let i = 0; i < a.length; i++) s += Math.abs(a[i] - b[i]); return s / a.length; }; export { grey };
const mul = (a, b) => [a[0] * b[0] + a[2] * b[1], a[1] * b[0] + a[3] * b[1], a[0] * b[2] + a[2] * b[3], a[1] * b[2] + a[3] * b[3], a[0] * b[4] + a[2] * b[5] + a[4], a[1] * b[4] + a[3] * b[5] + a[5]];
async function openPdf(f, pw) {
  const pdf = await import('./lib/pdf.min.mjs'), O = pdf.OPS; pdf.GlobalWorkerOptions.workerSrc = 'lib/pdf.worker.min.mjs';
  class R extends pdf.PDFDataRangeTransport { requestDataRange(a, b) { bytes(f, a, b).then(d => this.onDataRange(a, d), () => this.abort()); } }
  let ask = 0; const task = pdf.getDocument({ range: new R(f.size, null), rangeChunkSize: 1 << 20, disableAutoFetch: true, disableStream: true, password: pw, wasmUrl: new URL('lib/pdfwasm/', location.href).href }); task.onPassword = () => { ask = 1; task.destroy(); }; let d; try { d = await task.promise; } catch (e) { if (ask || e?.name === 'PasswordException') throw new NeedPassword('mot de passe requis'); throw Error('PDF illisible'); }
  let idx = null; const used = new Set(), kids = new Map();
  // l'image unique de la page et sa place ; null si la page contient aussi du texte ou des dessins
  const single = (pg, v) => { const st = [...(pg._intentStates?.values() || [])].find(s => s.operatorList?.fnArray?.length)?.operatorList; if (!st) return null; let m = v.transform, im = null, mode = 0; const stack = [];
    for (let i = 0; i < st.fnArray.length; i++) { const f = st.fnArray[i], a = st.argsArray[i]; if (f === O.save) stack.push(m); else if (f === O.restore) m = stack.pop() || m; else if (f === O.transform) m = mul(m, a); else if (f === O.paintFormXObjectBegin) { stack.push(m); if (a?.[0]) m = mul(m, a[0]); } else if (f === O.paintFormXObjectEnd) m = stack.pop() || m; else if (f === O.setTextRenderingMode) mode = a[0];
      else if (f === O.paintImageXObject) { if (im) return null; im = { w: a[1], h: a[2], m }; } else if ([O.showText, O.showSpacedText, O.nextLineShowText, O.nextLineSetSpacingShowText].includes(f)) { if (mode !== 3) return null; } else if ([O.paintInlineImageXObject, O.paintInlineImageXObjectGroup, O.paintImageXObjectRepeat, O.paintImageMaskXObject, O.paintImageMaskXObjectGroup, O.paintImageMaskXObjectRepeat, O.paintSolidColorImageMask, O.shadingFill, O.beginAnnotation].includes(f)) return null; else if (im && ([O.fill, O.eoFill, O.stroke, O.fillStroke, O.eoFillStroke, O.closeStroke, O.closeFillStroke].includes(f) || (f === O.constructPath && a?.[0] !== O.endPath && typeof a?.[0] === 'number'))) return null; }
    if (!im || Math.abs(im.m[1]) + Math.abs(im.m[2]) > .5) return null; const x = Math.min(im.m[4], im.m[4] + im.m[0]), y = Math.min(im.m[5], im.m[5] + im.m[3]), w = Math.abs(im.m[0]), h = Math.abs(im.m[3]); return { ...im, x, y, dw: w, dh: h }; };
  const paint = async (pg, s) => { const v = pg.getViewport({ scale: s }), c = canvas(v.width, v.height), g = c.getContext('2d', { alpha: false }); g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height); await pg.render({ canvasContext: g, canvas: null, viewport: v }).promise; return [c, v]; };
  return { n: d.numPages, names: null, close: () => task.destroy(),
    async page(i, full) { const pg = await d.getPage(i + 1); let t, v; try { const v0 = pg.getViewport({ scale: 1 }), _ = [t, v] = await paint(pg, 420 / v0.width), im = single(pg, v); let scale = 1600 / Math.min(v0.width, v0.height);
        if (im) { scale = im.w / (im.dw / v.scale); const inside = im.x > -v.width * .012 && im.y > -v.height * .012 && im.x + im.dw < v.width * 1.012 && im.y + im.dh < v.height * 1.012;
          if (!full && inside) { idx ??= await jpegIndex(f).catch(() => []); const l = idx.filter(j => j.w === im.w && j.h === im.h), ref = grey(t, [im.x, im.y, im.dw, im.dh]); l.sort((a, b) => used.has(a) - used.has(b)); if (kids.has(i)) l.unshift(kids.get(i));
            for (const j of l) { let b; if (!j.sig) { b = await jpegGet(f, j); if (!b) { j.w = 0; continue; } let bm; try { bm = await createImageBitmap(b); } catch { j.w = 0; continue; } if (bm.width === im.w && bm.height === im.h) j.sig = grey(bm); else j.w = 0; bm.close(); } if (j.sig && diff(j.sig, ref) < 7) { b ??= await jpegGet(f, j); used.add(j); kids.set(i, j); return { blob: b }; } } } }
        scale = Math.max(1, Math.min(scale, 3200 / Math.min(v0.width, v0.height), Math.sqrt(15e6 / (v0.width * v0.height)))); const [c] = await paint(pg, scale); const o = await c.convertToBlob({ type: 'image/jpeg', quality: .95 }); c.width = c.height = 0; return { blob: o }; } finally { if (t) t.width = t.height = 0; pg.cleanup(); if (i % 8 === 7) await d.cleanup().catch(() => {}); } } }; }

// --- Ouverture : renvoie { n, names, page(i) }, ou d'autres fichiers trouvés dedans
export async function openSource(f, { pw, only, list: brief } = {}) {
  const list = (l, get) => { const s = { all: l, n: 0, names: [], close() {} }, img = l.filter(e => IMG.test(e.name)); s.set = k => { const x = k ? img.filter(e => k.includes(e.name)) : img; s.names = x.map(e => e.name); s.n = x.length; s.page = async i => ({ blob: await get(x[i]) }); return s; }; return s.set(only); };
  if (Array.isArray(f)) return list(f.map(x => ({ name: x.webkitRelativePath || x.name, x })).sort((a, b) => coll.compare(a.name, b.name)), async e => e.x);
  const h = await bytes(f, 0, 265), sig = L1.decode(h), byName = l => l.sort((a, b) => coll.compare(a.name, b.name));
  if (sig.startsWith('PK')) { const l = byName(await zipList(f)), g = async e => typed(await zipGet(f, e), e.name); if (l.some(e => /^META-INF\/container\.xml$/i.test(e.name))) { const o = await epubOrder(f, l); const s = list(o || l, g); if (!s.n) throw Error('aucune image dedans'); return s; } const s = list(l, g); s.file = g; return s; }
  if (sig.startsWith('Rar!')) return list(byName(await unpack(f, 'rar', brief)), async e => e.blob);
  if (sig.startsWith('7z\xbc\xaf')) return list(byName(await unpack(f, '7z', brief)), async e => e.blob);
  if (sig.slice(257, 262) === 'ustar' || /\.(cbt|tar)$/i.test(f.name)) { const g = async e => f.slice(e.a, e.a + e.size, mime(e.name)), s = list(byName(await tarList(f)), g); s.file = g; return s; }
  if (sig.includes('%PDF')) return openPdf(f, pw);
  if (IMG.test(f.name)) return openSource([f]);
  throw Error('format non reconnu'); }

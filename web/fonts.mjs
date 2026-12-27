// Polices libres (OFL ou Apache-2.0) proches des lettrages de BD
export const FONTS = {
  comic: { label: 'Comic Neue gras', it: 1 },
  comicl: { label: 'Comic Neue', it: 1 },
  balsa7: { label: 'Balsamiq gras', it: 1 },
  balsa4: { label: 'Balsamiq', it: 1 },
  shan7: { label: 'Shantell gras', it: 1 },
  shan4: { label: 'Shantell', it: 1 },
  patrick: { label: 'Patrick Hand', it: 0 },
  coming: { label: 'Coming Soon', it: 0 },
  archi: { label: 'Architects Daughter', it: 0 },
  kalam7: { label: 'Kalam gras', it: 0 },
  kalam4: { label: 'Kalam', it: 0 },
  handl: { label: 'Handlee', it: 0 },
  indie: { label: 'Indie Flower', it: 0 },
  gloria: { label: 'Gloria Hallelujah', it: 0 },
  walter: { label: 'Walter Turncoat', it: 0 },
  boog: { label: 'Boogaloo', it: 0 },
  snig4: { label: 'Sniglet', it: 0 },
  marker: { label: 'Permanent Marker', it: 0 },
  bangers: { label: 'Bangers', it: 0 },
  lucky: { label: 'Luckiest Guy', it: 0 },
  anton: { label: 'Anton', it: 0 },
  creep: { label: 'Creepster, horreur', it: 0 },
  elite: { label: 'Special Elite, machine à écrire', it: 0 },
  garam7: { label: 'Garamond gras', it: 1 },
  garam4: { label: 'Garamond, récit', it: 1 },
  open7: { label: 'Open Sans gras', it: 1 },
  open4: { label: 'Open Sans', it: 1 },
};
export async function loadFonts(set) { await Promise.all(Object.entries(FONTS).flatMap(([id, f]) => ['', ...(f.it ? ['-i'] : [])].map(async x => { const face = new FontFace('L-' + id + x, `url(${new URL(`fonts/${id}${x}.woff2`, import.meta.url).href})`); set.add(await face.load()); }))); }
// vraie italique si elle existe, sinon lettres penchées par le navigateur
export const spec = (id, it, s) => { const f = FONTS[id] ? id : 'comic'; return (it && FONTS[f].it ? `${s}px "L-${f}-i"` : `${it ? 'italic ' : ''}${s}px "L-${f}"`) + (f === 'comic' ? '' : ', "L-comic"'); }; // Comic Neue complète les lettres manquantes
// police importée par l'utilisateur
export async function addUserFont(set, { id, label, buf }) { const face = new FontFace('L-' + id, buf); set.add(await face.load()); FONTS[id] = { label, it: 0, user: 1 }; }

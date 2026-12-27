export function prep(s) {
  const L = (s.match(/[a-z]/g) || []).length, U = (s.match(/[A-Z]/g) || []).length;
  if (U > L) { s = s.toLowerCase(); }
  s = s.replace(/\b([A-Za-z])(?:-\1)+(?=[a-z])/gi, '$1');          // b-b-but -> but
  s = s.replace(/\bi\b(?!\.)/g, 'I').replace(/(^|[.!?]["']?\s+|^\W+)([a-z])/g, (m, a, b) => a + b.toUpperCase());
  return s.replace(/\bmr\b/g, 'Mr').replace(/\bmrs\b/g, 'Mrs').replace(/\bdr\b/g, 'Dr').replace(/([!?]){3,}/g, '$1$1');
}
export const post = s => s.replace(/^(\W*)(?:Um+|Uh+|Er)\b/, '$1Euh').replace(/\s+([!?;:»])/g, '\u00a0$1').replace(/([^\s!?.\u00a0(])([!?])/g, '$1\u00a0$2').replace(/«\s*/g, '«\u00a0').replace(/…/g, '...').replace(/’/g, "'").trim();

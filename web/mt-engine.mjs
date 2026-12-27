// Moteur de traduction anglais -> français (Bergamot, modèle Mozilla)
export async function createMT(create, wasmBinary, model, lex, vocab) {
  const b = await create({ wasmBinary });
  const mem = (buf, al) => { const m = new b.AlignedMemory(buf.byteLength, al); m.getByteArrayView().set(new Int8Array(buf)); return m; };
  const vocabs = new b.AlignedMemoryList(); vocabs.push_back(mem(vocab, 64));
  const cfg = `beam-size: 1
normalize: 1.0
word-penalty: 0
cpu-threads: 0
gemm-precision: int8shiftAlphaAll
skip-cost: true
alignment: soft
quiet: true
quiet-translation: true
max-length-break: 128
mini-batch-words: 1024
workspace: 128
max-length-factor: 2.0
`;
  const tm = new b.TranslationModel(cfg, mem(model, 256), mem(lex, 64), vocabs, null);
  const svc = new b.BlockingService({ cacheSize: 0 });
  return texts => {
    const inp = new b.VectorString(), opt = new b.VectorResponseOptions();
    for (const t of texts) { inp.push_back(t); opt.push_back({ alignment: false, html: false, qualityScores: false }); }
    const r = svc.translate(tm, inp, opt), out = texts.map((_, i) => r.get(i).getTranslatedText());
    inp.delete(); opt.delete(); r.delete(); return out;
  };
}

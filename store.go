package main

// Sauvegardes, réglages par série et bibliothèque du PC
import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var projID = regexp.MustCompile(`^[a-z0-9]{8,32}$`)
var projFile = regexp.MustCompile(`^(meta\.json|src-\d{1,4}|pg-\d{1,4}\.json)$`)
var fontID = regexp.MustCompile(`^u-[a-z0-9-]{1,40}$`)
var isImg = regexp.MustCompile(`(?i)\.(jpe?g|png|webp|gif|bmp|avif)$`)
var isArc = regexp.MustCompile(`(?i)\.(cbz|zip|cbr|rar|epub|pdf)$`)

func writeAtomic(dir, name string, r io.Reader) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
func js(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// clé de tri naturelle : "page 10" après "page 2"
var digits = regexp.MustCompile(`\d+`)

func natural(s string) string {
	return digits.ReplaceAllStringFunc(strings.ToLower(s), func(d string) string {
		d = strings.TrimLeft(d, "0")
		if len(d) < 12 {
			d = strings.Repeat("0", 12-len(d)) + d
		}
		return d
	})
}

type libItem struct {
	Serie string `json:"serie"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	Dir   bool   `json:"dir"` // dossier d'images
	Size  int64  `json:"size"`
}

func scanLib(root *os.Root) []libItem {
	out, dirs := []libItem{}, map[string]int{}
	exp, _ := filepath.Abs(outDir())
	fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if len(out) >= 5000 {
			return fs.SkipAll
		}
		if p != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			// les exports de BulleFR ne sont pas des chapitres à traduire
			if a, e := filepath.Abs(filepath.Join(root.Name(), filepath.FromSlash(p))); p != "." && e == nil && strings.EqualFold(a, exp) {
				return fs.SkipDir
			}
			if strings.Count(p, "/") > 4 {
				return fs.SkipDir
			}
			return nil
		}
		dir, name, size := path.Dir(p), d.Name(), int64(0)
		if i, e := d.Info(); e == nil {
			size = i.Size()
		}
		if isImg.MatchString(name) {
			if n, ok := dirs[dir]; ok {
				out[n].Size += size
			} else if dir != "." && !strings.EqualFold(name, "cover.jpg") {
				dirs[dir] = len(out)
				s := path.Dir(dir)
				if s == "." {
					s = ""
				}
				out = append(out, libItem{path.Base(s), path.Base(dir), dir, true, size})
				if s == "" {
					out[len(out)-1].Serie = ""
				}
			}
		} else if isArc.MatchString(name) {
			s := ""
			if dir != "." {
				s = path.Base(dir)
			}
			out = append(out, libItem{s, name, p, false, size})
		}
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return natural(out[a].Path) < natural(out[b].Path) })
	return out
}
func imagesIn(root *os.Root, dir string) []string {
	es, _ := fs.ReadDir(root.FS(), dir)
	var n []string
	for _, e := range es {
		if !e.IsDir() && isImg.MatchString(e.Name()) && !strings.HasPrefix(e.Name(), ".") {
			n = append(n, path.Join(dir, e.Name()))
		}
	}
	sort.Slice(n, func(a, b int) bool { return natural(n[a]) < natural(n[b]) })
	return n
}

func storeRoutes(mux *http.ServeMux, auth func(http.HandlerFunc) http.HandlerFunc) {
	projDir := func() string { return filepath.Join(confDir(), "projets") }
	fail := func(w http.ResponseWriter, code int, m string) { http.Error(w, m, code) }

	mux.HandleFunc("GET /api/series", auth(func(w http.ResponseWriter, r *http.Request) {
		b, e := os.ReadFile(filepath.Join(confDir(), "series.json"))
		if e != nil || !json.Valid(b) {
			b = []byte("{}")
		}
		js(w, json.RawMessage(b))
	}))
	mux.HandleFunc("PUT /api/series", auth(func(w http.ResponseWriter, r *http.Request) {
		b, e := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if e != nil || !json.Valid(b) {
			fail(w, 400, "lexique illisible")
			return
		}
		if e := writeAtomic(confDir(), "series.json", strings.NewReader(string(b))); e != nil {
			fail(w, 500, e.Error())
			return
		}
		js(w, true)
	}))

	// --- Mémoire des traductions : une ligne JSON [clé, français] par phrase
	memFile := filepath.Join(confDir(), "memoire.jsonl")
	var memMu sync.Mutex
	mux.HandleFunc("GET /api/mem", auth(func(w http.ResponseWriter, r *http.Request) {
		memMu.Lock()
		defer memMu.Unlock()
		b, _ := os.ReadFile(memFile)
		if len(b) > 12<<20 { // garde la moitié la plus récente
			b = b[len(b)/2:]
			if i := bytes.IndexByte(b, '\n'); i >= 0 {
				b = b[i+1:]
			}
			writeAtomic(confDir(), "memoire.jsonl", bytes.NewReader(b))
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(b)
	}))
	mux.HandleFunc("POST /api/mem", auth(func(w http.ResponseWriter, r *http.Request) {
		var l [][2]string
		if json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&l) != nil {
			fail(w, 400, "illisible")
			return
		}
		memMu.Lock()
		defer memMu.Unlock()
		f, e := os.OpenFile(memFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if e != nil {
			fail(w, 500, e.Error())
			return
		}
		defer f.Close()
		var o bytes.Buffer
		for _, x := range l {
			b, _ := json.Marshal(x)
			o.Write(append(b, '\n'))
		}
		if _, e = f.Write(o.Bytes()); e != nil {
			fail(w, 500, e.Error())
			return
		}
		js(w, true)
	}))
	mux.HandleFunc("DELETE /api/mem", auth(func(w http.ResponseWriter, r *http.Request) {
		memMu.Lock()
		defer memMu.Unlock()
		os.Remove(memFile)
		js(w, true)
	}))

	// --- Polices importées
	fontDir := filepath.Join(confDir(), "polices")
	mux.HandleFunc("GET /api/fonts", auth(func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]string{}
		es, _ := os.ReadDir(fontDir)
		for _, e := range es {
			if id, ok := strings.CutSuffix(e.Name(), ".txt"); ok && fontID.MatchString(id) {
				b, _ := os.ReadFile(filepath.Join(fontDir, e.Name()))
				out = append(out, map[string]string{"id": id, "label": string(b)})
			}
		}
		js(w, out)
	}))
	mux.HandleFunc("/api/fonts/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !fontID.MatchString(id) {
			fail(w, 400, "police inconnue")
			return
		}
		switch r.Method {
		case "GET":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFile(w, r, filepath.Join(fontDir, id+".bin"))
		case "PUT":
			label := []rune(r.URL.Query().Get("label"))
			e := writeAtomic(fontDir, id+".bin", http.MaxBytesReader(w, r.Body, 20<<20))
			if e == nil {
				e = writeAtomic(fontDir, id+".txt", strings.NewReader(string(label[:min(60, len(label))])))
			}
			if e != nil {
				fail(w, 500, e.Error())
				return
			}
			js(w, true)
		case "DELETE":
			os.Remove(filepath.Join(fontDir, id+".bin"))
			os.Remove(filepath.Join(fontDir, id+".txt"))
			js(w, true)
		default:
			fail(w, 405, "non")
		}
	}))

	mux.HandleFunc("GET /api/proj", auth(func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]any{}
		es, _ := os.ReadDir(projDir())
		for _, d := range es {
			var m map[string]any
			b, e := os.ReadFile(filepath.Join(projDir(), d.Name(), "meta.json"))
			if e == nil && projID.MatchString(d.Name()) && json.Unmarshal(b, &m) == nil && m != nil {
				m["id"] = d.Name()
				out = append(out, m)
			}
		}
		js(w, out)
	}))
	mux.HandleFunc("/api/proj/{id}/{file}", auth(func(w http.ResponseWriter, r *http.Request) {
		id, f := r.PathValue("id"), r.PathValue("file")
		if !projID.MatchString(id) || !projFile.MatchString(f) {
			fail(w, 400, "sauvegarde inconnue")
			return
		}
		d := filepath.Join(projDir(), id)
		switch r.Method {
		case "GET":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFile(w, r, filepath.Join(d, f))
		case "PUT":
			if e := writeAtomic(d, f, r.Body); e != nil {
				fail(w, 500, e.Error())
				return
			}
			js(w, true)
		default:
			fail(w, 405, "non")
		}
	}))
	mux.HandleFunc("DELETE /api/proj/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		if !projID.MatchString(r.PathValue("id")) {
			fail(w, 400, "sauvegarde inconnue")
			return
		}
		if e := os.RemoveAll(filepath.Join(projDir(), r.PathValue("id"))); e != nil {
			fail(w, 500, e.Error())
			return
		}
		js(w, true)
	}))

	// --- Bibliothèque : lecture seule, jamais hors du dossier choisi
	lib := func(w http.ResponseWriter) *os.Root {
		p := loadConf().Lib
		if p == "" {
			fail(w, 404, "Aucun dossier choisi.")
			return nil
		}
		root, e := os.OpenRoot(p)
		if e != nil {
			fail(w, 404, "Dossier introuvable : "+p)
			return nil
		}
		return root
	}
	mux.HandleFunc("GET /api/lib", auth(func(w http.ResponseWriter, r *http.Request) {
		root := lib(w)
		if root == nil {
			return
		}
		defer root.Close()
		done := []string{}
		filepath.WalkDir(outDir(), func(p string, d fs.DirEntry, e error) error {
			if e == nil && strings.EqualFold(filepath.Ext(p), ".cbz") {
				if rel, e := filepath.Rel(outDir(), p); e == nil {
					done = append(done, filepath.ToSlash(rel))
				}
			}
			return nil
		})
		own := false // bibliothèque placée dans le dossier des exports
		if a, e := filepath.Abs(root.Name()); e == nil {
			if b, e := filepath.Abs(outDir()); e == nil {
				rel, e := filepath.Rel(strings.ToLower(b), strings.ToLower(a))
				own = e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
			}
		}
		js(w, map[string]any{"items": scanLib(root), "exported": done, "own": own})
	}))
	// Dossier surveillé : chapitres déjà vus, donc à ne pas traduire tout seuls
	mux.HandleFunc("GET /api/seen", auth(func(w http.ResponseWriter, r *http.Request) {
		b, e := os.ReadFile(filepath.Join(confDir(), "suivi.json"))
		if e != nil || !json.Valid(b) {
			b = []byte("null")
		}
		js(w, json.RawMessage(b))
	}))
	mux.HandleFunc("PUT /api/seen", auth(func(w http.ResponseWriter, r *http.Request) {
		b, e := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if e != nil || !json.Valid(b) {
			fail(w, 400, "suivi illisible")
			return
		}
		if e := writeAtomic(confDir(), "suivi.json", bytes.NewReader(b)); e != nil {
			fail(w, 500, e.Error())
			return
		}
		js(w, true)
	}))
	mux.HandleFunc("GET /api/lib/file", auth(func(w http.ResponseWriter, r *http.Request) {
		root := lib(w)
		if root == nil {
			return
		}
		defer root.Close()
		p := r.URL.Query().Get("path")
		w.Header().Set("Content-Type", "application/octet-stream")
		st, e := root.Stat(p)
		if e != nil {
			fail(w, 404, "Fichier introuvable.")
			return
		}
		if st.IsDir() {
			z := zip.NewWriter(w)
			for i, n := range imagesIn(root, p) {
				f, e := root.Open(n)
				if e != nil {
					continue
				}
				o, _ := z.CreateHeader(&zip.FileHeader{Name: pad(i) + path.Ext(n), Method: zip.Store})
				io.Copy(o, f)
				f.Close()
			}
			z.Close()
			return
		}
		if !isArc.MatchString(p) {
			fail(w, 400, "Format non pris en charge.")
			return
		}
		f, e := root.Open(p)
		if e != nil {
			fail(w, 404, "Fichier illisible.")
			return
		}
		defer f.Close()
		io.Copy(w, f)
	}))
	mux.HandleFunc("GET /api/lib/cover", auth(func(w http.ResponseWriter, r *http.Request) {
		root := lib(w)
		if root == nil {
			return
		}
		defer root.Close()
		p := r.URL.Query().Get("path")
		st, e := root.Stat(p)
		if e != nil {
			fail(w, 404, "")
			return
		}
		if st.IsDir() {
			if n := imagesIn(root, p); len(n) > 0 {
				if f, e := root.Open(n[0]); e == nil {
					defer f.Close()
					io.Copy(w, f)
					return
				}
			}
			fail(w, 404, "")
			return
		}
		f, e := root.Open(p)
		if e != nil {
			fail(w, 404, "")
			return
		}
		defer f.Close()
		z, e := zip.NewReader(f, st.Size())
		if e != nil {
			fail(w, 404, "")
			return
		}
		var best *zip.File
		for _, x := range z.File {
			if isImg.MatchString(x.Name) && !strings.Contains(x.Name, "__MACOSX") && (best == nil || natural(x.Name) < natural(best.Name)) {
				best = x
			}
		}
		if best == nil {
			fail(w, 404, "")
			return
		}
		if o, e := best.Open(); e == nil {
			defer o.Close()
			io.Copy(w, io.LimitReader(o, 40<<20))
		}
	}))
	mux.HandleFunc("POST /api/lib/pick", auth(func(w http.ResponseWriter, r *http.Request) { js(w, pickFolder()) }))
}
func pad(i int) string {
	s := "0000" + strconv.Itoa(i+1)
	return s[len(s)-5:]
}

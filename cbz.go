package main

// Convertisseur : l'archive s'écrit page par page sur le disque, sans tout garder en mémoire
import (
	"archive/zip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type cbzJob struct {
	f    *os.File
	z    *zip.Writer
	dst  string
	used map[string]bool
}

var cbzMu sync.Mutex
var cbzNow *cbzJob // une conversion à la fois

func (j *cbzJob) drop() {
	j.f.Close()
	os.Remove(j.f.Name())
}
func cbzRoutes(mux *http.ServeMux, auth func(http.HandlerFunc) http.HandlerFunc) {
	path := func(r *http.Request) (string, string, bool) {
		s, n := r.URL.Query().Get("serie"), r.URL.Query().Get("name")
		return filepath.Join(outDir(), s), n + ".cbz", safe(s) && safe(n+".cbz")
	}
	mux.HandleFunc("GET /api/cbz", auth(func(w http.ResponseWriter, r *http.Request) {
		d, n, ok := path(r)
		if ok = ok && safe(filepath.Base(d)) && safe(r.URL.Query().Get("name")); ok {
			n = r.URL.Query().Get("name")
			_, e := os.Stat(filepath.Join(d, n))
			ok = e == nil
		}
		js(w, ok)
	}))
	mux.HandleFunc("POST /api/cbz", auth(func(w http.ResponseWriter, r *http.Request) {
		d, n, ok := path(r)
		if !ok {
			http.Error(w, "nom de fichier refusé", 400)
			return
		}
		cbzMu.Lock()
		defer cbzMu.Unlock()
		if cbzNow != nil {
			cbzNow.drop()
			cbzNow = nil
		}
		e := os.MkdirAll(d, 0o755)
		var f *os.File
		if e == nil {
			f, e = os.Create(filepath.Join(d, n+".tmp"))
		}
		if e != nil {
			http.Error(w, e.Error(), 500)
			return
		}
		cbzNow = &cbzJob{f: f, z: zip.NewWriter(f), dst: filepath.Join(d, n), used: map[string]bool{}}
		js(w, true)
	}))
	mux.HandleFunc("PUT /api/cbz", auth(func(w http.ResponseWriter, r *http.Request) {
		n := r.URL.Query().Get("page")
		cbzMu.Lock()
		defer cbzMu.Unlock()
		if cbzNow == nil || !safe(n) || strings.ContainsAny(n, `/\`) || cbzNow.used[n] {
			http.Error(w, "page refusée", 400)
			return
		}
		cbzNow.used[n] = true
		o, e := cbzNow.z.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store, Modified: time.Now()})
		if e == nil {
			_, e = io.Copy(o, r.Body)
		}
		if e != nil {
			cbzNow.drop()
			cbzNow = nil
			http.Error(w, e.Error(), 500)
			return
		}
		js(w, true)
	}))
	// fin : le fichier n'apparaît sous son vrai nom qu'une fois complet
	mux.HandleFunc("DELETE /api/cbz", auth(func(w http.ResponseWriter, r *http.Request) {
		cbzMu.Lock()
		defer cbzMu.Unlock()
		j := cbzNow
		cbzNow = nil
		if j == nil {
			js(w, false)
			return
		}
		if r.URL.Query().Get("ok") != "1" || len(j.used) == 0 {
			j.drop()
			js(w, false)
			return
		}
		e := j.z.Close()
		if x := j.f.Close(); e == nil {
			e = x
		}
		if e == nil {
			e = os.Rename(j.f.Name(), j.dst)
		}
		if e != nil {
			os.Remove(j.f.Name())
			http.Error(w, e.Error(), 500)
			return
		}
		js(w, j.dst)
	}))
}

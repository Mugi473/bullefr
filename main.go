// BulleFR : petit serveur local + fenêtre Edge/Chrome. Rien ne sort du PC.
package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed dist
var dist embed.FS
var alive atomic.Int32
var lastSeen atomic.Int64
var types = map[string]string{".html": "text/html; charset=utf-8", ".css": "text/css", ".mjs": "text/javascript", ".js": "text/javascript", ".wasm": "application/wasm", ".json": "application/json", ".woff2": "font/woff2", ".png": "image/png", ".txt": "text/plain; charset=utf-8"}

// Renseignés sur iPhone, iPad et Android (ou pour tester cette version sur PC)
var mobile = os.Getenv("BULLEFR_MOBILE") != ""
var dataDir, docsDir = os.Getenv("BULLEFR_DATA"), os.Getenv("BULLEFR_DOCS")

func outDir() string {
	if docsDir != "" {
		return filepath.Join(docsDir, "Traduits")
	}
	h, _ := os.UserHomeDir()
	for _, d := range []string{filepath.Join(os.Getenv("OneDrive"), "Documents"), filepath.Join(h, "Documents")} {
		if st, e := os.Stat(d); e == nil && st.IsDir() && filepath.IsAbs(d) {
			return filepath.Join(d, "BulleFR")
		}
	}
	return filepath.Join(h, "BulleFR")
}
func safe(s string) bool {
	return s != "" && len(s) < 400 && !strings.ContainsAny(s, "<>:\"/\\|?*\x00") && strings.Trim(s, ". ") != ""
}

// handler : tout le serveur, commun au PC et aux appareils mobiles
func handler(token, host string) http.Handler {
	mux := http.NewServeMux()
	auth := func(f http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Token") != token && r.URL.Query().Get("t") != token {
				http.Error(w, "refusé", 403)
				return
			}
			f(w, r)
		}
	}
	mux.HandleFunc("/api/alive", auth(func(w http.ResponseWriter, r *http.Request) {
		alive.Add(1)
		defer func() { alive.Add(-1); lastSeen.Store(time.Now().Unix()) }()
		w.Header().Set("Content-Type", "text/event-stream")
		for {
			fmt.Fprint(w, ": ok\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}))
	mux.HandleFunc("PUT /api/save", auth(func(w http.ResponseWriter, r *http.Request) {
		s, n := r.URL.Query().Get("serie"), r.URL.Query().Get("name")
		if !safe(s) || !safe(n) {
			http.Error(w, "nom de fichier refusé", 400)
			return
		}
		d := filepath.Join(outDir(), s)
		tmp := filepath.Join(d, n+".tmp")
		err := os.MkdirAll(d, 0o755)
		if err == nil {
			var f *os.File
			if f, err = os.Create(tmp); err == nil {
				_, err = io.Copy(f, r.Body)
				if e := f.Close(); err == nil {
					err = e
				}
				if err == nil {
					err = os.Rename(tmp, filepath.Join(d, n))
				}
				if err != nil {
					os.Remove(tmp)
				}
			}
		}
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		io.WriteString(w, filepath.Join(d, n))
	}))
	mux.HandleFunc("GET /api/cdp", auth(func(w http.ResponseWriter, r *http.Request) {
		if u := cdpURL(); u != "" {
			js(w, u)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(502)
		io.WriteString(w, `{"kind":"autre","msg":"ferme toutes les fenêtres de BulleFR, y compris les sites ouverts, puis relance l'app"}`)
	}))
	mux.HandleFunc("POST /api/engine", auth(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 16384))
		if e := startEngine("http://" + host + "/?t=" + token + "&engine=" + url.QueryEscape(string(b))); e != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(502)
			json.NewEncoder(w).Encode(map[string]string{"kind": "autre", "msg": e.Error()})
			return
		}
		js(w, true)
	}))
	mux.HandleFunc("DELETE /api/engine", auth(func(w http.ResponseWriter, r *http.Request) {
		engMu.Lock()
		if engConn != nil {
			engConn.Close()
			engConn = nil
		}
		engMu.Unlock()
		js(w, true)
	}))
	mux.HandleFunc("POST /api/open", auth(func(w http.ResponseWriter, r *http.Request) {
		if runtime.GOOS == "windows" {
			exec.Command("explorer.exe", outDir()).Start()
		}
	}))
	onlineRoutes(mux, auth)
	aideRoutes(mux, auth)
	storeRoutes(mux, auth)
	sourceRoutes(mux, auth)
	phoneRoutes(mux, auth)
	localRoutes(mux, auth)
	linkRoutes(mux, auth)
	cbzRoutes(mux, auth)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		data, e := dist.ReadFile("dist/" + p + ".gz")
		if e != nil {
			http.NotFound(w, r)
			return
		}
		t := types[path.Ext(p)]
		if t == "" {
			t = "application/octet-stream"
		}
		h := w.Header()
		h.Set("Content-Type", t)
		h.Set("Content-Encoding", "gzip")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		w.Write(data)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host { // protège contre les sites web qui viseraient ce serveur
			http.Error(w, "refusé", 403)
			return
		}
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Embedder-Policy", "require-corp")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		mux.ServeHTTP(w, r)
	})
}

// browser : Chrome d'abord, Edge si Chrome n'est pas installé
func browser() (exe string, chrome bool) {
	for _, x := range []string{`Google\Chrome\Application\chrome.exe`, `Microsoft\Edge\Application\msedge.exe`} {
		for _, e := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)", "LOCALAPPDATA"} {
			if d := os.Getenv(e); d != "" {
				p := filepath.Join(d, x)
				if _, err := os.Stat(p); err == nil {
					return p, strings.HasSuffix(p, "chrome.exe")
				}
			}
		}
	}
	return "", false
}

// chaque navigateur a son propre profil : ils ne peuvent pas partager le même
func profile() string {
	if _, c := browser(); c {
		return filepath.Join(confDir(), "chrome")
	}
	return filepath.Join(confDir(), "fenetre")
}
func open(url string) {
	o := url[:strings.Index(url[8:], "/")+8]
	os.Remove(filepath.Join(profile(), "DevToolsActivePort"))
	args := []string{"--app=" + url, "--user-data-dir=" + profile(), "--no-first-run", "--no-default-browser-check", "--window-size=1400,900",
		// pilotage local de la fenêtre de lecture, réservé à la page de BulleFR
		"--remote-debugging-port=0", "--remote-allow-origins=" + o,
		"--disable-features=Translate,msEdgeTranslate", "--disable-background-timer-throttling", "--disable-renderer-backgrounding", "--disable-backgrounding-occluded-windows"}
	if runtime.GOOS != "windows" {
		fmt.Println(url)
		if x := os.Getenv("BULLEFR_TEST_BROWSER"); x != "" {
			exec.Command(x, append(args, "--no-sandbox")...).Start()
		}
		return
	}
	if exe, _ := browser(); exe != "" && exec.Command(exe, args...).Start() == nil {
		return
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// adresse de pilotage écrite par Edge/Chrome dans le profil de BulleFR
func cdpURL() string {
	b, e := os.ReadFile(filepath.Join(profile(), "DevToolsActivePort"))
	l := strings.Fields(string(b))
	if e != nil || len(l) != 2 {
		return ""
	}
	return "ws://127.0.0.1:" + l[0] + l[1]
}

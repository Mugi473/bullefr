package main

// Envoi vers l'iPhone : petit serveur Wi-Fi, en lecture seule, limité aux chapitres exportés.
// Il n'existe que pendant le partage, et son adresse contient un secret tiré au hasard.
import (
	"archive/zip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type phoneChap struct {
	Name, File string
	Size       string
	Sent       bool
}
type phoneSerie struct {
	Name  string
	Chaps []phoneChap
	Fresh int
	last  time.Time
}

var phone struct {
	sync.Mutex
	srv  *http.Server
	port int
	key  string
}
var sentMu sync.Mutex

func sentFile() string { return filepath.Join(confDir(), "envoyes.json") }
func sentList() map[string]int64 {
	m := map[string]int64{}
	b, _ := os.ReadFile(sentFile())
	json.Unmarshal(b, &m)
	if m == nil {
		m = map[string]int64{}
	}
	return m
}
func markSent(l map[string]int64) {
	sentMu.Lock()
	defer sentMu.Unlock()
	m := sentList()
	for k, v := range l {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	writeAtomic(confDir(), "envoyes.json", strings.NewReader(string(b)))
}
func mo(n int64) string {
	return strings.Replace(strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64), ".", ",", 1) + " Mo"
}
func phoneSeries(root *os.Root) []phoneSerie {
	var out []phoneSerie
	sentMu.Lock()
	sent := sentList()
	sentMu.Unlock()
	ds, _ := fs.ReadDir(root.FS(), ".")
	for _, d := range ds {
		if !d.IsDir() {
			continue
		}
		s := phoneSerie{Name: d.Name()}
		fsx, _ := fs.ReadDir(root.FS(), d.Name())
		for _, f := range fsx {
			i, e := f.Info()
			if e != nil || !i.Mode().IsRegular() || !strings.EqualFold(path.Ext(f.Name()), ".cbz") {
				continue
			}
			if i.ModTime().After(s.last) {
				s.last = i.ModTime()
			}
			ok := sent[d.Name()+"/"+f.Name()] == i.ModTime().UnixMilli()
			if !ok {
				s.Fresh++
			}
			s.Chaps = append(s.Chaps, phoneChap{strings.TrimSuffix(f.Name(), path.Ext(f.Name())), f.Name(), mo(i.Size()), ok})
		}
		if len(s.Chaps) == 0 {
			continue
		}
		sort.SliceStable(s.Chaps, func(a, b int) bool { return natural(s.Chaps[a].File) < natural(s.Chaps[b].File) })
		out = append(out, s)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].last.After(out[b].last) })
	return out
}

var phonePage = template.Must(template.New("p").Parse(`<!doctype html><html lang="fr"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>BulleFR</title><style>
:root{color-scheme:dark}body{margin:0;padding:20px 16px 60px;background:#202124;color:#f1efe9;font:17px/1.45 -apple-system,system-ui,sans-serif}h1{font-size:26px;margin:0 0 4px}h1 b{color:#e5533d}p{margin:6px 0;color:#b9b7b1}
details{background:#2a2b2f;border-radius:12px;padding:4px 14px;margin:14px 0}summary{padding:12px 0;font-weight:600;overflow-wrap:anywhere}summary small{display:block;font-weight:400;color:#b9b7b1}
a{display:flex;justify-content:space-between;gap:12px;align-items:center;min-height:48px;color:#f1efe9;text-decoration:none;border-top:1px solid #3d3f45;overflow-wrap:anywhere}a small{color:#b9b7b1;flex:none}a.all{background:#c9412c;border:0;border-radius:10px;padding:0 14px;margin:8px 0 12px;font-weight:600}a.all small{color:#fff}.ok small{color:#7fd0a0}ol{padding-left:22px;color:#d8d6d0}li{margin:8px 0}code{color:#ffd166}</style></head><body>
<h1>Bulle<b>FR</b></h1><p>Tes chapitres traduits. Garde BulleFR ouvert sur le PC pendant le téléchargement.</p>
<details><summary>Comment les ajouter à Tachimanga</summary><ol>
<li><b>Nouvelle série :</b> touche « Toute la série ». Dans l'app Fichiers, ouvre Téléchargements et touche le .zip : un dossier apparaît. Déplace ce dossier dans <code>Sur mon iPhone › Tachimanga › local</code>.</li>
<li><b>Série déjà présente :</b> touche seulement le nouveau chapitre, puis déplace le fichier .cbz dans le dossier de cette série.</li>
<li>Dans Tachimanga, ouvre la source « Local source » et actualise la liste.</li></ol></details>
{{range $s := .}}<details {{if $s.Fresh}}open{{end}}><summary>{{$s.Name}}<small>{{len $s.Chaps}} chapitre(s){{if $s.Fresh}}, {{$s.Fresh}} pas encore envoyé(s){{end}}</small></summary>
<a class="all" href="zip?s={{$s.Name}}" download><span>Toute la série</span><small>.zip</small></a>
{{range $s.Chaps}}<a {{if .Sent}}class="ok"{{end}} href="cbz?s={{$s.Name}}&f={{.File}}" download><span>{{.Name}}</span><small>{{if .Sent}}déjà envoyé · {{end}}{{.Size}}</small></a>{{end}}</details>
{{else}}<p>Aucun chapitre exporté pour l'instant. Sur le PC, traduis un chapitre puis clique sur « Exporter ».</p>{{end}}</body></html>`))

func attach(w http.ResponseWriter, name, typ string) {
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+strings.ReplaceAll(url.QueryEscape(name), "+", "%20"))
}
func phoneHandler(key string) http.Handler {
	mux := http.NewServeMux()
	with := func(f func(http.ResponseWriter, *http.Request, *os.Root)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Cache-Control", "no-store")
			os.MkdirAll(outDir(), 0o755)
			root, e := os.OpenRoot(outDir())
			if e != nil {
				http.Error(w, "Dossier d'export introuvable.", 404)
				return
			}
			defer root.Close()
			f(w, r, root)
		}
	}
	base := "GET /" + key + "/"
	mux.HandleFunc(base+"{$}", with(func(w http.ResponseWriter, r *http.Request, root *os.Root) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		phonePage.Execute(w, phoneSeries(root))
	}))
	mux.HandleFunc(base+"cbz", with(func(w http.ResponseWriter, r *http.Request, root *os.Root) {
		s, n := r.URL.Query().Get("s"), r.URL.Query().Get("f")
		if !safe(s) || !safe(n) || !strings.EqualFold(path.Ext(n), ".cbz") {
			http.Error(w, "fichier inconnu", 400)
			return
		}
		f, e := root.Open(s + "/" + n)
		if e != nil {
			http.Error(w, "fichier introuvable", 404)
			return
		}
		defer f.Close()
		i, e := f.Stat()
		if e != nil {
			http.Error(w, "fichier illisible", 500)
			return
		}
		attach(w, n, "application/octet-stream")
		c := &counter{ResponseWriter: w}
		http.ServeContent(c, r, "", i.ModTime(), f)
		if r.Method == "GET" && r.Context().Err() == nil && c.n > 0 && (c.n == i.Size() || strings.HasSuffix(c.Header().Get("Content-Range"), "-"+strconv.FormatInt(i.Size()-1, 10)+"/"+strconv.FormatInt(i.Size(), 10)) && c.want(c.n)) {
			markSent(map[string]int64{s + "/" + n: i.ModTime().UnixMilli()})
		}
	}))
	mux.HandleFunc(base+"zip", with(func(w http.ResponseWriter, r *http.Request, root *os.Root) {
		s := r.URL.Query().Get("s")
		es, e := fs.ReadDir(root.FS(), s)
		if !safe(s) || e != nil {
			http.Error(w, "série introuvable", 404)
			return
		}
		attach(w, s+".zip", "application/zip")
		if r.Method == "HEAD" {
			return
		}
		z, ok, l := zip.NewWriter(w), true, map[string]int64{}
		for _, x := range es {
			ext := strings.ToLower(path.Ext(x.Name()))
			i, e := x.Info()
			if e != nil || !i.Mode().IsRegular() || (ext != ".cbz" && x.Name() != "cover.jpg" && x.Name() != "details.json") {
				continue
			}
			f, e := root.Open(s + "/" + x.Name())
			if e != nil {
				ok = false
				break
			}
			o, _ := z.CreateHeader(&zip.FileHeader{Name: s + "/" + x.Name(), Method: zip.Store, Modified: i.ModTime()})
			_, e = io.Copy(o, f)
			f.Close()
			if e != nil {
				ok = false
				break
			}
			if ext == ".cbz" {
				l[s+"/"+x.Name()] = i.ModTime().UnixMilli()
			}
		}
		if !ok {
			panic(http.ErrAbortHandler) // coupe net : l'iPhone signale un échec au lieu d'un zip tronqué
		}
		if z.Close() == nil && r.Context().Err() == nil {
			markSent(l)
		}
	}))
	return mux
}

type counter struct {
	http.ResponseWriter
	n int64
}

func (c *counter) Write(b []byte) (int, error) {
	n, e := c.ResponseWriter.Write(b)
	c.n += int64(n)
	return n, e
}
func (c *counter) want(n int64) bool {
	return c.Header().Get("Content-Length") == strconv.FormatInt(n, 10)
}

// adresses IPv4 du PC sur le réseau local, la plus probable d'abord
func lanIPs() []string {
	best := ""
	if c, e := net.Dial("udp4", "192.0.2.1:9"); e == nil { // n'envoie rien : demande seulement la route
		best = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	var l []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			n, ok := a.(*net.IPNet)
			if ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				l = append(l, n.IP.String())
			}
		}
	}
	if len(l) == 0 && best != "" && best != "0.0.0.0" { // réseau local à adresses inhabituelles
		l = append(l, best)
	}
	if len(l) == 0 { // secours : adresse associée au nom du PC
		h, _ := os.Hostname()
		as, _ := net.LookupIP(h)
		for _, a := range as {
			if a.To4() != nil && !a.IsLoopback() && !a.IsLinkLocalUnicast() {
				l = append(l, a.String())
			}
		}
	}
	sort.SliceStable(l, func(a, b int) bool {
		if (l[a] == best) != (l[b] == best) {
			return l[a] == best
		}
		return strings.HasPrefix(l[a], "192.168.") && !strings.HasPrefix(l[b], "192.168.")
	})
	return l
}
func phoneStop() {
	phone.Lock()
	defer phone.Unlock()
	if phone.srv != nil {
		phone.srv.Close()
		phone.srv = nil
	}
}
func phoneRoutes(mux *http.ServeMux, auth func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/phone", auth(func(w http.ResponseWriter, r *http.Request) {
		phone.Lock()
		defer phone.Unlock()
		ips := lanIPs()
		if len(ips) == 0 {
			http.Error(w, `{"kind":"reseau","msg":"Ce PC n'est relié à aucun réseau local. Connecte-le au même Wi-Fi que l'iPhone."}`, 502)
			return
		}
		if phone.srv == nil {
			l, e := net.Listen("tcp4", ":8317") // port fixe : Windows ne redemande pas l'autorisation à chaque fois
			if e != nil {
				l, e = net.Listen("tcp4", ":0")
			}
			if e != nil {
				http.Error(w, `{"kind":"reseau","msg":"Windows refuse d'ouvrir le partage."}`, 502)
				return
			}
			b := make([]byte, 8)
			rand.Read(b)
			phone.key, phone.port = hex.EncodeToString(b), l.Addr().(*net.TCPAddr).Port
			phone.srv = &http.Server{Handler: phoneHandler(phone.key), ReadHeaderTimeout: 10 * time.Second}
			go phone.srv.Serve(l)
		}
		urls := []string{}
		for _, ip := range ips {
			urls = append(urls, "http://"+ip+":"+strconv.Itoa(phone.port)+"/"+phone.key+"/")
		}
		js(w, urls)
	}))
	mux.HandleFunc("DELETE /api/phone", auth(func(w http.ResponseWriter, r *http.Request) { phoneStop(); js(w, true) }))
}

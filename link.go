package main

// Liaison entre le PC (qui fait tourner Gemma) et les appareils mobiles.
// Tout est chiffré (AES-256-GCM) avec une clé propre à chaque appareil, transmise seulement par le QR code.
import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const linkPort = 8318

type linkReq struct {
	Op   string   `json:"op"` // bonjour, traduire, aide
	A    *aideReq `json:"a,omitempty"`
	TS   int64    `json:"ts"`
	Name string   `json:"name,omitempty"`
	Q    *trReq   `json:"q,omitempty"`
}
type linkRes struct {
	A      *aideRes `json:"a,omitempty"`
	Name   string   `json:"name"`
	Up     bool     `json:"up"`
	Models []string `json:"models"`
	T      *trRes   `json:"t,omitempty"`
	Kind   string   `json:"kind,omitempty"`
	Msg    string   `json:"msg,omitempty"`
}

func seal(key, plain []byte, aad string) []byte {
	b, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(b)
	n := make([]byte, 12)
	rand.Read(n)
	return g.Seal(n, n, plain, []byte(aad))
}
func unseal(key, box []byte, aad string) ([]byte, error) {
	if len(key) != 32 || len(box) < 28 {
		return nil, errors.New("illisible")
	}
	b, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(b)
	return g.Open(nil, box[:12], box[12:], []byte(aad))
}
func pcName() string {
	if h, e := os.Hostname(); e == nil && h != "" {
		return h
	}
	return "PC"
}

// ---------- Côté PC ----------
type device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Key  []byte `json:"key"`
}

var links struct {
	sync.Mutex
	list   []device
	wait   *device // code affiché, pas encore utilisé
	until  time.Time
	srv    *http.Server
	seen   map[string]time.Time // demandes déjà reçues, contre la répétition
	loaded bool
}
var linkBusy = make(chan struct{}, 1) // une traduction à la fois sur la carte graphique

func linkFile() string { return filepath.Join(confDir(), "appareils.bin") }
func linkLoad() {
	if links.loaded {
		return
	}
	links.loaded, links.seen = true, map[string]time.Time{}
	if b, e := os.ReadFile(linkFile()); e == nil {
		if b, e = unprotect(b); e == nil {
			json.Unmarshal(b, &links.list)
		}
	}
}
func linkSave() error {
	b, _ := json.Marshal(links.list)
	b, e := protect(b)
	if e != nil {
		return e
	}
	return writeAtomic(confDir(), "appareils.bin", bytes.NewReader(b))
}
func linkListen() error {
	if links.srv != nil {
		return nil
	}
	l, e := net.Listen("tcp4", ":"+strconv.Itoa(linkPort))
	if e != nil {
		return e
	}
	links.srv = &http.Server{Handler: http.HandlerFunc(linkServe), ReadHeaderTimeout: 10 * time.Second}
	go links.srv.Serve(l)
	return nil
}

// linkStart : au lancement, seulement si un appareil est relié
func linkStart() {
	links.Lock()
	defer links.Unlock()
	linkLoad()
	if len(links.list) > 0 {
		linkListen()
	}
}
func linkServe(w http.ResponseWriter, r *http.Request) {
	no := func() { http.Error(w, "", 403) }
	if r.Method != "POST" || r.URL.Path != "/bullefr" {
		no()
		return
	}
	box, e := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if e != nil {
		no()
		return
	}
	id := r.Header.Get("X-Appareil")
	links.Lock()
	var d *device
	fresh := false
	for i := range links.list {
		if links.list[i].ID == id {
			c := links.list[i]
			d = &c
		}
	}
	if d == nil && links.wait != nil && links.wait.ID == id && time.Now().Before(links.until) {
		c := *links.wait
		d, fresh = &c, true
	}
	links.Unlock()
	if d == nil {
		no()
		return
	}
	plain, e := unseal(d.Key, box, "demande")
	var q linkReq
	if e != nil || json.Unmarshal(plain, &q) != nil {
		no()
		return
	}
	nonce := hex.EncodeToString(box[:12])
	reply := func(o linkRes) {
		o.Name = pcName()
		b, _ := json.Marshal(o)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(seal(d.Key, b, "reponse"+nonce))
	}
	if a := time.Since(time.Unix(q.TS, 0)); a > 10*time.Minute || a < -10*time.Minute {
		reply(linkRes{Kind: "local", Msg: "L'heure de l'appareil et celle du PC sont trop différentes. Règle-les sur automatique."})
		return
	}
	links.Lock()
	for k, t := range links.seen {
		if time.Since(t) > 25*time.Minute {
			delete(links.seen, k)
		}
	}
	_, again := links.seen[nonce]
	links.seen[nonce] = time.Now()
	if !again && fresh && q.Op == "bonjour" && links.wait != nil && links.wait.ID == id {
		d.Name = strings.TrimSpace(q.Name)
		if r := []rune(d.Name); len(r) == 0 || len(r) > 40 {
			d.Name = "Appareil"
		}
		links.list = append(links.list, *d)
		links.wait = nil
		e = linkSave()
		fresh = false
	}
	links.Unlock()
	if again || fresh || e != nil {
		no()
		return
	}
	switch q.Op {
	case "bonjour":
		up := localUp(r.Context())
		if !up && startOllama() {
			up = localWait(r.Context(), 20*time.Second)
		}
		reply(linkRes{Up: up, Models: localModels(r.Context(), up)})
	case "traduire":
		if q.Q == nil || len(q.Q.Bubbles) == 0 || models()[q.Q.Model].Provider != "local" {
			reply(linkRes{Kind: "local", Msg: "Ce modèle n'est pas disponible sur le PC."})
			return
		}
		select {
		case linkBusy <- struct{}{}:
			defer func() { <-linkBusy }()
		case <-r.Context().Done():
			return
		}
		t, e := translate(r.Context(), "", *q.Q)
		if e != nil {
			reply(linkRes{Kind: e.Kind, Msg: "Sur le PC : " + e.Msg})
			return
		}
		reply(linkRes{T: t})
	case "aide":
		if q.A == nil || models()[q.A.Model].Provider != "local" {
			reply(linkRes{Kind: "local", Msg: "Ce modèle n'est pas disponible sur le PC."})
			return
		}
		select {
		case linkBusy <- struct{}{}:
			defer func() { <-linkBusy }()
		case <-r.Context().Done():
			return
		}
		a, e := aide(r.Context(), "", *q.A)
		if e != nil {
			reply(linkRes{Kind: e.Kind, Msg: "Sur le PC : " + e.Msg})
			return
		}
		reply(linkRes{A: a})
	default:
		no()
	}
}

// ---------- Côté mobile ----------
type pcLink struct {
	ID     string   `json:"id"`
	Key    []byte   `json:"key"`
	Hosts  []string `json:"hosts"`
	Port   int      `json:"port"`
	Name   string   `json:"name"`
	Models []string `json:"models"`
}

var pcMu sync.Mutex

func pcFile() string { return filepath.Join(confDir(), "pc.bin") }
func loadPC() *pcLink {
	b, e := os.ReadFile(pcFile())
	if e != nil {
		return nil
	}
	var p pcLink
	if b, e = unprotect(b); e != nil || json.Unmarshal(b, &p) != nil || len(p.Key) != 32 {
		return nil
	}
	return &p
}
func savePC(p *pcLink) error {
	b, _ := json.Marshal(p)
	b, e := protect(b)
	if e != nil {
		return e
	}
	return writeAtomic(confDir(), "pc.bin", bytes.NewReader(b))
}

var hostOK = regexp.MustCompile(`^[A-Za-z0-9.-]{1,120}$`)

func parseLink(s string) (*pcLink, error) {
	bad := errors.New("Ce code n'est pas un code de liaison BulleFR.")
	u, e := url.Parse(strings.TrimSpace(s))
	if e != nil || u.Scheme != "bullefr" || u.Host != "lier" {
		return nil, bad
	}
	q := u.Query()
	p := &pcLink{ID: q.Get("i"), Name: q.Get("n")}
	p.Key, _ = base64.RawURLEncoding.DecodeString(q.Get("k"))
	p.Port, _ = strconv.Atoi(q.Get("p"))
	for _, h := range strings.Split(q.Get("h"), ",") {
		if hostOK.MatchString(h) && len(p.Hosts) < 8 {
			p.Hosts = append(p.Hosts, h)
		}
	}
	if len(p.Key) != 32 || len(p.ID) != 16 || len(p.Hosts) == 0 || p.Port < 1 || p.Port > 65535 {
		return nil, bad
	}
	return p, nil
}

var pcClient = &http.Client{Timeout: 20 * time.Minute, Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var errPC = errors.New("Ton PC ne répond pas. Vérifie qu'il est allumé, que BulleFR y est ouvert et que vous êtes sur le même Wi-Fi.")

func (p *pcLink) ask(ctx context.Context, host string, q linkReq) (*linkRes, error) {
	q.TS = time.Now().Unix()
	b, _ := json.Marshal(q)
	box := seal(p.Key, b, "demande")
	r, e := http.NewRequestWithContext(ctx, "POST", "http://"+net.JoinHostPort(host, strconv.Itoa(p.Port))+"/bullefr", bytes.NewReader(box))
	if e != nil {
		return nil, e
	}
	r.Header.Set("X-Appareil", p.ID)
	res, e := pcClient.Do(r)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	b, e = io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if e != nil {
		return nil, e
	}
	if res.StatusCode != 200 {
		return nil, errors.New("refusé")
	}
	if b, e = unseal(p.Key, b, "reponse"+hex.EncodeToString(box[:12])); e != nil {
		return nil, e
	}
	var o linkRes
	return &o, json.Unmarshal(b, &o)
}

// find rend une adresse où le PC répond : adresses connues d'abord, puis tout le réseau local
func (p *pcLink) find(ctx context.Context, name string) (string, *linkRes, error) {
	try := func(hosts []string, wait time.Duration, width int) (string, *linkRes) {
		c, stop := context.WithCancel(ctx)
		defer stop()
		type hit struct {
			h string
			r *linkRes
		}
		out, gate := make(chan hit, len(hosts)), make(chan struct{}, width)
		for _, h := range hosts {
			go func() {
				gate <- struct{}{}
				defer func() { <-gate }()
				d := net.Dialer{Timeout: wait}
				t, e := d.DialContext(c, "tcp4", net.JoinHostPort(h, strconv.Itoa(p.Port)))
				if e != nil {
					out <- hit{}
					return
				}
				t.Close()
				r, e := p.ask(c, h, linkReq{Op: "bonjour", Name: name})
				if e != nil {
					r = nil
				}
				out <- hit{h, r}
			}()
		}
		for range hosts {
			if x := <-out; x.r != nil {
				return x.h, x.r
			}
		}
		return "", nil
	}
	if h, r := try(p.Hosts, 3*time.Second, 8); r != nil {
		return h, r, nil
	}
	var all []string
	for _, ip := range lanIPs() { // l'adresse du PC a pu changer
		if b := net.ParseIP(ip).To4(); b != nil && b.IsPrivate() {
			for i := 1; i < 255; i++ {
				if h := net.IPv4(b[0], b[1], b[2], byte(i)).String(); h != ip && !slices.Contains(p.Hosts, h) {
					all = append(all, h)
				}
			}
		}
	}
	if h, r := try(all, 700*time.Millisecond, 64); r != nil {
		return h, r, nil
	}
	return "", nil, errPC
}
func (p *pcLink) hello(ctx context.Context, name string) (*linkRes, error) {
	h, r, e := p.find(ctx, name)
	if e != nil {
		return nil, e
	}
	if r.Msg != "" {
		return nil, errors.New(r.Msg)
	}
	p.Name = r.Name
	if r.Up {
		p.Models = r.Models
	}
	if i := slices.Index(p.Hosts, h); i != 0 { // la bonne adresse passe en tête
		if i > 0 {
			p.Hosts = slices.Delete(p.Hosts, i, i+1)
		}
		p.Hosts = append([]string{h}, p.Hosts...)
		p.Hosts = p.Hosts[:min(8, len(p.Hosts))]
	}
	return r, savePC(p)
}
func pcTranslate(ctx context.Context, q trReq) (*trRes, *apiErr) {
	pcMu.Lock()
	defer pcMu.Unlock()
	p := loadPC()
	if p == nil {
		return nil, &apiErr{Kind: "local", Msg: "Aucun PC relié."}
	}
	q.Model = strings.TrimPrefix(q.Model, "pc:")
	r, e := p.ask(ctx, p.Hosts[0], linkReq{Op: "traduire", Q: &q})
	if e != nil {
		if _, x := p.hello(ctx, ""); x != nil {
			return nil, &apiErr{Kind: "local", Msg: errPC.Error()}
		}
		if r, e = p.ask(ctx, p.Hosts[0], linkReq{Op: "traduire", Q: &q}); e != nil {
			return nil, &apiErr{Kind: "local", Msg: errPC.Error()}
		}
	}
	if r.T == nil {
		return nil, &apiErr{Kind: r.Kind, Msg: r.Msg}
	}
	return r.T, nil
}

func linkRoutes(mux *http.ServeMux, auth func(http.HandlerFunc) http.HandlerFunc) {
	bad := func(w http.ResponseWriter, m string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(502)
		json.NewEncoder(w).Encode(map[string]string{"kind": "local", "msg": m})
	}
	if mobile {
		show := func(w http.ResponseWriter, p *pcLink, up, ollama bool) {
			n := ""
			if p != nil {
				n = p.Name
			}
			js(w, map[string]any{"linked": p != nil, "name": n, "up": up, "ollama": ollama})
		}
		mux.HandleFunc("GET /api/pc", auth(func(w http.ResponseWriter, r *http.Request) {
			pcMu.Lock()
			defer pcMu.Unlock()
			p := loadPC()
			if p == nil {
				show(w, nil, false, false)
				return
			}
			x, e := p.hello(r.Context(), "")
			show(w, p, e == nil, e == nil && x.Up)
		}))
		mux.HandleFunc("PUT /api/pc", auth(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
			p, e := parseLink(string(b))
			if e != nil {
				bad(w, e.Error())
				return
			}
			pcMu.Lock()
			defer pcMu.Unlock()
			x, e := p.hello(r.Context(), r.URL.Query().Get("name"))
			if e != nil {
				if e == errPC {
					e = errors.New("Le PC ne répond pas. Vérifie le Wi-Fi, laisse le QR code affiché sur le PC, et autorise « Réseau local » pour BulleFR dans Réglages.")
				}
				bad(w, e.Error())
				return
			}
			show(w, p, true, x.Up)
		}))
		mux.HandleFunc("DELETE /api/pc", auth(func(w http.ResponseWriter, r *http.Request) { os.Remove(pcFile()); js(w, true) }))
		return
	}
	mux.HandleFunc("POST /api/link", auth(func(w http.ResponseWriter, r *http.Request) {
		links.Lock()
		defer links.Unlock()
		linkLoad()
		ips := lanIPs()
		ifs, _ := net.InterfaceAddrs()
		for _, a := range ifs { // adresses Tailscale (100.64.0.0/10), pour l'usage hors de chez soi
			if n, ok := a.(*net.IPNet); ok {
				if b := n.IP.To4(); b != nil && b[0] == 100 && b[1]&0xC0 == 64 && !slices.Contains(ips, b.String()) {
					ips = append(ips, b.String())
				}
			}
		}
		if len(ips) == 0 {
			bad(w, "Ce PC n'est relié à aucun réseau local.")
			return
		}
		if e := linkListen(); e != nil {
			bad(w, "Windows refuse d'ouvrir la liaison. Ferme les autres fenêtres de BulleFR puis réessaie.")
			return
		}
		id, key := make([]byte, 8), make([]byte, 32)
		rand.Read(id)
		rand.Read(key)
		links.wait, links.until = &device{ID: hex.EncodeToString(id), Key: key}, time.Now().Add(10*time.Minute)
		ips = ips[:min(5, len(ips))]
		v := url.Values{"h": {strings.Join(ips, ",")}, "p": {strconv.Itoa(linkPort)}, "i": {links.wait.ID}, "k": {base64.RawURLEncoding.EncodeToString(key)}, "n": {pcName()}}
		js(w, map[string]string{"id": links.wait.ID, "code": "bullefr://lier?" + v.Encode()})
	}))
	mux.HandleFunc("GET /api/link", auth(func(w http.ResponseWriter, r *http.Request) {
		links.Lock()
		defer links.Unlock()
		linkLoad()
		l := []map[string]string{}
		for _, d := range links.list {
			l = append(l, map[string]string{"id": d.ID, "name": d.Name})
		}
		js(w, l)
	}))
	mux.HandleFunc("DELETE /api/link", auth(func(w http.ResponseWriter, r *http.Request) {
		links.Lock()
		defer links.Unlock()
		linkLoad()
		if id := r.URL.Query().Get("i"); id != "" {
			links.list = slices.DeleteFunc(links.list, func(d device) bool { return d.ID == id })
			if e := linkSave(); e != nil {
				bad(w, e.Error())
				return
			}
		}
		links.wait = nil
		if len(links.list) == 0 && links.srv != nil {
			links.srv.Close()
			links.srv = nil
		}
		js(w, true)
	}))
}

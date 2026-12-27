package main

// Source en ligne : serveur OPDS de l'utilisateur
import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var slow = &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 60 * time.Second, TLSHandshakeTimeout: 20 * time.Second}

type opdsConf struct{ URL, User, Pass string }

func opdsFile() string { return filepath.Join(confDir(), "opds.bin") }
func loadOPDS() (c opdsConf) {
	b, e := os.ReadFile(opdsFile())
	if e == nil {
		if b, e = unprotect(b); e == nil {
			json.Unmarshal(b, &c)
		}
	}
	return
}
func sameOrigin(a, b *url.URL) bool { return a.Scheme == b.Scheme && a.Host == b.Host }
func opdsGet(r *http.Request, c opdsConf, target string) (*http.Response, error) {
	base, e := url.Parse(c.URL)
	if e != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, errors.New("Adresse du serveur invalide.")
	}
	u, e := base.Parse(target)
	if e != nil || !sameOrigin(u, base) {
		return nil, errors.New("Lien vers un autre serveur, refusé.")
	}
	cl := &http.Client{Transport: slow, CheckRedirect: func(n *http.Request, v []*http.Request) error {
		if len(v) > 5 || !sameOrigin(n.URL, base) {
			return errors.New("redirection refusée")
		}
		return nil
	}}
	q, _ := http.NewRequestWithContext(r.Context(), "GET", u.String(), nil)
	if c.User != "" {
		q.SetBasicAuth(c.User, c.Pass)
	}
	res, e := cl.Do(q)
	if e != nil {
		return nil, errors.New("Le serveur ne répond pas.")
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		if res.StatusCode == 401 || res.StatusCode == 403 {
			return nil, errors.New("Identifiant ou mot de passe refusé par le serveur.")
		}
		return nil, errors.New("Le serveur a répondu : " + res.Status)
	}
	return res, nil
}

func sourceRoutes(mux *http.ServeMux, auth func(http.HandlerFunc) http.HandlerFunc) {
	bad := func(w http.ResponseWriter, m string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(502)
		json.NewEncoder(w).Encode(map[string]string{"kind": "source", "msg": m})
	}
	pipe := func(w http.ResponseWriter, res *http.Response) {
		defer res.Body.Close()
		t := res.Header.Get("Content-Type")
		if !strings.HasPrefix(t, "image/") || strings.HasPrefix(t, "image/svg") {
			t = "application/octet-stream"
		}
		w.Header().Set("Content-Type", t)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if l := res.Header.Get("Content-Length"); l != "" {
			w.Header().Set("Content-Length", l)
		}
		io.Copy(w, res.Body)
	}
	mux.HandleFunc("GET /api/opds/conf", auth(func(w http.ResponseWriter, r *http.Request) {
		c := loadOPDS()
		js(w, map[string]any{"url": c.URL, "user": c.User, "pass": c.Pass != ""})
	}))
	mux.HandleFunc("PUT /api/opds/conf", auth(func(w http.ResponseWriter, r *http.Request) {
		var c opdsConf
		if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&c) != nil {
			bad(w, "Réglages illisibles.")
			return
		}
		c.URL = strings.TrimSpace(c.URL)
		if c.URL == "" {
			os.Remove(opdsFile())
			js(w, true)
			return
		}
		if old := loadOPDS(); c.Pass == "" && old.URL == c.URL && old.User == c.User {
			c.Pass = old.Pass
		}
		res, e := opdsGet(r, c, c.URL)
		if e != nil {
			bad(w, e.Error())
			return
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		res.Body.Close()
		if !strings.Contains(string(b), "<feed") {
			bad(w, "Cette adresse n'est pas un catalogue OPDS 1. Pour Komga : http://adresse:25600/opds/v1.2/catalog")
			return
		}
		b, _ = json.Marshal(c)
		if b, e = protect(b); e == nil {
			e = os.WriteFile(opdsFile(), b, 0o600)
		}
		if e != nil {
			bad(w, e.Error())
			return
		}
		js(w, true)
	}))
	mux.HandleFunc("GET /api/opds/get", auth(func(w http.ResponseWriter, r *http.Request) {
		c := loadOPDS()
		u := r.URL.Query().Get("u")
		if u == "" {
			u = c.URL
		}
		res, e := opdsGet(r, c, u)
		if e != nil {
			bad(w, e.Error())
			return
		}
		pipe(w, res)
	}))
}

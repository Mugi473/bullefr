package main

// IA locale : Gemma 4 par Ollama, sur ce PC uniquement
import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var localClient = &http.Client{Timeout: 20 * time.Minute, Transport: &http.Transport{Proxy: nil}}
var localUsed atomic.Value // dernier modèle chargé

func localBase() string {
	if testAPI != "" {
		return testAPI
	}
	return "http://127.0.0.1:11434"
}
func localDo(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r, e := http.NewRequestWithContext(ctx, method, localBase()+path, bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	r.Header.Set("Content-Type", "application/json")
	return localClient.Do(r)
}
func localErr(code int, b []byte) *apiErr {
	var x struct{ Error string }
	json.Unmarshal(b, &x)
	m := strings.ToLower(x.Error)
	switch {
	case code == 404:
		return &apiErr{Kind: "local", Msg: "Ce modèle n'est pas encore installé sur ce PC. Ouvre « Clés et coûts », puis « IA sur ce PC »."}
	case strings.Contains(m, "memory"):
		return &apiErr{Kind: "local", Msg: "Pas assez de mémoire pour ce modèle. Ferme les jeux et applis lourdes, ou choisis Gemma 4 12B."}
	}
	if r := []rune(x.Error); len(r) > 200 {
		x.Error = string(r[:200])
	}
	return &apiErr{Kind: "local", Msg: "L'IA locale a renvoyé une erreur (" + strconv.Itoa(code) + ") : " + x.Error}
}
func localKey(id int) string { return fmt.Sprintf("b%03d", id) }

// Le schéma impose une clé par bulle : le modèle ne peut ni en oublier, ni en inventer.
func localTranslate(ctx context.Context, q trReq, sys, user string) (*trRes, *apiErr) {
	str := map[string]any{"type": "string"}
	ids := q.Only
	if len(ids) == 0 {
		for _, b := range q.Bubbles {
			ids = append(ids, b.ID)
		}
	}
	var schema map[string]any
	if q.Vary {
		schema = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"v"}, "properties": map[string]any{"v": map[string]any{"type": "array", "items": str, "minItems": 3, "maxItems": 3}}}
	} else {
		props, req := map[string]any{}, []string{}
		for _, i := range ids {
			props[localKey(i)] = str
			req = append(req, localKey(i))
		}
		schema = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"a_scene", "bulles", "notes"}, "properties": map[string]any{
			"a_scene": str, // rempli en premier : le modèle pose la scène avant de traduire
			"bulles":  map[string]any{"type": "object", "additionalProperties": false, "required": req, "properties": props}, "notes": str}}
		sys += "\n\nRéponds en JSON. Dans \"a_scene\", dis en 40 mots au plus qui parle à qui, sur quel ton, et si un « you » est général. Dans \"bulles\", chaque clé est l'identifiant d'une bulle sur trois chiffres (b000 pour l'id 0, b001 pour l'id 1...) et sa valeur est uniquement la traduction française de cette bulle."
	}
	return localAsk(ctx, q, sys, user, schema, ids, q.Style == "libre" && !q.Vary)
}

// TranslateGemma n'a appris qu'une seule consigne et ne rend que du texte : des répliques numérotées, sans schéma.
const plainHead = "You are a professional English (en) to French (fr) translator. Your goal is to accurately convey the meaning and nuances of the original English text while adhering to French grammar, vocabulary, and cultural sensitivities.\nProduce only the French translation, without any additional explanations or commentary. Please translate the following English text into French:\n\n\n"

func plainAsk(ctx context.Context, name, text string, temp float64) (string, *apiErr) {
	for try := 0; ; try++ {
		res, e := localDo(ctx, "POST", "/api/chat", map[string]any{"model": name, "stream": false, "keep_alive": "10m",
			"options":  map[string]any{"num_ctx": 4096, "num_predict": 1500, "temperature": temp},
			"messages": []any{map[string]any{"role": "user", "content": plainHead + text}}})
		if e != nil {
			if ctx.Err() == nil && try == 0 && startOllama() && localWait(ctx, 20*time.Second) {
				continue
			}
			return "", &apiErr{Kind: "local", Msg: "L'IA locale ne répond pas : Ollama n'est pas lancé."}
		}
		b, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		res.Body.Close()
		if e != nil {
			return "", &apiErr{Kind: "local", Msg: "L'IA locale a été interrompue."}
		}
		if res.StatusCode != 200 {
			return "", localErr(res.StatusCode, b)
		}
		localUsed.Store(name)
		var r struct{ Message struct{ Content string } }
		json.Unmarshal(b, &r)
		return strings.TrimSpace(r.Message.Content), nil
	}
}

var numbered = regexp.MustCompile(`^\s*(\d+)\s*[.):]\s*(.+)$`)

func localPlain(ctx context.Context, q trReq) (*trRes, *apiErr) {
	only := map[int]bool{}
	for _, i := range q.Only {
		only[i] = true
	}
	var l []bubble
	for _, b := range q.Bubbles {
		if len(only) == 0 || only[b.ID] {
			b.EN = strings.Join(strings.Fields(b.EN), " ")
			l = append(l, b)
		}
	}
	out := &trRes{}
	if q.Vary && len(l) > 0 {
		for i := 0; i < 3; i++ {
			t, e := plainAsk(ctx, q.Model, l[0].EN, 0.7+0.2*float64(i))
			if e != nil {
				return nil, e
			}
			if t != "" && !strings.Contains(t, "\n") {
				out.V = append(out.V, t)
			}
		}
		return out, nil
	}
	for len(l) > 0 {
		n := min(12, len(l))
		g, s := l[:n], ""
		l = l[n:]
		for i, b := range g {
			s += strconv.Itoa(i+1) + ". " + b.EN + "\n"
		}
		got := map[int]string{}
		if n > 1 {
			t, e := plainAsk(ctx, q.Model, strings.TrimSpace(s), 0.2)
			if e != nil {
				return nil, e
			}
			for _, x := range strings.Split(t, "\n") {
				if m := numbered.FindStringSubmatch(x); m != nil {
					if k, _ := strconv.Atoi(m[1]); k > 0 && k <= n && got[k-1] == "" {
						got[k-1] = strings.TrimSpace(m[2])
					}
				}
			}
		}
		for i, b := range g { // une réplique oubliée est redemandée seule
			if got[i] == "" {
				t, e := plainAsk(ctx, q.Model, b.EN, 0.2)
				if e != nil {
					return nil, e
				}
				got[i] = strings.Join(strings.Fields(t), " ")
			}
			if got[i] != "" {
				out.T = append(out.T, bubble{ID: b.ID, FR: got[i]})
			}
		}
	}
	if len(out.T) == 0 && len(q.Bubbles) > 0 {
		return nil, &apiErr{Kind: "refus", Msg: "Réponse de l'IA locale inutilisable pour cette page."}
	}
	return out, nil
}

const polish = `Tu es l'adaptateur final d'un manga pour son édition française. On te donne, pour chaque bulle, l'anglais et un premier jet français souvent trop collé à l'anglais.
Réécris chaque bulle pour qu'elle sonne comme une vraie réplique française, dite à voix haute. Lis toutes les bulles d'abord : elles forment un dialogue et doivent s'enchaîner.
Si une bulle sonne déjà bien, garde-la telle quelle. Corrige les contresens en revenant à l'anglais. Garde le tutoiement ou le vouvoiement cohérent, le lexique et la fiche des personnages.`

func localAsk(ctx context.Context, q trReq, sys, user string, schema map[string]any, ids []int, again bool) (*trRes, *apiErr) {
	last := &apiErr{Kind: "refus", Msg: "Réponse de l'IA locale inutilisable pour cette page."}
	for try := 0; try < 2; try++ {
		res, e := localDo(ctx, "POST", "/api/chat", map[string]any{"model": q.Model, "stream": false, "think": false, "format": schema, "keep_alive": "10m", "truncate": false, "shift": false,
			"options":  map[string]any{"num_ctx": 8192, "num_predict": 4096, "temperature": 0.3 + 0.4*float64(try)},
			"messages": []any{map[string]any{"role": "system", "content": sys}, map[string]any{"role": "user", "content": user}}})
		if e != nil {
			if ctx.Err() == nil && try == 0 && startOllama() && localWait(ctx, 20*time.Second) {
				continue
			}
			return nil, &apiErr{Kind: "local", Msg: "L'IA locale ne répond pas : Ollama n'est pas lancé."}
		}
		b, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		res.Body.Close()
		if e != nil {
			return nil, &apiErr{Kind: "local", Msg: "L'IA locale a été interrompue."}
		}
		if res.StatusCode != 200 {
			return nil, localErr(res.StatusCode, b)
		}
		localUsed.Store(q.Model)
		var r struct {
			Message    struct{ Content string }
			DoneReason string `json:"done_reason"`
		}
		var a struct {
			Scene  string `json:"a_scene"`
			Bulles map[string]string
			Notes  string
			V      []string
		}
		if json.Unmarshal(b, &r) != nil || r.DoneReason == "length" || json.Unmarshal([]byte(r.Message.Content), &a) != nil {
			continue
		}
		out := &trRes{Notes: a.Notes, V: a.V}
		for _, i := range ids {
			if t := strings.TrimSpace(a.Bulles[localKey(i)]); t != "" {
				out.T = append(out.T, bubble{ID: i, FR: t})
			}
		}
		if len(out.T) > 0 || len(out.V) > 0 {
			if again { // seconde passe : réécriture à partir du premier jet ; en cas d'échec, le premier jet reste
				var in map[string]any
				json.Unmarshal([]byte(user), &in)
				in["premier_jet"] = a.Bulles
				in["scene"] = a.Scene
				u, _ := json.Marshal(in)
				if o, e := localAsk(ctx, q, polish+strings.TrimPrefix(sys, systemHead), string(u), schema, ids, false); e == nil && len(o.T) == len(out.T) {
					o.Notes = out.Notes
					return o, nil
				}
			}
			return out, nil
		}
	}
	return nil, last
}
func localUp(ctx context.Context) bool {
	c, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	res, e := localDo(c, "GET", "/api/version", nil)
	if e != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}
func localWait(ctx context.Context, d time.Duration) bool {
	for end := time.Now().Add(d); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(700 * time.Millisecond) {
		if localUp(ctx) {
			return true
		}
	}
	return false
}

// Rend la mémoire de la carte graphique
func localFree() {
	m, _ := localUsed.Load().(string)
	if m == "" {
		return
	}
	c, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	if res, e := localDo(c, "POST", "/api/generate", map[string]any{"model": m, "keep_alive": 0}); e == nil {
		res.Body.Close()
		localUsed.Store("")
	}
}

// Modèles Gemma installés dans Ollama
func localModels(ctx context.Context, up bool) []string {
	l := []string{}
	if !up {
		return l
	}
	var t struct{ Models []struct{ Name string } }
	if res, e := localDo(ctx, "GET", "/api/tags", nil); e == nil {
		json.NewDecoder(res.Body).Decode(&t)
		res.Body.Close()
	}
	for _, m := range t.Models {
		if models()[m.Name].Provider == "local" {
			l = append(l, m.Name)
		}
	}
	return l
}
func localRoutes(mux *http.ServeMux, auth func(http.HandlerFunc) http.HandlerFunc) {
	bad := func(w http.ResponseWriter, e *apiErr) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(502)
		json.NewEncoder(w).Encode(map[string]string{"kind": e.Kind, "msg": e.Msg})
	}
	mux.HandleFunc("GET /api/local", auth(func(w http.ResponseWriter, r *http.Request) {
		up := localUp(r.Context())
		if !up && r.URL.Query().Get("start") == "1" && startOllama() {
			up = localWait(r.Context(), 20*time.Second)
		}
		out := map[string]any{"up": up, "installed": up || hasOllama(), "models": []string{}, "gpu": -1}
		if up {
			out["models"] = localModels(r.Context(), true)
			var p struct {
				Models []struct {
					Size int64
					VRAM int64 `json:"size_vram"`
				}
			}
			if res, e := localDo(r.Context(), "GET", "/api/ps", nil); e == nil {
				json.NewDecoder(res.Body).Decode(&p)
				res.Body.Close()
				if len(p.Models) > 0 && p.Models[0].Size > 0 {
					out["gpu"] = p.Models[0].VRAM * 100 / p.Models[0].Size
				}
			}
		}
		js(w, out)
	}))
	// Téléchargement d'un modèle : la progression d'Ollama est relayée ligne par ligne
	mux.HandleFunc("POST /api/local/pull", auth(func(w http.ResponseWriter, r *http.Request) {
		m := r.URL.Query().Get("m")
		if models()[m].Provider != "local" {
			http.Error(w, "modèle inconnu", 400)
			return
		}
		b, _ := json.Marshal(map[string]any{"model": m, "stream": true})
		q, _ := http.NewRequestWithContext(r.Context(), "POST", localBase()+"/api/pull", bytes.NewReader(b))
		res, e := (&http.Client{Transport: &http.Transport{Proxy: nil}}).Do(q) // sans limite de durée
		if e != nil {
			bad(w, &apiErr{Kind: "local", Msg: "Ollama n'est pas lancé."})
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
			bad(w, localErr(res.StatusCode, b))
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		buf := make([]byte, 16384)
		for {
			n, e := res.Body.Read(buf)
			if n > 0 {
				w.Write(buf[:n])
				w.(http.Flusher).Flush()
			}
			if e != nil {
				return
			}
		}
	}))
	mux.HandleFunc("DELETE /api/local/model", auth(func(w http.ResponseWriter, r *http.Request) {
		m := r.URL.Query().Get("m")
		if models()[m].Provider != "local" {
			http.Error(w, "modèle inconnu", 400)
			return
		}
		res, e := localDo(r.Context(), "DELETE", "/api/delete", map[string]any{"model": m})
		if e != nil {
			bad(w, &apiErr{Kind: "local", Msg: "Ollama n'est pas lancé."})
			return
		}
		defer res.Body.Close()
		if b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16)); res.StatusCode != 200 {
			bad(w, localErr(res.StatusCode, b))
			return
		}
		js(w, true)
	}))
	mux.HandleFunc("POST /api/local/free", auth(func(w http.ResponseWriter, r *http.Request) { localFree(); js(w, true) }))
	mux.HandleFunc("POST /api/local/site", auth(func(w http.ResponseWriter, r *http.Request) {
		openSite("https://ollama.com/download/windows")
		js(w, true)
	}))
}

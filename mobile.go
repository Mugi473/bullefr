//go:build ios || android

// iPhone, iPad et Android : le même serveur, démarré par l'app native, sur l'appareil seulement
package main

import "C"

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

var mob struct {
	sync.Mutex
	srv  *http.Server
	h    http.Handler
	addr string
	key  []byte
}

func gcm() (cipher.AEAD, error) {
	if len(mob.key) != 32 {
		return nil, errors.New("clé de l'appareil absente")
	}
	b, e := aes.NewCipher(mob.key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(b)
}
func protect(b []byte) ([]byte, error) {
	g, e := gcm()
	if e != nil {
		return nil, e
	}
	n := make([]byte, g.NonceSize())
	rand.Read(n)
	return g.Seal(n, n, b, nil), nil
}
func unprotect(b []byte) ([]byte, error) {
	g, e := gcm()
	if e != nil || len(b) < 12 {
		return nil, errors.New("illisible")
	}
	return g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], nil)
}
func pickFolder() string { return "" }
func hasOllama() bool    { return false }
func startOllama() bool  { return false }
func openSite(string)    {}

func listen() error {
	a := mob.addr
	if a == "" {
		a = "127.0.0.1:0"
	}
	l, e := net.Listen("tcp4", a)
	for i := 0; e != nil && i < 20; i++ {
		time.Sleep(50 * time.Millisecond)
		l, e = net.Listen("tcp4", a)
	}
	if e != nil {
		return e
	}
	mob.addr = l.Addr().String()
	if mob.h == nil {
		b := make([]byte, 16)
		rand.Read(b)
		t := hex.EncodeToString(b)
		mob.h = handler(t, mob.addr)
		started = "http://" + mob.addr + "/?t=" + t
	}
	mob.srv = &http.Server{Handler: mob.h}
	go mob.srv.Serve(l)
	return nil
}

var started string

// BulleStart renvoie l'adresse à ouvrir, vide en cas d'échec. secret : 32 octets en base64, gardés par le trousseau.
//
//export BulleStart
func BulleStart(data, docs, secret *C.char) *C.char {
	mob.Lock()
	defer mob.Unlock()
	if started == "" {
		mobile, dataDir, docsDir = true, C.GoString(data), C.GoString(docs)
		mob.key, _ = base64.StdEncoding.DecodeString(C.GoString(secret))
		loadConf()
		if listen() != nil {
			return C.CString("")
		}
	}
	return C.CString(started)
}

// BulleResume : le système ferme parfois le port quand l'app est en arrière-plan
//
//export BulleResume
func BulleResume() {
	mob.Lock()
	defer mob.Unlock()
	if started == "" {
		return
	}
	c, e := net.DialTimeout("tcp4", mob.addr, 500*time.Millisecond)
	if e == nil {
		c.Close()
		return
	}
	mob.srv.Close()
	listen()
}
func main() {}

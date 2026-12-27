package main

// Page « moteur » invisible : elle lit et traduit pendant que la fenêtre de BulleFR affiche un site.
// Edge/Chrome la garde en vie tant que cette connexion locale reste ouverte.
import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

var engMu sync.Mutex
var engConn net.Conn

func wsWrite(c net.Conn, b []byte) error {
	h := []byte{0x81}
	switch n := len(b); {
	case n < 126:
		h = append(h, 0x80|byte(n))
	case n < 1<<16:
		h = append(h, 0x80|126, byte(n>>8), byte(n))
	default:
		h = binary.BigEndian.AppendUint64(append(h, 0x80|127), uint64(n))
	}
	m := make([]byte, 4)
	rand.Read(m)
	h = append(h, m...)
	for i, x := range b {
		h = append(h, x^m[i&3])
	}
	_, e := c.Write(h)
	return e
}
func wsRead(r *bufio.Reader) ([]byte, error) {
	var out []byte
	for {
		h := make([]byte, 2)
		if _, e := io.ReadFull(r, h); e != nil {
			return nil, e
		}
		n := uint64(h[1] & 127)
		if n == 126 {
			b := make([]byte, 2)
			if _, e := io.ReadFull(r, b); e != nil {
				return nil, e
			}
			n = uint64(binary.BigEndian.Uint16(b))
		} else if n == 127 {
			b := make([]byte, 8)
			if _, e := io.ReadFull(r, b); e != nil {
				return nil, e
			}
			n = binary.BigEndian.Uint64(b)
		}
		if n > 64<<20 {
			return nil, errors.New("message trop long")
		}
		b := make([]byte, n)
		if _, e := io.ReadFull(r, b); e != nil {
			return nil, e
		}
		if op := h[0] & 15; op == 8 {
			return nil, io.EOF
		} else if op > 8 {
			continue
		}
		out = append(out, b...)
		if h[0]&0x80 != 0 {
			return out, nil
		}
	}
}

func startEngine(page string) error {
	u, e := url.Parse(cdpURL())
	if e != nil || u.Host == "" {
		return errors.New("fenêtre non pilotable")
	}
	c, e := net.DialTimeout("tcp", u.Host, 5*time.Second)
	if e != nil {
		return e
	}
	k := make([]byte, 16)
	rand.Read(k)
	c.SetDeadline(time.Now().Add(20 * time.Second))
	io.WriteString(c, "GET "+u.Path+" HTTP/1.1\r\nHost: "+u.Host+"\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: "+base64.StdEncoding.EncodeToString(k)+"\r\n\r\n")
	r := bufio.NewReader(c)
	res, e := http.ReadResponse(r, nil)
	if e != nil || res.StatusCode != 101 {
		c.Close()
		return errors.New("connexion à la fenêtre refusée")
	}
	q, _ := json.Marshal(map[string]any{"id": 1, "method": "Target.createTarget", "params": map[string]any{"url": page, "hidden": true}})
	if e = wsWrite(c, q); e != nil {
		c.Close()
		return e
	}
	for {
		b, e := wsRead(r)
		if e != nil {
			c.Close()
			return e
		}
		var m struct {
			ID    int
			Error *struct{ Message string }
		}
		if json.Unmarshal(b, &m) == nil && m.ID == 1 {
			if m.Error != nil {
				c.Close()
				return errors.New(m.Error.Message)
			}
			break
		}
	}
	c.SetDeadline(time.Time{})
	engMu.Lock()
	if engConn != nil {
		engConn.Close() // ferme l'ancien moteur
	}
	engConn = c
	engMu.Unlock()
	go func() {
		for {
			if _, e := wsRead(r); e != nil {
				c.Close()
				return
			}
		}
	}()
	return nil
}

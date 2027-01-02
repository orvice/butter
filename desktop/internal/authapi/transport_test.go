package authapi

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A connection that died without a word, as while the Mac slept, is given
// up, and the next request goes over a new one.
func TestADeadConnectionIsReplaced(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Proto)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	// A proxy in between that swallows everything on its first connection
	// once it is told to.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var dead atomic.Bool
	var conns atomic.Int32
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			first := conns.Add(1) == 1
			out, err := net.Dial("tcp", srv.Listener.Addr().String())
			if err != nil {
				return
			}
			pass := func(dst, src net.Conn) {
				defer dst.Close()
				buf := make([]byte, 32<<10)
				for {
					n, err := src.Read(buf)
					if err != nil {
						return
					}
					if first && dead.Load() {
						continue
					}
					_, _ = dst.Write(buf[:n])
				}
			}
			go pass(out, in)
			go pass(in, out)
		}
	}()

	tr := newTransport(300*time.Millisecond, 300*time.Millisecond)
	tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	defer tr.CloseIdleConnections()
	get := func() (string, error) {
		res, err := (&http.Client{Transport: tr, Timeout: 2 * time.Second}).Get("https://" + ln.Addr().String())
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		return string(b), err
	}
	if proto, err := get(); err != nil || proto != "HTTP/2.0" {
		t.Fatalf("%s, %v", proto, err)
	}
	dead.Store(true)
	_, _ = get() // goes down with the connection
	if _, err := get(); err != nil || conns.Load() != 2 {
		t.Errorf("after %d connections: %v", conns.Load(), err)
	}
	if h := transport.HTTP2; h == nil || h.SendPingTimeout == 0 || h.PingTimeout == 0 {
		t.Error("the clients do not ping")
	}
}

package proxy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestForward(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "target.invalid" || r.URL.RequestURI() != "/path?q=1" || r.Method != "POST" || r.Header.Get("Proxy-Authorization") != "" {
			t.Error("unexpected forwarded request")
		}
		io.Copy(w, r.Body)
	}))
	defer upstream.Close()
	h := Handler(func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "target.invalid:80" {
			t.Errorf("unexpected dial: %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
	}, false)
	r := httptest.NewRequest("POST", "http://target.invalid/path?q=1", strings.NewReader("payload"))
	r.Header.Set("Proxy-Authorization", "Basic dummy")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != "payload" {
		t.Fatalf("forward: %d %q", w.Code, w.Body.String())
	}
}

func TestConnectBufferedData(t *testing.T) {
	srv := httptest.NewServer(Handler(func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "target.invalid:443" {
			t.Errorf("unexpected dial: %s", addr)
		}
		a, b := net.Pipe()
		go func() { defer b.Close(); io.CopyN(b, b, 5) }()
		return a, nil
	}, false))
	defer srv.Close()
	conn, err := net.DialTimeout("tcp", srv.Listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	fmt.Fprint(conn, "CONNECT target.invalid:443 HTTP/1.1\r\nHost: target.invalid:443\r\n\r\nhello")
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("CONNECT: %v %v", resp, err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(br, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("buffered data lost: %v", err)
	}
}

func TestFailure(t *testing.T) {
	h := Handler(func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("private details") }, false)
	for _, tc := range []struct {
		method, target string
		code           int
	}{
		{"CONNECT", "example.org:443", 502}, {"CONNECT", "example.org", 400}, {"GET", "http://example.org/", 502}, {"GET", "/", 400},
	} {
		r := httptest.NewRequest(tc.method, tc.target, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code || strings.Contains(w.Body.String(), "private details") {
			t.Errorf("%s %s: %d", tc.method, tc.target, w.Code)
		}
	}
}

package proxy

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"time"
)

type DialFunc func(context.Context, string, string) (net.Conn, error)

func Handler(dial DialFunc, verbose bool) http.Handler {
	transport := &http.Transport{
		DialContext:           dial, // No ProxyFromEnvironment or system dialer.
		DisableCompression:    true,
		IdleConnTimeout:       60 * time.Second,
		ResponseHeaderTimeout: 90 * time.Second,
	}
	failure := func(w http.ResponseWriter, r *http.Request, err error) {
		code := http.StatusBadGateway
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			code = http.StatusGatewayTimeout
		}
		if verbose {
			log.Printf("proxy: upstream failed (%d, %T)", code, err)
		}
		http.Error(w, http.StatusText(code), code)
	}
	forward := &httputil.ReverseProxy{
		Transport: transport, ErrorHandler: failure,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.Host = r.Out.URL.Host
			r.Out.Header.Del("Proxy-Authorization")
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if verbose {
			log.Printf("proxy: %s %q", r.Method, r.Host)
		}
		if r.Method != http.MethodConnect {
			if r.URL.Scheme != "http" || r.URL.Hostname() == "" || r.URL.User != nil {
				http.Error(w, "Expected an absolute http:// URL or CONNECT", http.StatusBadRequest)
				return
			}
			forward.ServeHTTP(w, r)
			return
		}
		host, port, err := net.SplitHostPort(r.Host)
		n, e := strconv.ParseUint(port, 10, 16)
		if err != nil || host == "" || e != nil || n == 0 {
			http.Error(w, "Expected CONNECT host:port", http.StatusBadRequest)
			return
		}
		upstream, err := dial(r.Context(), "tcp", r.Host)
		if err != nil {
			failure(w, r, err)
			return
		}
		defer upstream.Close()
		client, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer client.Close()
		stop := context.AfterFunc(r.Context(), func() { client.Close(); upstream.Close() })
		defer stop()
		if _, err := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return
		}
		// The HTTP reader can already contain the start of the TLS handshake.
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, err := io.Copy(upstream, rw.Reader)
			if half, ok := upstream.(interface{ CloseWrite() error }); ok && err == nil {
				half.CloseWrite()
			} else {
				upstream.Close()
			}
		}()
		io.Copy(client, upstream)
		client.Close()
		upstream.Close()
		<-done
	})
}

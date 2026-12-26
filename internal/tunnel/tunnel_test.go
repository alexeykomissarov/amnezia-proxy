package tunnel

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alexeykomissarov/amnezia-proxy/internal/config"
)

// A black-holed peer must not let a connection reach a working host TCP server.
func TestNoDirectFallback(t *testing.T) {
	sink, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	local, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	key := func() string { var b [32]byte; rand.Read(b[:]); return base64.StdEncoding.EncodeToString(b[:]) }
	p, err := config.ParseProfile(strings.NewReader(fmt.Sprintf(`[Interface]
Address=192.0.2.2/32
DNS=192.0.2.3
PrivateKey=%s
[Peer]
PublicKey=%s
Endpoint=%s
AllowedIPs=0.0.0.0/0
`, key(), key(), sink.LocalAddr())))
	if err != nil {
		t.Fatal(err)
	}
	tunnel, err := Start(context.Background(), p, 300*time.Millisecond, false)
	if err != nil {
		t.Fatal(err)
	}
	defer tunnel.Close()
	for _, addr := range []string{local.Addr().String(), "example.invalid:443", "[::1]:443"} {
		if c, err := tunnel.DialContext(context.Background(), "tcp", addr); err == nil {
			c.Close()
			t.Fatalf("bypassed tunnel for %s", addr)
		}
	}
	sink.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := sink.ReadFrom(make([]byte, 2048)); err != nil {
		t.Fatal("no handshake sent to test peer", err)
	}
}

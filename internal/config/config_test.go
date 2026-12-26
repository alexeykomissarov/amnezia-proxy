package config

import (
	"encoding/base64"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s, err := Load([]string{"--config", "~/test.conf"}, io.Discard)
	if err != nil || s.Profile != filepath.Join(home, "test.conf") || s.Listen != "127.0.0.1:8080" || s.Timeout != 20*time.Second {
		t.Fatalf("defaults: %+v %v", s, err)
	}
	dir := filepath.Join(home, ".config", "amnezia-proxy")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "config.json")
	if err := os.WriteFile(file, []byte(`{"profile":"test.conf","listen":"127.0.0.1:8888","dial_timeout":"8s","verbose":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err = Load(nil, io.Discard)
	if err != nil || s.Profile != filepath.Join(dir, "test.conf") || s.Listen != "127.0.0.1:8888" || s.Timeout != 8*time.Second || !s.Verbose {
		t.Fatalf("settings: %+v %v", s, err)
	}
	s, err = Load([]string{"--config", "other.conf", "--listen", "[::1]:9090", "--dial-timeout", "1s", "--verbose=false"}, io.Discard)
	if err != nil || s.Profile != "other.conf" || s.Listen != "[::1]:9090" || s.Timeout != time.Second || s.Verbose {
		t.Fatalf("overrides: %+v %v", s, err)
	}
	for _, args := range [][]string{{"--listen", "0.0.0.0:80"}, {"--listen", "[::]:8888"}, {"--listen", "127.0.0.1:0"}, {"--dial-timeout", "-1s"}, {"--settings", "no-file.json", "--config", "test.conf"}} {
		if _, err := Load(args, io.Discard); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestProfile(t *testing.T) {
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("X", 32)))
	ini := strings.ReplaceAll(`[Interface]
Address=192.0.2.2/32
PrivateKey=KEY
DNS=192.0.2.3,192.0.2.4
HeaderProtectionKey=KEY
S1=12
RandomTrailers=on
DisableCookies=off
RekeyTimeout=3-7
I1=<r 5>
[Peer]
PublicKey=KEY
PresharedKey=KEY
AllowedIPs=0.0.0.0/0, ::/0
Endpoint=vpn.example:12345
PersistentKeepalive=21-36
`, "KEY", key)
	p, err := ParseProfile(strings.NewReader(ini))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Addresses) != 1 || len(p.DNS) != 2 || p.Host != "vpn.example" {
		t.Fatal("bad profile")
	}
	ipc := p.IPC(netip.MustParseAddr("192.0.2.1"))
	for _, line := range []string{"private_key=" + strings.Repeat("58", 32), "header_protection_key=" + strings.Repeat("58", 32), "rekey_timeout=3-7", "random_trailers=true", "disable_cookies=false", "i1=<r 5>", "endpoint=192.0.2.1:12345", "persistent_keepalive_interval=21-36", "allowed_ip=::/0"} {
		if !strings.Contains(ipc, line+"\n") {
			t.Errorf("missing %s", line)
		}
	}
	for _, bad := range []string{ini + "[Peer]\n", ini + "PostUp=echo\n", strings.Replace(ini, key, "fake-secret", 1), strings.Replace(ini, "DNS=", "Other=", 1)} {
		_, err := ParseProfile(strings.NewReader(bad))
		if err == nil || strings.Contains(err.Error(), "fake-secret") {
			t.Error("expected sanitized validation error")
		}
	}
}

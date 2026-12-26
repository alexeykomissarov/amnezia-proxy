package config

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

type Profile struct {
	Addresses, DNS []netip.Addr
	MTU            int
	Host           string
	Port           uint16
	uapi           string
}

func (p Profile) IPC(ip netip.Addr) string {
	return p.uapi + "endpoint=" + netip.AddrPortFrom(ip, p.Port).String() + "\n"
}

// Only explicitly supported entries reach the device. Never run wg-quick hooks.
var interfaceKeys = map[string]string{
	"listenport": "listen_port", "privatekey": "private_key", "headerprotectionkey": "header_protection_key",
	"jc": "jc", "jmin": "jmin", "jmax": "jmax",
	"s1": "s1", "s2": "s2", "s3": "s3", "s4": "s4",
	"h1": "h1", "h2": "h2", "h3": "h3", "h4": "h4",
	"i1": "i1", "i2": "i2", "i3": "i3", "i4": "i4", "i5": "i5",
	"contentpaddingaddition": "content_padding_addition",
	"rekeyaftertime":         "rekey_after_time", "rekeytimeout": "rekey_timeout",
	"rejectaftertime": "reject_after_time", "keepalivetimeout": "keepalive_timeout",
	"maxhandshakeattempts": "max_handshake_attempts", "randomtrailers": "random_trailers",
	"disablecookies": "disable_cookies",
}

func parseSections(r io.Reader) (map[string]map[string]string, error) {
	sections := map[string]map[string]string{}
	var fields map[string]string
	sc := bufio.NewScanner(r)
	for line := 1; sc.Scan(); line++ {
		raw := sc.Text()
		if i := strings.IndexAny(raw, "#;"); i >= 0 {
			raw = raw[:i]
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "[") {
			name := strings.ToLower(raw)
			if (name != "[interface]" && name != "[peer]") || sections[name] != nil {
				return nil, fmt.Errorf("line %d: expected one [Interface] and one [Peer]", line)
			}
			fields = map[string]string{}
			sections[name] = fields
			continue
		}
		k, v, ok := strings.Cut(raw, "=")
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if !ok || fields == nil || k == "" || v == "" || fields[k] != "" || strings.ContainsAny(v, "\r\x00") {
			return nil, fmt.Errorf("line %d: malformed or duplicate field", line)
		}
		fields[k] = v
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return sections, nil
}

func ParseProfile(r io.Reader) (Profile, error) {
	p := Profile{MTU: 1280}
	sections, err := parseSections(r)
	if err != nil {
		return p, err
	}
	iface, peer := sections["[interface]"], sections["[peer]"]
	for _, k := range []string{"privatekey", "address", "dns"} {
		if iface[k] == "" {
			return p, fmt.Errorf("missing Interface.%s", k)
		}
	}
	for _, k := range []string{"publickey", "endpoint", "allowedips"} {
		if peer[k] == "" {
			return p, fmt.Errorf("missing Peer.%s", k)
		}
	}
	for k := range iface {
		if interfaceKeys[k] == "" && k != "dns" && k != "address" && k != "mtu" {
			return p, fmt.Errorf("unsupported Interface field %q", k)
		}
	}
	for k := range peer {
		switch k {
		case "publickey", "presharedkey", "endpoint", "allowedips", "persistentkeepalive":
		default:
			return p, fmt.Errorf("unsupported Peer field %q", k)
		}
	}
	for _, item := range strings.Split(iface["address"], ",") {
		v := strings.TrimSpace(item)
		ip, err := netip.ParseAddr(v)
		if err != nil {
			prefix, e := netip.ParsePrefix(v)
			if e != nil {
				return p, errors.New("invalid Interface.Address")
			}
			ip = prefix.Addr()
		}
		p.Addresses = append(p.Addresses, ip.Unmap())
	}
	for _, item := range strings.Split(iface["dns"], ",") {
		ip, err := netip.ParseAddr(strings.TrimSpace(item))
		if err != nil {
			return p, errors.New("Interface.DNS must contain IP addresses")
		}
		p.DNS = append(p.DNS, ip.Unmap())
	}
	if v := iface["mtu"]; v != "" {
		mtu, err := strconv.Atoi(v)
		if err != nil || mtu < 576 || mtu > 9000 {
			return p, errors.New("invalid Interface.MTU")
		}
		p.MTU = mtu
	}
	host, port, err := net.SplitHostPort(peer["endpoint"])
	n, e := strconv.ParseUint(port, 10, 16)
	if err != nil || e != nil || n == 0 || host == "" {
		return p, errors.New("invalid Peer.Endpoint")
	}
	p.Host, p.Port = host, uint16(n)
	p.uapi, err = buildIPC(iface, peer)
	return p, err
}

func buildIPC(iface, peer map[string]string) (string, error) {
	var b strings.Builder
	write := func(k, v string) error {
		switch k {
		case "private_key", "public_key", "preshared_key", "header_protection_key":
			data, err := base64.StdEncoding.DecodeString(v)
			if err != nil || len(data) != 32 {
				return fmt.Errorf("invalid %s (expected 32 bytes in base64)", k)
			}
			v = hex.EncodeToString(data)
		case "random_trailers", "disable_cookies":
			switch strings.ToLower(v) {
			case "true", "1", "on":
				v = "true"
			case "false", "0", "off":
				v = "false"
			default:
				return fmt.Errorf("invalid %s", k)
			}
		}
		fmt.Fprintf(&b, "%s=%s\n", k, v)
		return nil
	}
	for k, uapi := range interfaceKeys {
		if value := iface[k]; value != "" {
			if err := write(uapi, value); err != nil {
				return "", err
			}
		}
	}
	if err := write("public_key", peer["publickey"]); err != nil {
		return "", err
	}
	if v := peer["presharedkey"]; v != "" {
		if err := write("preshared_key", v); err != nil {
			return "", err
		}
	}
	for _, item := range strings.Split(peer["allowedips"], ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(item))
		if err != nil {
			return "", errors.New("invalid Peer.AllowedIPs")
		}
		fmt.Fprintf(&b, "allowed_ip=%s\n", prefix.Masked())
	}
	if v := peer["persistentkeepalive"]; v != "" {
		fmt.Fprintf(&b, "persistent_keepalive_interval=%s\n", v)
	}
	return b.String(), nil
}

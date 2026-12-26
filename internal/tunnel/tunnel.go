package tunnel

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/alexeykomissarov/amnezia-proxy/internal/config"
	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"github.com/amnezia-vpn/amneziawg-go/v3/device"
	"github.com/amnezia-vpn/amneziawg-go/v3/tun/netstack"
)

type Tunnel struct {
	dev     *device.Device
	stack   *netstack.Net
	network string
	timeout time.Duration
}

func Start(ctx context.Context, p config.Profile, timeout time.Duration, verbose bool) (*Tunnel, error) {
	// Only the UDP endpoint needs the host resolver. Destinations go to netstack.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", p.Host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("cannot resolve AmneziaWG Endpoint")
	}
	ip := ips[0].Unmap()
	for _, candidate := range ips {
		if candidate.Unmap().Is4() {
			ip = candidate.Unmap()
			break
		}
	}
	network := "tcp"
	var v4, v6 bool
	for _, a := range p.Addresses {
		v4 = v4 || a.Is4()
		v6 = v6 || a.Is6()
	}
	if !v6 {
		network = "tcp4"
	} else if !v4 {
		network = "tcp6"
	}
	tun, stack, err := netstack.CreateNetTUN(p.Addresses, p.DNS, p.MTU)
	if err != nil {
		return nil, fmt.Errorf("create userspace network: %w", err)
	}
	// Don't pass raw device logs through. They may include configuration data.
	logger := device.NewLogger(device.LogLevelSilent, "")
	if verbose {
		logger.Verbosef = func(format string, _ ...any) {
			switch {
			case strings.Contains(format, "Sending handshake initiation"):
				log.Print("AWG: sending handshake")
			case strings.Contains(format, "Received handshake response"):
				log.Print("AWG: received handshake response")
			case strings.Contains(format, "Handshake did not complete"):
				log.Print("AWG: handshake timeout")
			}
		}
		logger.Errorf = func(format string, _ ...any) {
			if strings.Contains(format, "Failed to send") {
				log.Print("AWG: UDP send failed")
			}
		}
		log.Printf("AWG: endpoint resolved, %s, MTU %d, %d tunnel DNS server(s)", network, p.MTU, len(p.DNS))
	}
	dev := device.NewDevice(tun, conn.NewDefaultBind(), logger)
	if err := dev.IpcSet(p.IPC(ip)); err != nil {
		dev.Close()
		return nil, errors.New("AmneziaWG rejected profile, check obfuscation parameters and timer ranges")
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return nil, fmt.Errorf("start AmneziaWG: %w", err)
	}
	return &Tunnel{dev: dev, stack: stack, network: network, timeout: timeout}, nil
}

func (t *Tunnel) Close() { t.dev.Close() }

func (t *Tunnel) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if network != "tcp" {
		return nil, net.UnknownNetworkError(network)
	}
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	return t.stack.DialContext(ctx, t.network, address)
}

// IpcGet also includes keys. Only extract numeric counters, never log the raw output.
func (t *Tunnel) LogStats() {
	data, err := t.dev.IpcGet()
	if err != nil {
		return
	}
	var tx, rx, handshake uint64
	for line := range strings.SplitSeq(data, "\n") {
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "tx_bytes":
			tx, _ = strconv.ParseUint(value, 10, 64)
		case "rx_bytes":
			rx, _ = strconv.ParseUint(value, 10, 64)
		case "last_handshake_time_sec":
			handshake, _ = strconv.ParseUint(value, 10, 64)
		}
	}
	log.Printf("AWG: handshake=%t, sent=%d bytes, received=%d bytes", handshake != 0, tx, rx)
}

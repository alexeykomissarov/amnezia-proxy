package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Settings struct {
	Profile     string        `json:"profile"`
	Listen      string        `json:"listen"`
	DialTimeout string        `json:"dial_timeout"`
	Verbose     bool          `json:"verbose"`
	Timeout     time.Duration `json:"-"`
}

func expand(path, home string) string {
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[2:])
	}
	return path
}

func Load(args []string, output io.Writer) (Settings, error) {
	var s Settings
	home, err := os.UserHomeDir()
	if err != nil {
		return s, err
	}
	f := flag.NewFlagSet("amnezia-proxy", flag.ContinueOnError)
	f.SetOutput(output)
	f.Usage = func() {
		fmt.Fprintln(output, "Usage: amnezia-proxy [options] | --version")
		f.PrintDefaults()
	}
	settings := f.String("settings", filepath.Join(home, ".config", "amnezia-proxy", "config.json"), "JSON settings file")
	profile := f.String("config", "", "AmneziaWG .conf profile (overrides profile in JSON)")
	listen := f.String("listen", "127.0.0.1:8080", "loopback IP:port")
	timeout := f.String("dial-timeout", "20s", "DNS and connection timeout")
	verbose := f.Bool("verbose", false, "log tunnel and request events")
	if err := f.Parse(args); err != nil {
		return s, err
	}
	if f.NArg() != 0 {
		return s, errors.New("unexpected argument (see --help)")
	}
	specified := make(map[string]bool)
	f.Visit(func(v *flag.Flag) { specified[v.Name] = true })
	s.Listen = *listen
	s.DialTimeout = *timeout
	file := expand(*settings, home)
	data, err := os.ReadFile(file)
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&s); err != nil {
			return s, fmt.Errorf("%s: %w", file, err)
		}
		if dec.Decode(new(any)) != io.EOF {
			return s, fmt.Errorf("%s: unexpected trailing data", file)
		}
		s.Profile = expand(s.Profile, home)
		if s.Profile != "" && !filepath.IsAbs(s.Profile) {
			s.Profile = filepath.Join(filepath.Dir(file), s.Profile)
		}
	} else if specified["settings"] || !os.IsNotExist(err) || !specified["config"] {
		return s, fmt.Errorf("%w (use --config /path/to/profile.conf or create settings)", err)
	}
	if specified["config"] {
		s.Profile = expand(*profile, home)
	}
	if specified["listen"] {
		s.Listen = *listen
	}
	if specified["dial-timeout"] {
		s.DialTimeout = *timeout
	}
	if specified["verbose"] {
		s.Verbose = *verbose
	}
	if s.Profile == "" {
		return s, errors.New("missing profile in settings or --config")
	}
	addr, err := netip.ParseAddrPort(s.Listen)
	if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 {
		return s, errors.New("listen must be a loopback IP and port, e.g. 127.0.0.1:8080")
	}
	s.Timeout, err = time.ParseDuration(s.DialTimeout)
	if err != nil || s.Timeout <= 0 {
		return s, errors.New("dial_timeout must be a positive duration, e.g. 20s")
	}
	return s, nil
}

package config

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// Serve publishes the IQ of one dongle the receiver already uses to other programs (rtl_tcp, SpyServer).
// Off when both addresses are empty; read at start.
type Serve struct {
	RTLTCP     string   `json:"rtl_tcp,omitempty"`     // listen address of the rtl_tcp server ("" = off)
	SpyServer  string   `json:"spyserver,omitempty"`   // listen address of the SpyServer server ("" = off)
	Device     string   `json:"device,omitempty"`      // device id to publish ("" = the first device)
	Allow      []string `json:"allow,omitempty"`       // CIDR ranges (or single addresses) that may connect; none = nobody
	MaxClients int      `json:"max_clients,omitempty"` // 0 = 2
}

func (c *Config) validateServe(add adder) {
	s := c.Serve
	for _, f := range []struct{ path, addr string }{{"serve.rtl_tcp", s.RTLTCP}, {"serve.spyserver", s.SpyServer}} {
		if f.addr == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(f.addr); err != nil {
			add(f.path, "must be host:port")
		}
	}
	for i, a := range s.Allow {
		if _, err := ParseAllow(a); err != nil {
			add("serve.allow["+strconv.Itoa(i)+"]", "must be an address or a CIDR range")
		}
	}
	if s.MaxClients < 0 || s.MaxClients > 16 {
		add("serve.max_clients", "0 to 16")
	}
	if s.Device == "" && (s.RTLTCP != "" || s.SpyServer != "") {
		add("serve.device", "choose the device to publish: none is picked for you")
	}
	if s.Device != "" {
		found := false
		for _, d := range c.Devices {
			if d.ID == s.Device {
				found = true
			}
		}
		if !found {
			add("serve.device", "must be the id of a configured device")
		}
	}
	if (s.RTLTCP != "" || s.SpyServer != "") && len(s.Allow) == 0 {
		add("serve.allow", "list who may connect: nothing is allowed by default")
	}
}

// ParseAllow reads one entry of serve.allow: a CIDR range or a single address.
func ParseAllow(a string) (netip.Prefix, error) {
	a = strings.TrimSpace(a)
	if p, err := netip.ParsePrefix(a); err == nil {
		return p, nil
	}
	ip, err := netip.ParseAddr(a)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(ip, ip.BitLen()), nil
}

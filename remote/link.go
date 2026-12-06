// Package remote receives from receivers on the network: an OpenWebRX or OpenWebRX+ site (its AM audio through
// this decoder, or the messages the site already decodes), and the optional list of public receivers. IQ servers
// (SpyServer, rtl_tcp) are ordinary SDR devices and need nothing from here.
//
// A public receiver is someone's, shared with other listeners. The client says who it is, never changes the band
// without the operator's confirmation, ends when the site says it is full or the session is over, and gives up
// after a few failed attempts.
package remote

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// Link is what an address pasted by the operator says.
type Link struct {
	// Base is the page of the receiver ("https://host:8073/"); WS is its WebSocket.
	Base string
	WS   string
	// Host is host[:port], the name the messages carry.
	Host string
	// FreqHz and Mode ("acars", "vdl2", "hfdl") come from the fragment; 0 and "" when it has none.
	FreqHz int64
	Mode   string
}

// modes are the decoders a link can name.
var modes = map[string]bool{"acars": true, "vdl2": true, "hfdl": true}

// ParseLink reads an address such as "https://site:8073/#freq=131725000,secondary_mod=acars". A bare
// "site:8073" is taken as https; ws:// and wss:// are accepted.
func ParseLink(text string) (Link, error) {
	var l Link
	s := strings.TrimSpace(text)
	if s == "" {
		return l, errors.New("empty address")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return l, errors.New("not an address")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "ws":
		u.Scheme = "http"
	case "https", "wss":
		u.Scheme = "https"
	default:
		return l, errors.New("must be a web address")
	}
	if u.Hostname() == "" || u.User != nil {
		return l, errors.New("must be a web address without a user name")
	}
	path := u.Path
	low := strings.ToLower(path)
	for _, end := range []string{"/index.html", "/index.htm", "/ws/", "/ws"} {
		if strings.HasSuffix(low, end) {
			path = path[:len(path)-len(end)]
			break
		}
	}
	if !strings.HasSuffix(path, "/") {
		path += "/"
	}
	l.Host = u.Host
	l.Base = u.Scheme + "://" + u.Host + path
	l.WS = "ws" + strings.TrimPrefix(l.Base, "http") + "ws/"
	values := map[string]string{}
	for part := range strings.SplitSeq(u.Fragment, ",") {
		if k, v, ok := strings.Cut(part, "="); ok {
			values[k] = v
		}
	}
	if f, err := strconv.ParseFloat(values["freq"], 64); err == nil && f > 0 && f < 1e11 {
		l.FreqHz = int64(f)
	}
	for _, k := range []string{"secondary_mod", "mod"} {
		if m := strings.ToLower(values[k]); modes[m] {
			l.Mode = m
			break
		}
	}
	return l, nil
}

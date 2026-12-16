package webhook

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	errRestricted    = errors.New("webhook destination is restricted")
	errResolve       = errors.New("webhook destination could not be resolved")
	errConnect       = errors.New("webhook destination could not be connected")
	dnsLabel         = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	globalIPv6       = netip.MustParsePrefix("2000::/3")
	reservedPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("168.63.129.16/32"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

type egressPolicy struct {
	protected []netip.Prefix
	hostnames map[string]bool
	resolver  interface {
		LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
	}
}

func newEgress(cidrs, hosts []string) (egressPolicy, error) {
	policy := egressPolicy{hostnames: make(map[string]bool), resolver: net.DefaultResolver}
	for _, raw := range cidrs {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix.Bits() == 0 || prefix != prefix.Masked() || prefix.Addr().Is4In6() {
			return egressPolicy{}, errors.New("invalid protected webhook network")
		}
		policy.protected = append(policy.protected, prefix)
	}
	for _, host := range hosts {
		host = strings.TrimSuffix(strings.ToLower(host), ".")
		if host == "" {
			continue
		}
		if address, err := netip.ParseAddr(host); err == nil {
			address = address.Unmap()
			policy.protected = append(policy.protected, netip.PrefixFrom(address, address.BitLen()))
			continue
		}
		policy.hostnames[host] = true
	}
	return policy, nil
}

func (p egressPolicy) target(raw string) (*url.URL, error) {
	if len(raw) > 2048 || strings.ContainsAny(raw, "\\#") {
		return nil, errRestricted
	}
	target, err := url.Parse(raw)
	if err != nil || target.Scheme != "https" || target.Opaque != "" || target.User != nil ||
		target.RawQuery != "" || target.ForceQuery || target.Port() != "" && target.Port() != "443" {
		return nil, errRestricted
	}
	host := strings.ToLower(target.Hostname())
	if _, err := netip.ParseAddr(host); err == nil {
		return nil, errRestricted
	}
	if host == "" || len(host) > 253 || !strings.Contains(host, ".") || p.hostnames[host] ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errRestricted
	}
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return nil, errRestricted
		}
	}
	target.Host = host
	if target.Path == "" {
		target.Path = "/"
	}
	return target, nil
}

func (p egressPolicy) allowAddress(address netip.Addr) bool {
	if !address.IsValid() || address.Zone() != "" {
		return false
	}
	address = address.Unmap()
	if !address.IsGlobalUnicast() || address.IsPrivate() || address.Is6() && !globalIPv6.Contains(address) {
		return false
	}
	for _, prefixes := range [][]netip.Prefix{reservedPrefixes, p.protected} {
		for _, prefix := range prefixes {
			if prefix.Contains(address) {
				return false
			}
		}
	}
	return true
}

func (p egressPolicy) dial(ctx context.Context, network string, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || network != "tcp" || port != "443" || p.hostnames[host] {
		return nil, errRestricted
	}
	addresses, err := p.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addresses) == 0 || len(addresses) > 32 {
		return nil, errResolve
	}
	// Validate the full answer before dialing any address. The literal dial
	// avoids resolving the hostname a second time.
	for _, candidate := range addresses {
		if !p.allowAddress(candidate) {
			return nil, errRestricted
		}
	}
	dialer := net.Dialer{Timeout: 4 * time.Second}
	for _, candidate := range addresses {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(candidate.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, errConnect
}

func (p egressPolicy) client() *http.Client {
	return &http.Client{
		Timeout: attemptTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			DialContext:            p.dial,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    4 * time.Second,
			ResponseHeaderTimeout:  8 * time.Second,
			MaxResponseHeaderBytes: 32 << 10,
			DisableKeepAlives:      true,
			DisableCompression:     true,
		},
	}
}

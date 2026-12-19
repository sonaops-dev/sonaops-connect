package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

type egressPolicy struct {
	protectedNetworks  []netip.Prefix
	protectedHosts     map[string]bool
	protectedEndpoints []string
}

var (
	errEgressDenied  = errors.New("egress destination is restricted")
	errResolve       = errors.New("upstream hostname could not be resolved")
	errConnect       = errors.New("upstream connection failed")
	reservedNetworks = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
		netip.MustParsePrefix("168.63.129.16/32"),   // Azure platform virtual IP
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("64:ff9b::/96"), // Well-known IPv4 translation prefix
		netip.MustParsePrefix("64:ff9b:1::/48"),
		netip.MustParsePrefix("2001::/32"),         // Teredo
		netip.MustParsePrefix("fd00:ec2::254/128"), // AWS EC2 metadata
		netip.MustParsePrefix("2002::/16"),         // 6to4
	}
)

func newEgressPolicy(protectedCIDRs, infrastructureHosts, infrastructureEndpoints []string) (egressPolicy, error) {
	networks, err := parseCIDRs(protectedCIDRs)
	if err != nil {
		return egressPolicy{}, errors.New("invalid protected platform network CIDR")
	}
	for _, network := range networks {
		if network.Bits() == 0 {
			return egressPolicy{}, errors.New("protected platform network requires a subnet")
		}
	}
	protected := make(map[string]bool)
	endpoints := make([]string, 0, len(infrastructureEndpoints))
	seen := make(map[string]bool)
	internalHosts := make(map[string]bool, len(infrastructureHosts))
	for _, host := range infrastructureHosts {
		internalHosts[canonicalHost(host)] = true
	}
	// Named platform services are confined to protected deployment CIDRs.
	// Their names remain denied below. Resolving them for each business dial
	// would couple unrelated upstream availability to stopped service DNS.
	// Public infrastructure endpoints still require resolution and IP denial.
	for _, host := range infrastructureEndpoints {
		host = canonicalHost(host)
		if _, err := netip.ParseAddr(host); err != nil && host != "" && !seen[host] && !internalHosts[host] {
			endpoints = append(endpoints, host)
			seen[host] = true
		}
	}
	for _, hosts := range [][]string{infrastructureHosts, infrastructureEndpoints} {
		for _, host := range hosts {
			switch ip, err := netip.ParseAddr(host); {
			case err == nil:
				ip = ip.Unmap()
				networks = append(networks, netip.PrefixFrom(ip, ip.BitLen()))
			case host != "":
				protected[canonicalHost(host)] = true
			}
		}
	}
	return egressPolicy{networks, protected, endpoints}, nil
}

func canonicalHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

func parseCIDRs(values []string) ([]netip.Prefix, error) {
	var result []netip.Prefix
	for _, raw := range values {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix.Addr().Is4In6() || prefix != prefix.Masked() {
			return nil, errEgressDenied
		}
		result = append(result, prefix)
	}
	return result, nil
}

func (p egressPolicy) upstreamCIDRs(spec contract.Upstream) ([]netip.Prefix, error) {
	cidrs, err := parseCIDRs(spec.AllowCIDRs)
	if err != nil {
		return nil, err
	}
	for _, n := range spec.Nodes {
		if p.protectedHosts[canonicalHost(n.Host)] {
			return nil, errEgressDenied
		}
		if literal, err := netip.ParseAddr(n.Host); err == nil && !p.eligibleAddress(literal, cidrs) {
			return nil, errEgressDenied
		}
	}
	return cidrs, nil
}

func (p egressPolicy) eligibleAddress(address netip.Addr, upstream []netip.Prefix) bool {
	if !address.IsValid() || address.Zone() != "" {
		return false
	}
	address = address.Unmap()
	if !address.IsGlobalUnicast() {
		return false
	}
	for _, prefix := range reservedNetworks {
		if prefix.Contains(address) {
			return false
		}
	}
	for _, prefix := range p.protectedNetworks {
		if prefix.Contains(address) {
			return false
		}
	}
	if len(upstream) == 0 {
		return true
	}
	for _, prefix := range upstream {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

// A destination is resolved only once per new connection. Every candidate IP is
// evaluated before dialing the literal address while HTTP and TLS retain the Host.
func (p egressPolicy) resolve(ctx context.Context, resolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}, host string, cidrs []netip.Prefix) ([]netip.Addr, error) {
	addresses, err := resolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addresses) == 0 {
		return nil, errResolve
	}
	var protectedAddresses []netip.Addr
	for _, endpoint := range p.protectedEndpoints {
		resolved, err := resolver.LookupNetIP(ctx, "ip", endpoint)
		if err != nil || len(resolved) == 0 {
			return nil, errResolve
		}
		protectedAddresses = append(protectedAddresses, resolved...)
	}
	for _, address := range addresses {
		for _, protected := range protectedAddresses {
			if protected.Unmap() == address.Unmap() {
				return nil, errEgressDenied
			}
		}
		if !p.eligibleAddress(address, cidrs) {
			return nil, errEgressDenied
		}
	}
	return addresses, nil
}

func (p egressPolicy) transport(origin url.URL, cidrs []netip.Prefix) *http.Transport {
	return p.nodeTransport(map[string]url.URL{origin.Host: origin}, cidrs)
}
func (p egressPolicy) nodeTransport(origins map[string]url.URL, cidrs []netip.Prefix) *http.Transport {
	dialer := &net.Dialer{KeepAlive: upstreamKeepAlive}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, authority string) (net.Conn, error) {
			origin, ok := origins[authority]
			if !ok || network != "tcp" {
				return nil, errEgressDenied
			}
			ctx, cancel := context.WithTimeout(ctx, upstreamDialTimeout)
			defer cancel()
			addresses, err := p.resolve(ctx, net.DefaultResolver, origin.Hostname(), cidrs)
			if err != nil {
				return nil, err
			}
			for _, address := range addresses {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(address.Unmap().String(), origin.Port()))
				if err == nil {
					return conn, nil
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
			}
			return nil, errConnect
		},
		ForceAttemptHTTP2: true, IdleConnTimeout: upstreamIdleTimeout, MaxIdleConns: 32,
		MaxIdleConnsPerHost: 16, MaxConnsPerHost: 64, TLSHandshakeTimeout: upstreamDialTimeout,
		MaxResponseHeaderBytes: 32 << 10, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
}

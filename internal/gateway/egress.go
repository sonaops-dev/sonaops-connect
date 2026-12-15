package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/sonaops/sonaops-openapi/internal/contract"
)

// EgressConfig fixes the network boundaries for this Gateway deployment.
type EgressConfig struct {
	AllowedCIDRs string
	DeniedCIDRs  string
	AllowedPorts string
	AllowHTTP    bool
}

type egressPolicy struct {
	allowed            []netip.Prefix
	denied             []netip.Prefix
	ports              map[int]bool
	allowHTTP          bool
	protectedHosts     map[string]bool
	protectedEndpoints []string
}

var (
	errEgressDenied  = errors.New("egress destination is outside the approved policy")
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

func newEgressPolicy(config EgressConfig, infrastructureHosts, infrastructureEndpoints []string) (egressPolicy, error) {
	allowed, err := parseCIDRs(config.AllowedCIDRs)
	if err != nil {
		return egressPolicy{}, errors.New("invalid upstream egress CIDRs")
	}
	denied, err := parseCIDRs(config.DeniedCIDRs)
	if err != nil {
		return egressPolicy{}, errors.New("invalid protected upstream CIDRs")
	}
	ports := map[int]bool{}
	for _, raw := range delimited(config.AllowedPorts) {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return egressPolicy{}, errors.New("invalid upstream egress port")
		}
		ports[port] = true
	}
	protected := make(map[string]bool)
	var endpoints []string
	seen := make(map[string]bool)
	for _, host := range infrastructureEndpoints {
		host = canonicalHost(host)
		if _, err := netip.ParseAddr(host); err != nil && host != "" && !seen[host] {
			endpoints = append(endpoints, host)
			seen[host] = true
		}
	}
	for _, host := range append(infrastructureHosts, infrastructureEndpoints...) {
		if ip, err := netip.ParseAddr(host); err == nil {
			ip = ip.Unmap()
			denied = append(denied, netip.PrefixFrom(ip, ip.BitLen()))
		} else if host != "" {
			protected[canonicalHost(host)] = true
		}
	}
	return egressPolicy{allowed, denied, ports, config.AllowHTTP, protected, endpoints}, nil
}

func canonicalHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

func delimited(value string) []string {
	return strings.FieldsFunc(value, func(c rune) bool { return c == ',' || c == ' ' || c == '\t' || c == '\n' })
}

func parseCIDRs(value string) ([]netip.Prefix, error) {
	var result []netip.Prefix
	for _, raw := range delimited(value) {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix.Addr().Is4In6() || prefix.Bits() < 1 || prefix != prefix.Masked() {
			return nil, errEgressDenied
		}
		result = append(result, prefix)
	}
	return result, nil
}

func (p egressPolicy) upstreamCIDRs(spec contract.Upstream) ([]netip.Prefix, error) {
	if spec.Scheme == "http" && !p.allowHTTP || !p.ports[spec.Port] || p.protectedHosts[canonicalHost(spec.Host)] {
		return nil, errEgressDenied
	}
	cidrs, err := parseCIDRs(strings.Join(spec.AllowCIDRs, ","))
	if err != nil || len(cidrs) == 0 {
		return nil, errEgressDenied
	}
	for _, prefix := range cidrs {
		narrowed := false
		for _, allowed := range p.allowed {
			if allowed.Bits() <= prefix.Bits() && allowed.Contains(prefix.Addr()) {
				narrowed = true
				break
			}
		}
		if !narrowed {
			return nil, errEgressDenied
		}
	}
	if literal, err := netip.ParseAddr(spec.Host); err == nil && !p.eligibleAddress(literal, cidrs) {
		return nil, errEgressDenied
	}
	return cidrs, nil
}

func (p egressPolicy) eligibleAddress(address netip.Addr, upstream []netip.Prefix) bool {
	address = address.Unmap()
	if !address.IsGlobalUnicast() || address.Zone() != "" {
		return false
	}
	for _, prefix := range reservedNetworks {
		if prefix.Contains(address) {
			return false
		}
	}
	for _, prefix := range p.denied {
		if prefix.Contains(address) {
			return false
		}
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
	dialer := &net.Dialer{Timeout: upstreamDialTimeout, KeepAlive: upstreamKeepAlive}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, authority string) (net.Conn, error) {
			if authority != origin.Host || network != "tcp" {
				return nil, errEgressDenied
			}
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

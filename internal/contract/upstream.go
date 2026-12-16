package contract

import (
	"errors"
	"net/netip"
	"regexp"
	"strings"
)

type Upstream struct {
	Authentication    UpstreamAuthentication `json:"authentication"`
	CallerIdentity    CallerIdentity         `json:"caller_identity"`
	ClientTLS         *ClientTLS             `json:"client_tls,omitempty"`
	Governance        *GovernanceLimits      `json:"governance,omitempty"`
	Revision          string                 `json:"revision"`
	ID                string                 `json:"id"`
	Name              string                 `json:"name"`
	Identifier        string                 `json:"identifier"`
	Description       string                 `json:"description"`
	Scheme            string                 `json:"scheme"`
	Host              string                 `json:"host"`
	Port              int                    `json:"port"`
	AllowCIDRs        []string               `json:"allow_cidrs"`
	TimeoutMS         int                    `json:"timeout_ms"`
	HealthPath        string                 `json:"health_path"`
	BreakerFailures   int                    `json:"breaker_failures"`
	BreakerCooldownMS int                    `json:"breaker_cooldown_ms"`
}

var (
	uuidPattern        = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	upstreamIdentifier = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	dnsLabel           = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

func UpstreamIdentifier(value string) bool { return upstreamIdentifier.MatchString(value) }

func (u Upstream) Validate() error {
	if err := u.ValidateAuthentication(); err != nil {
		return err
	}
	if err := u.Governance.Validate(); err != nil {
		return err
	}
	if u.ID != "" && !uuidPattern.MatchString(u.ID) {
		return errors.New("invalid upstream ID")
	}
	if strings.TrimSpace(u.Name) == "" || len(u.Name) > 120 || !UpstreamIdentifier(u.Identifier) || len(u.Description) > 4000 {
		return errors.New("invalid upstream name, identifier or description")
	}
	if (u.Scheme != "https" && u.Scheme != "http") || !validUpstreamHost(u.Host) || u.Port < 1 || u.Port > 65535 {
		return errors.New("invalid upstream scheme, host or port")
	}
	if len(u.AllowCIDRs) > 32 {
		return errors.New("provide up to 32 upstream CIDRs")
	}
	for _, raw := range u.AllowCIDRs {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix.Addr().Is4In6() || prefix.Masked().String() != raw {
			return errors.New("invalid upstream CIDR")
		}
	}
	if (u.TimeoutMS != 0 && (u.TimeoutMS < 100 || u.TimeoutMS > 10000)) ||
		u.BreakerFailures < 0 || u.BreakerFailures > 100 ||
		(u.BreakerCooldownMS != 0 && (u.BreakerCooldownMS < 1000 || u.BreakerCooldownMS > 300000)) {
		return errors.New("invalid upstream timeout or circuit breaker settings")
	}
	if u.HealthPath == "" {
		return nil
	}
	pieces, err := pattern(u.HealthPath)
	if err != nil {
		return errors.New("invalid health check path")
	}
	for _, piece := range pieces {
		if strings.ContainsAny(piece, "{}") {
			return errors.New("health check path must be literal")
		}
	}
	return nil
}

func validUpstreamHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && !ip.Is4In6() && ip.String() == host
	}
	if len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

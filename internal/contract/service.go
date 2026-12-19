package contract

import (
	"errors"
	"net/netip"
	"regexp"
	"strings"
)

type ServiceNode struct {
	Host   string `json:"host" jsonschema:"Lowercase DNS name or canonical IP address without brackets"`
	Port   int    `json:"port" jsonschema:"1 to 65535"`
	Weight int    `json:"weight" jsonschema:"1 to 100"`
	Role   string `json:"role" jsonschema:"primary, backup or disabled"`
}

type Service struct {
	Authentication     ServiceAuthentication `json:"authentication"`
	CallerIdentity     CallerIdentity         `json:"caller_identity"`
	ClientTLS          *ClientTLS             `json:"client_tls,omitempty"`
	Governance         *GovernanceLimits      `json:"governance,omitempty"`
	Revision           string                 `json:"revision"`
	ID                 string                 `json:"id"`
	Identifier         string                 `json:"identifier"`
	Scheme             string                 `json:"scheme"`
	Nodes              []ServiceNode         `json:"nodes"`
	Balance            string                 `json:"balance"`
	HealthIntervalMS   int                    `json:"health_interval_ms"`
	HealthTimeoutMS    int                    `json:"health_timeout_ms"`
	UnhealthyThreshold int                    `json:"unhealthy_threshold"`
	HealthyThreshold   int                    `json:"healthy_threshold"`
	AllowCIDRs         []string               `json:"allow_cidrs"`
	HealthPath         string                 `json:"health_path"`
	BreakerFailures    int                    `json:"breaker_failures"`
	BreakerCooldownMS  int                    `json:"breaker_cooldown_ms"`
}

var (
	uuidPattern        = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	serviceIdentifier = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	dnsLabel           = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

func ServiceIdentifier(value string) bool { return serviceIdentifier.MatchString(value) }

func (u Service) Validate() error {
	if err := u.ValidateAuthentication(); err != nil {
		return err
	}
	if err := u.Governance.Validate(); err != nil {
		return err
	}
	if u.ID != "" && !uuidPattern.MatchString(u.ID) {
		return errors.New("invalid service ID")
	}
	if !ServiceIdentifier(u.Identifier) {
		return errors.New("invalid service identifier")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("invalid service scheme")
	}
	if u.Balance != "weighted_round_robin" && u.Balance != "least_connections" {
		return errors.New("invalid service balancing strategy")
	}
	if u.HealthIntervalMS < 1000 || u.HealthIntervalMS > 300000 || u.HealthTimeoutMS < 100 || u.HealthTimeoutMS > 10000 || u.HealthTimeoutMS > u.HealthIntervalMS ||
		u.UnhealthyThreshold < 1 || u.UnhealthyThreshold > 100 || u.HealthyThreshold < 1 || u.HealthyThreshold > 100 {
		return errors.New("invalid service health check settings")
	}
	if len(u.Nodes) < 1 || len(u.Nodes) > 32 {
		return errors.New("provide between 1 and 32 service nodes")
	}
	type endpoint struct {
		host string
		port int
	}
	seen := make(map[endpoint]bool, len(u.Nodes))
	primary := false
	for _, node := range u.Nodes {
		if !validServiceHost(node.Host) || node.Port < 1 || node.Port > 65535 || node.Weight < 1 || node.Weight > 100 {
			return errors.New("invalid service node host, port or weight")
		}
		switch node.Role {
		case "primary":
			primary = true
		case "backup", "disabled":
		default:
			return errors.New("invalid service node role")
		}
		key := endpoint{node.Host, node.Port}
		if seen[key] {
			return errors.New("duplicate service node address")
		}
		seen[key] = true
	}
	if !primary {
		return errors.New("at least one primary service node is required")
	}
	if len(u.AllowCIDRs) > 32 {
		return errors.New("provide up to 32 service CIDRs")
	}
	for _, raw := range u.AllowCIDRs {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix.Addr().Is4In6() || prefix.Masked().String() != raw {
			return errors.New("invalid service CIDR")
		}
	}
	if u.BreakerFailures < 0 || u.BreakerFailures > 100 ||
		(u.BreakerCooldownMS != 0 && (u.BreakerCooldownMS < 1000 || u.BreakerCooldownMS > 300000)) {
		return errors.New("invalid service circuit breaker settings")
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

func validServiceHost(host string) bool {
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

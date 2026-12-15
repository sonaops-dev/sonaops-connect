package platform

import (
	"net/netip"
	"os"
)

func ManagementOrigin() string {
	value := os.Getenv("MANAGEMENT_ORIGIN")
	if value == "" {
		return ""
	}
	return Origin(value).String()
}

func ManagementSourceAllowed(cidrList []string, remote string) bool {
	if len(cidrList) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(remote)
	if err != nil {
		return false
	}
	for _, raw := range cidrList {
		prefix, err := netip.ParsePrefix(raw)
		if err == nil && prefix.Contains(addr.Unmap()) {
			return true
		}
	}
	return false
}

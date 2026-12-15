package platform

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestIDTrustsOnlyOneCanonicalUUIDFromProxy(t *testing.T) {
	configuredNetworks := proxyNetworks
	proxyNetworks = parseProxyNetworks("192.0.2.10/32 2001:db8::a/128")
	t.Cleanup(func() { proxyNetworks = configuredNetworks })

	const edgeID = "cc2743d4-bb91-4b96-9d75-0de6030868ca"
	for _, test := range []struct {
		name string
		peer string
		ids  []string
		keep bool
	}{
		{"Trusted IPv4 peer", "192.0.2.10:8010", []string{edgeID}, true},
		{"Trusted IPv6 peer", "[2001:db8::a]:8010", []string{edgeID}, true},
		{"Untrusted peer", "192.0.2.11:8010", []string{edgeID}, false},
		{"Malformed peer", "192.0.2.10", []string{edgeID}, false},
		{"Missing header", "192.0.2.10:8010", nil, false},
		{"Duplicate header", "192.0.2.10:8010", []string{edgeID, edgeID}, false},
		{"Combined duplicate header", "192.0.2.10:8010", []string{edgeID + ", " + edgeID}, false},
		{"Uppercase value", "192.0.2.10:8010", []string{strings.ToUpper(edgeID)}, false},
		{"Invalid version", "192.0.2.10:8010", []string{"cc2743d4-bb91-7b96-9d75-0de6030868ca"}, false},
		{"Invalid variant", "192.0.2.10:8010", []string{"cc2743d4-bb91-4b96-7d75-0de6030868ca"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			request.RemoteAddr = test.peer
			request.Header.Set("X-Real-IP", "192.0.2.10")
			for _, value := range test.ids {
				request.Header.Add("X-Request-ID", value)
			}

			id := RequestID(request)
			if (id == edgeID) != test.keep {
				t.Fatalf("RequestID() = %q, keep proxy ID = %t", id, test.keep)
			}
			for _, supplied := range test.ids {
				if !test.keep && id == supplied {
					t.Fatalf("RequestID() reused rejected ID %q", id)
				}
			}
			parsed, ok := ParseUUID(id)
			if !ok || parsed.Bytes[6]>>4 != 4 || parsed.Bytes[8]>>6 != 2 {
				t.Fatalf("RequestID() = %q, expected a canonical UUIDv4", id)
			}
		})
	}
}

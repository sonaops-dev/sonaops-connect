package platform

import (
	"net"
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"
)

func UUID() string {
	var data [16]byte
	copy(data[:], randBytes(16))
	data[6] = data[6]&0x0f | 0x40
	data[8] = data[8]&0x3f | 0x80
	return pgtype.UUID{Bytes: data, Valid: true}.String()
}

func ParseUUID(s string) (pgtype.UUID, bool) {
	var v pgtype.UUID
	err := v.Scan(s)
	return v, err == nil && v.Valid && len(s) == 36 && v.String() == s
}

func IsUUID(s string) bool {
	_, ok := ParseUUID(s)
	return ok
}

// RequestID accepts a canonical UUIDv4 supplied by a trusted proxy's TCP connection.
func RequestID(r *http.Request) string {
	values := r.Header.Values("X-Request-ID")
	if len(values) == 1 {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if peer := net.ParseIP(host); peer != nil && TrustedProxy(peer) {
			id, ok := ParseUUID(values[0])
			if ok && id.Bytes[6]>>4 == 4 && id.Bytes[8]>>6 == 2 {
				return values[0]
			}
		}
	}
	return UUID()
}

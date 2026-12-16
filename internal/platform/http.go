package platform

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func Secret() string { return base64.RawURLEncoding.EncodeToString(randBytes(32)) }

func randBytes(n int) []byte {
	v := make([]byte, n)
	if _, err := rand.Read(v); err != nil {
		panic(err)
	}
	return v
}

func Digest(s string) []byte {
	d := sha256.Sum256([]byte(s))
	return d[:]
}

func Env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func Required(key string) string {
	v := os.Getenv(key)
	if v == "" {
		slog.Error("required setting missing", "name", key)
		os.Exit(1)
	}
	return v
}

func Origin(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" ||
		u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "127.0.0.1")) {
		slog.Error("invalid deployment origin")
		os.Exit(1)
	}
	return u
}

// BrowserCookieName scopes loopback cookies to their origin port because browsers
// share cookies across all ports on the same host.
func BrowserCookieName(origin, name string) string {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" {
		return "__Host-" + name
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	return name + "_" + port
}

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Debug("response write incomplete", "error", err)
	}
}

func Problem(w http.ResponseWriter, status int, message string) {
	JSON(w, status, map[string]string{"message": message})
}

func ProblemCode(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, map[string]string{"code": code, "message": message})
}

func ReadJSON(w http.ResponseWriter, r *http.Request, value any, max int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return errors.New("body must contain one JSON value")
	}
	return nil
}

func Router() *chi.Mux {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			next.ServeHTTP(w, r)
		})
	})
	return r
}

func SameOrigin(r *http.Request, origin string) bool {
	return r.Header.Get("Origin") == origin
}

func RemoteIP(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if peer := net.ParseIP(host); peer != nil && TrustedProxy(peer) {
		if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
			return ip.String()
		}
	}
	return host
}

var proxyNetworks = parseProxyNetworks(os.Getenv("TRUSTED_PROXIES"))

func parseProxyNetworks(value string) []*net.IPNet {
	var networks []*net.IPNet
	for _, v := range strings.Fields(value) {
		_, network, err := net.ParseCIDR(v)
		if err != nil || v == "0.0.0.0/0" || v == "::/0" {
			slog.Error("invalid TRUSTED_PROXIES")
			os.Exit(1)
		}
		networks = append(networks, network)
	}
	return networks
}

func TrustedProxy(ip net.IP) bool {
	for _, network := range proxyNetworks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

type Resources struct {
	DB    *pgxpool.Pool
	Redis *redis.Client
}

func Open(ctx context.Context) *Resources {
	dbConfig, err := pgxpool.ParseConfig(Required("DATABASE_URL"))
	if err != nil {
		slog.Error("invalid database configuration")
		os.Exit(1)
	}
	dbConfig.MaxConns = 12
	dbConfig.ConnConfig.RuntimeParams["statement_timeout"] = "5000"
	pool, err := pgxpool.NewWithConfig(ctx, dbConfig)
	if err != nil {
		slog.Error("could not initialize database pool")
		os.Exit(1)
	}
	redisConfig, err := redis.ParseURL(Required("REDIS_URL"))
	if err != nil {
		slog.Error("invalid Redis configuration")
		os.Exit(1)
	}
	redisConfig.MaxRetries = -1
	redisConfig.DialTimeout = time.Second
	redisConfig.ReadTimeout = time.Second
	redisConfig.WriteTimeout = time.Second
	return &Resources{DB: pool, Redis: redis.NewClient(redisConfig)}
}

func (r *Resources) Ready(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
	defer cancel()
	if r.DB.Ping(ctx) != nil || r.Redis.Ping(ctx).Err() != nil {
		Problem(w, 503, "Service unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *Resources) Close() {
	r.DB.Close()
	_ = r.Redis.Close()
}

func Run(address string, makeHandler func(context.Context) http.Handler) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	handler := &handlerDrain{next: makeHandler(ctx)}
	server := &http.Server{
		Addr: address, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 35 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	stopped := make(chan error, 1)
	go func() { stopped <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
		if err := shutdownAndDrain(server, handler, 12*time.Second, 3*time.Second); err != nil {
			slog.Error("HTTP handlers did not finish during shutdown", "error", err)
			os.Exit(1)
		}
	case err := <-stopped:
		if errors.Is(err, http.ErrServerClosed) {
			if drainErr := shutdownAndDrain(server, handler, 12*time.Second, 3*time.Second); drainErr != nil {
				slog.Error("HTTP handlers did not finish during shutdown", "error", drainErr)
				os.Exit(1)
			}
		}
		if !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server stopped", "error", err)
			os.Exit(1)
		}
	}
}

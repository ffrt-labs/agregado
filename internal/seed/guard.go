package seed

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// CheckLocal refuses a seed that could touch anything but this machine: a
// database that is not on loopback, an Agregado that is not local, a model
// route that is not the fake provider, or a Langfuse or Miniflux the server
// would call off the machine. getenv reads the .env the local server was
// started with (the Makefile exports it to both).
func CheckLocal(getenv func(string) string) error {
	if host := getenv("DATABASE_HOST"); host != "" && !isLoopback(host) {
		return fmt.Errorf("DATABASE_HOST is %q; seed runs only against a local database (localhost, 127.0.0.1 or ::1)", host)
	}
	if raw := BaseURL(getenv); !isLoopbackURL(raw) {
		return fmt.Errorf("SEED_BASE_URL is %q; seed posts only to a local Agregado", raw)
	}
	if err := fakeRoutes("AI_MODEL", getenv("AI_MODEL")); err != nil {
		return err
	}
	if err := fakeRoutes("AI_EMBEDDING_MODEL", getenv("AI_EMBEDDING_MODEL")); err != nil {
		return err
	}
	if overrides := strings.TrimSpace(getenv("AI_OPERATION_MODELS")); overrides != "" {
		for _, pair := range strings.Split(overrides, ";") {
			_, route, _ := strings.Cut(pair, "=")
			if err := fakeRoutes("AI_OPERATION_MODELS", route); err != nil {
				return err
			}
		}
	}
	// Agregado traces only when all three Langfuse variables are set, and
	// reads Miniflux only with both its URL and its key.
	if raw := getenv("LANGFUSE_BASE_URL"); raw != "" && getenv("LANGFUSE_PUBLIC_KEY") != "" && getenv("LANGFUSE_SECRET_KEY") != "" && !isLoopbackURL(raw) {
		return fmt.Errorf("LANGFUSE_BASE_URL is %q; traces would leave the machine, so blank the Langfuse keys or point it at a local Langfuse", raw)
	}
	if raw := getenv("MINIFLUX_URL"); raw != "" && getenv("AGREGADO_MINIFLUX_API_KEY") != "" && !isLoopbackURL(raw) {
		return fmt.Errorf("MINIFLUX_URL is %q; Write-ups would read from it, so blank AGREGADO_MINIFLUX_API_KEY or use a local Miniflux", raw)
	}
	return nil
}

// BaseURL is the local Agregado the seed posts to: SEED_BASE_URL, else
// http://localhost:$HTTP_PORT.
func BaseURL(getenv func(string) string) string {
	if raw := strings.TrimRight(getenv("SEED_BASE_URL"), "/"); raw != "" {
		return raw
	}
	port := getenv("HTTP_PORT")
	if port == "" {
		port = "8080"
	}
	return "http://localhost:" + port
}

// fakeRoutes checks that every alternative of a route is the fake provider.
// A blank route is Workers AI's default model.
func fakeRoutes(name, route string) error {
	for _, alt := range strings.Split(route, "|") {
		if !strings.HasPrefix(strings.TrimSpace(alt), "fake:") {
			return fmt.Errorf("%s routes to %q; seed runs only on the fake provider (AI_MODEL=fake:chat, AI_EMBEDDING_MODEL=fake:embed)", name, strings.TrimSpace(route))
		}
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && isLoopback(u.Hostname())
}

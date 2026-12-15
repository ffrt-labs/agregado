package seed

import (
	"testing"

	"github.com/joho/godotenv"
)

// make dev-safe (#272) boots and seeds from dev-safe.env alone, so the seed's
// guard must accept it, and no credential or address of a real service may
// be in it.
func TestDevSafeEnvIsLocalAndCarriesNoCredentials(t *testing.T) {
	env, err := godotenv.Read("../../dev-safe.env")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckLocal(func(k string) string { return env[k] }); err != nil {
		t.Errorf("seed refuses dev-safe.env: %v", err)
	}
	for _, name := range []string{
		"CLOUDFLARE_ACCOUNT_ID", "CLOUDFLARE_API_TOKEN", "OPENROUTER_API_KEY", "ANTHROPIC_API_KEY",
		"OPENAI_BASE_URL", "OPENAI_API_KEY",
		"LANGFUSE_BASE_URL", "LANGFUSE_PUBLIC_KEY", "LANGFUSE_SECRET_KEY",
		"MINIFLUX_URL", "AGREGADO_MINIFLUX_API_KEY", "BRIDGE_ORIGIN",
		"KARAKEEP_ADDRESS", "KARAKEEP_API_KEY",
	} {
		if v, ok := env[name]; !ok || v != "" {
			t.Errorf("dev-safe.env: %s must be present and blank, is %q (present %v)", name, v, ok)
		}
	}
}

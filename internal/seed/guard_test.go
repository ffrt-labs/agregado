package seed

import (
	"strings"
	"testing"
)

// localEnv is a .env for the local stack on the fake provider.
func localEnv(overrides map[string]string) func(string) string {
	env := map[string]string{
		"DATABASE_HOST":      "localhost",
		"HTTP_PORT":          "8080",
		"AI_MODEL":           "fake:chat",
		"AI_EMBEDDING_MODEL": "fake:embed",
	}
	for k, v := range overrides {
		env[k] = v
	}
	return func(k string) string { return env[k] }
}

func TestCheckLocalAcceptsTheLocalStackOnTheFake(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"defaults":           {},
		"loopback ip":        {"DATABASE_HOST": "127.0.0.1"},
		"blank host":         {"DATABASE_HOST": ""},
		"ipv6 loopback":      {"DATABASE_HOST": "::1"},
		"fake overrides":     {"AI_OPERATION_MODELS": "write_up=fake:x;digest_select=fake:y|fake:z"},
		"local langfuse":     {"LANGFUSE_BASE_URL": "http://localhost:3000", "LANGFUSE_PUBLIC_KEY": "pk", "LANGFUSE_SECRET_KEY": "sk"},
		"unused miniflux":    {"MINIFLUX_URL": "https://reader.example.com"},
		"langfuse half set":  {"LANGFUSE_BASE_URL": "https://cloud.langfuse.com"},
		"local seed address": {"SEED_BASE_URL": "http://127.0.0.1:9090"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := CheckLocal(localEnv(env)); err != nil {
				t.Errorf("CheckLocal = %v; want nil", err)
			}
		})
	}
}

func TestCheckLocalRefusesAnythingThatLeavesTheMachine(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"remote database":         {map[string]string{"DATABASE_HOST": "db.example.com"}, "DATABASE_HOST"},
		"lan database":            {map[string]string{"DATABASE_HOST": "192.168.1.20"}, "DATABASE_HOST"},
		"compose service name":    {map[string]string{"DATABASE_HOST": "db"}, "DATABASE_HOST"},
		"workers ai default":      {map[string]string{"AI_MODEL": ""}, "AI_MODEL"},
		"bare workers ai model":   {map[string]string{"AI_MODEL": "@cf/google/gemma-4-26b-a4b-it"}, "AI_MODEL"},
		"real fallback":           {map[string]string{"AI_MODEL": "fake:chat|openrouter:x"}, "AI_MODEL"},
		"real embedding":          {map[string]string{"AI_EMBEDDING_MODEL": "cloudflare:@cf/baai/bge-m3"}, "AI_EMBEDDING_MODEL"},
		"real operation override": {map[string]string{"AI_OPERATION_MODELS": "write_up=fake:x;story_match=anthropic:claude"}, "AI_OPERATION_MODELS"},
		"remote langfuse":         {map[string]string{"LANGFUSE_BASE_URL": "https://cloud.langfuse.com", "LANGFUSE_PUBLIC_KEY": "pk", "LANGFUSE_SECRET_KEY": "sk"}, "LANGFUSE_BASE_URL"},
		"remote miniflux":         {map[string]string{"MINIFLUX_URL": "https://reader.example.com", "AGREGADO_MINIFLUX_API_KEY": "k"}, "MINIFLUX_URL"},
		"remote agregado":         {map[string]string{"SEED_BASE_URL": "https://agregado.tailnet.ts.net"}, "SEED_BASE_URL"},
	} {
		t.Run(name, func(t *testing.T) {
			err := CheckLocal(localEnv(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("CheckLocal = %v; want a refusal naming %s", err, tc.want)
			}
		})
	}
}

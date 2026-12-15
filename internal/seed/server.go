package seed

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// CheckServer refuses to seed an Agregado that is not dev-safe. CheckLocal
// reads only the seed's own env, which a prod .env with fake AI_* overrides
// would pass while the server it posts to runs on real models; so the server
// itself must say so: its /health carries "dev_safe": true only when it was
// started with DEV_SAFE=true and every model route is the fake provider.
func CheckServer(client *http.Client, base string) error {
	resp, err := client.Get(base + "/health")
	if err != nil {
		return fmt.Errorf("no Agregado at %s (start one with `make dev-safe`): %w", base, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var health struct {
		DevSafe bool `json:"dev_safe"`
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the Agregado at %s answered /health with %s; seed posts only to a healthy dev-safe Agregado", base, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil || !health.DevSafe {
		return fmt.Errorf("the Agregado at %s is not dev-safe (its /health has no \"dev_safe\": true); seed posts only to an Agregado started with DEV_SAFE=true and every model route fake:, as `make dev-safe` does", base)
	}
	return nil
}

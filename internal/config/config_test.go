package config

import (
	"testing"
	"time"
)

// Karakeep is optional (#309). Compose and the deploy pass an unset variable
// as a blank one, so blank must boot too.
func TestLoad_BootsWithKarakeepBlank(t *testing.T) {
	for name, value := range map[string]string{
		"DATABASE_USER": "u", "DATABASE_PASSWORD": "p", "DATABASE_DB": "d", "ENRICHMENT_SECRET": "s",
		"KARAKEEP_ADDRESS": "", "KARAKEEP_API_KEY": "", "KARAKEEP_TIMEOUT": "",
	} {
		t.Setenv(name, value)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := (Karakeep{Timeout: 10 * time.Second}); cfg.Karakeep != want {
		t.Errorf("Karakeep = %+v, want %+v", cfg.Karakeep, want)
	}
}

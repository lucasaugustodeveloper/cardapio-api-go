package main

import (
	"errors"
	"testing"
)

func TestLoadProvisionConfigDisablesProductionBeforeDatabaseAccess(t *testing.T) {
	_, err := loadProvisionConfig(func(key string) string {
		if key == "NODE_ENV" {
			return " Production "
		}
		return ""
	})
	if !errors.Is(err, ErrProvisioningDisabled) {
		t.Fatalf("loadProvisionConfig(production) error = %v, want ErrProvisioningDisabled", err)
	}
}

func TestLoadProvisionConfigRequiresDatabaseURL(t *testing.T) {
	_, err := loadProvisionConfig(func(string) string { return "" })
	if !errors.Is(err, ErrDatabaseURLRequired) {
		t.Fatalf("loadProvisionConfig(without database) error = %v, want ErrDatabaseURLRequired", err)
	}
}

func TestLoadProvisionConfigTrimsDatabaseURLAndPreservesOwnerCredentials(t *testing.T) {
	values := map[string]string{
		"NODE_ENV":       "development",
		"DATABASE_URL":   "  postgres://user:pass@localhost:5432/cardapio  ",
		"OWNER_NAME":     " Local Owner ",
		"OWNER_EMAIL":    " owner@example.test ",
		"OWNER_PASSWORD": " password-value ",
	}
	cfg, err := loadProvisionConfig(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("loadProvisionConfig() error = %v", err)
	}
	if cfg.DatabaseURL != "postgres://user:pass@localhost:5432/cardapio" || cfg.Name != values["OWNER_NAME"] || cfg.Email != values["OWNER_EMAIL"] || cfg.Password != values["OWNER_PASSWORD"] {
		t.Fatalf("loadProvisionConfig() = %+v", cfg)
	}
}

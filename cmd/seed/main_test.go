package main

import (
	"errors"
	"testing"
)

func TestLoadSeedConfigRefusesProduction(t *testing.T) {
	_, err := loadSeedConfig(func(key string) string {
		if key == "NODE_ENV" {
			return " Production "
		}
		return ""
	})
	if !errors.Is(err, errSeedDisabled) {
		t.Fatalf("loadSeedConfig(production) error = %v, want errSeedDisabled", err)
	}
}

func TestLoadSeedConfigRefusesNonDevelopmentEnvironment(t *testing.T) {
	_, err := loadSeedConfig(func(key string) string {
		if key == "NODE_ENV" {
			return "staging"
		}
		return "DATABASE_URL"
	})
	if !errors.Is(err, errSeedDisabled) {
		t.Fatalf("loadSeedConfig(staging) error = %v, want errSeedDisabled", err)
	}
}

func TestLoadSeedConfigRequiresDatabaseURL(t *testing.T) {
	_, err := loadSeedConfig(func(string) string { return "" })
	if !errors.Is(err, errDatabaseURLRequired) {
		t.Fatalf("loadSeedConfig(without database) error = %v, want errDatabaseURLRequired", err)
	}
}

func TestLoadSeedConfigUsesLocalEnvironmentByDefault(t *testing.T) {
	values := map[string]string{"DATABASE_URL": " postgres://user:pass@localhost:5432/cardapio "}
	cfg, err := loadSeedConfig(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("loadSeedConfig() error = %v", err)
	}
	if cfg.DatabaseURL != "postgres://user:pass@localhost:5432/cardapio" || cfg.Environment != "development" {
		t.Fatalf("loadSeedConfig() = %+v, want trimmed URL and development default", cfg)
	}
}

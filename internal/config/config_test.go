package config

import (
	"strconv"
	"strings"
	"testing"
)

func TestLoadAppliesLocalDefaults(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL": "postgres://postgres:postgres@localhost:5439/cardapio?sslmode=disable",
		"JWT_SECRET":   strings.Repeat("s", 32),
	}

	got, err := Load(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.Port != 3035 {
		t.Errorf("Port = %d, want 3035", got.Port)
	}
	if got.Environment != "development" {
		t.Errorf("Environment = %q, want development", got.Environment)
	}
	if len(got.CORSOrigins) != 1 || got.CORSOrigins[0] != "http://localhost:5173" {
		t.Errorf("CORSOrigins = %#v, want local frontend origin", got.CORSOrigins)
	}
	if got.AuthCookieSameSite != "strict" {
		t.Errorf("AuthCookieSameSite = %q, want strict", got.AuthCookieSameSite)
	}
}

func TestLoadRejectsInvalidConfiguration(t *testing.T) {
	valid := map[string]string{
		"DATABASE_URL": "postgres://postgres:postgres@localhost:5439/cardapio?sslmode=disable",
		"JWT_SECRET":   strings.Repeat("s", 32),
		"PORT":         "3035",
		"NODE_ENV":     "development",
	}
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "missing database url", key: "DATABASE_URL", value: ""},
		{name: "malformed database url", key: "DATABASE_URL", value: "not-a-url"},
		{name: "missing jwt secret", key: "JWT_SECRET", value: ""},
		{name: "short jwt secret", key: "JWT_SECRET", value: strings.Repeat("s", 31)},
		{name: "non-numeric port", key: "PORT", value: "three-oh-three-five"},
		{name: "zero port", key: "PORT", value: "0"},
		{name: "port too high", key: "PORT", value: "65536"},
		{name: "unknown environment", key: "NODE_ENV", value: "preview"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := make(map[string]string, len(valid))
			for key, value := range valid {
				values[key] = value
			}
			values[tt.key] = tt.value

			_, err := Load(func(key string) string { return values[key] })
			if err == nil {
				t.Fatal("Load() error = nil, want invalid configuration error")
			}
			if (values["JWT_SECRET"] != "" && strings.Contains(err.Error(), values["JWT_SECRET"])) || strings.Contains(err.Error(), "postgres:postgres") {
				t.Fatalf("error exposes credentials: %v", err)
			}
		})
	}
}

func TestLoadAcceptsPortBoundariesAndEnvironments(t *testing.T) {
	for _, env := range []string{"development", "test", "staging", "production"} {
		for _, port := range []string{"1", "65535"} {
			t.Run(env+"/"+port, func(t *testing.T) {
				values := map[string]string{
					"DATABASE_URL": "postgres://localhost/cardapio",
					"JWT_SECRET":   strings.Repeat("x", 32),
					"PORT":         port,
					"NODE_ENV":     env,
				}
				if env == "production" {
					values["CORS_ORIGINS"] = "https://menu.example.com"
				}
				got, err := Load(func(key string) string { return values[key] })
				if err != nil {
					t.Fatalf("Load() error = %v", err)
				}
				if got.Port != mustPort(t, port) || got.Environment != env {
					t.Fatalf("Load() = %+v, want port %s and environment %s", got, port, env)
				}
			})
		}
	}
}

func TestLoadParsesCorsOrigins(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL": "postgres://localhost/cardapio",
		"JWT_SECRET":   strings.Repeat("x", 32),
		"CORS_ORIGINS": "http://localhost:5173, https://menu.example.com",
	}

	got, err := Load(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := []string{"http://localhost:5173", "https://menu.example.com"}
	if len(got.CORSOrigins) != len(want) {
		t.Fatalf("CORSOrigins = %#v, want %#v", got.CORSOrigins, want)
	}
	for i := range want {
		if got.CORSOrigins[i] != want[i] {
			t.Errorf("CORSOrigins[%d] = %q, want %q", i, got.CORSOrigins[i], want[i])
		}
	}
}

func TestLoadCanonicalizesOriginsAndRejectsEquivalentDuplicates(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL": "postgres://localhost/cardapio",
		"JWT_SECRET":   strings.Repeat("x", 32),
		"CORS_ORIGINS": "HTTPS://MENU.EXAMPLE.COM:443,http://localhost:80",
	}
	got, err := Load(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := []string{"https://menu.example.com", "http://localhost"}
	for i := range want {
		if got.CORSOrigins[i] != want[i] {
			t.Errorf("CORSOrigins[%d] = %q, want %q", i, got.CORSOrigins[i], want[i])
		}
	}

	values["CORS_ORIGINS"] = "https://menu.example.com,HTTPS://MENU.EXAMPLE.COM:443"
	if _, err := Load(func(key string) string { return values[key] }); err == nil {
		t.Fatal("Load() error = nil, want equivalent duplicate origins rejected")
	}
}

func TestLoadRejectsInvalidCorsOrigins(t *testing.T) {
	for _, origin := range []string{
		"ftp://menu.example.com",
		"https://menu.example.com/",
		"https://menu.example.com/app",
		"https://menu.example.com?mode=app",
		"https://menu.example.com#menu",
		"https://user:password@menu.example.com",
		"https://menu.example.com,https://menu.example.com",
		",https://menu.example.com",
	} {
		t.Run(origin, func(t *testing.T) {
			values := map[string]string{
				"DATABASE_URL": "postgres://localhost/cardapio",
				"JWT_SECRET":   strings.Repeat("x", 32),
				"CORS_ORIGINS": origin,
			}
			if _, err := Load(func(key string) string { return values[key] }); err == nil {
				t.Fatalf("Load(CORS_ORIGINS=%q) error = nil, want validation error", origin)
			}
		})
	}
}

func TestLoadRequiresCorsOriginsInProduction(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL": "postgres://localhost/cardapio",
		"JWT_SECRET":   strings.Repeat("x", 32),
		"NODE_ENV":     "production",
	}
	if _, err := Load(func(key string) string { return values[key] }); err == nil {
		t.Fatal("Load() error = nil, want CORS_ORIGINS requirement in production")
	}
}

func TestLoadValidatesCookieSameSite(t *testing.T) {
	for _, sameSite := range []string{"strict", "lax", "none"} {
		t.Run("development/"+sameSite, func(t *testing.T) {
			values := map[string]string{
				"DATABASE_URL":          "postgres://localhost/cardapio",
				"JWT_SECRET":            strings.Repeat("x", 32),
				"AUTH_COOKIE_SAME_SITE": sameSite,
			}
			if sameSite == "none" {
				values["NODE_ENV"] = "production"
				values["CORS_ORIGINS"] = "https://menu.example.com"
			}
			got, err := Load(func(key string) string { return values[key] })
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got.AuthCookieSameSite != sameSite {
				t.Errorf("AuthCookieSameSite = %q, want %q", got.AuthCookieSameSite, sameSite)
			}
		})
	}

	for _, test := range []struct {
		name    string
		env     string
		origins string
		value   string
	}{
		{name: "unknown value", env: "development", value: "sometimes"},
		{name: "none outside production", env: "development", value: "none"},
		{name: "none with insecure origin", env: "production", origins: "http://menu.example.com", value: "none"},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := map[string]string{
				"DATABASE_URL":          "postgres://localhost/cardapio",
				"JWT_SECRET":            strings.Repeat("x", 32),
				"NODE_ENV":              test.env,
				"AUTH_COOKIE_SAME_SITE": test.value,
				"CORS_ORIGINS":          test.origins,
			}
			if _, err := Load(func(key string) string { return values[key] }); err == nil {
				t.Fatal("Load() error = nil, want cookie SameSite validation error")
			}
		})
	}
}

func mustPort(t *testing.T, value string) int {
	t.Helper()
	port, err := strconv.Atoi(value)
	if err != nil {
		t.Fatal(err)
	}
	return port
}

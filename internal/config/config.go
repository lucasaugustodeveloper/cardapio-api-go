package config

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// Config contains the validated settings required to start the API process.
type Config struct {
	DatabaseURL        string
	JWTSecret          string
	Port               int
	Environment        string
	CORSOrigins        []string
	AuthCookieSameSite string
}

// Load reads and validates the process configuration using getenv.
func Load(getenv func(string) string) (Config, error) {
	if getenv == nil {
		return Config{}, fmt.Errorf("configuration source is required")
	}

	databaseURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if databaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	parsedURL, err := url.Parse(databaseURL)
	if err != nil || (parsedURL.Scheme != "postgres" && parsedURL.Scheme != "postgresql") || parsedURL.Host == "" {
		return Config{}, fmt.Errorf("DATABASE_URL must be a valid PostgreSQL URL")
	}

	jwtSecret := getenv("JWT_SECRET")
	if len([]byte(jwtSecret)) < 32 {
		return Config{}, fmt.Errorf("JWT_SECRET must contain at least 32 bytes")
	}

	port := 3035
	if rawPort := strings.TrimSpace(getenv("PORT")); rawPort != "" {
		port, err = strconv.Atoi(rawPort)
		if err != nil || port < 1 || port > 65535 {
			return Config{}, fmt.Errorf("PORT must be an integer between 1 and 65535")
		}
	}

	environment := strings.ToLower(strings.TrimSpace(getenv("NODE_ENV")))
	if environment == "" {
		environment = "development"
	}
	switch environment {
	case "development", "test", "staging", "production":
	default:
		return Config{}, fmt.Errorf("NODE_ENV must be development, test, staging, or production")
	}

	corsOrigins, err := parseCORSOrigins(getenv("CORS_ORIGINS"), environment)
	if err != nil {
		return Config{}, err
	}

	authCookieSameSite := strings.ToLower(strings.TrimSpace(getenv("AUTH_COOKIE_SAME_SITE")))
	if authCookieSameSite == "" {
		authCookieSameSite = "strict"
	}
	switch authCookieSameSite {
	case "strict", "lax":
	case "none":
		if environment != "production" || !allHTTPS(corsOrigins) {
			return Config{}, fmt.Errorf("AUTH_COOKIE_SAME_SITE=none requires production and HTTPS origins")
		}
	default:
		return Config{}, fmt.Errorf("AUTH_COOKIE_SAME_SITE must be strict, lax, or none")
	}

	return Config{
		DatabaseURL: databaseURL, JWTSecret: jwtSecret, Port: port, Environment: environment,
		CORSOrigins: corsOrigins, AuthCookieSameSite: authCookieSameSite,
	}, nil
}

func parseCORSOrigins(raw, environment string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		if environment == "production" {
			return nil, fmt.Errorf("CORS_ORIGINS is required in production")
		}
		return []string{"http://localhost:5173"}, nil
	}

	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		origin := strings.TrimSpace(part)
		parsedURL, err := url.Parse(origin)
		if err != nil || origin == "" || parsedURL.Opaque != "" || parsedURL.User != nil ||
			(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" ||
			parsedURL.Hostname() == "" || parsedURL.Path != "" || parsedURL.RawPath != "" ||
			parsedURL.RawQuery != "" || parsedURL.ForceQuery || parsedURL.Fragment != "" {
			return nil, fmt.Errorf("CORS_ORIGINS must contain exact HTTP(S) origins")
		}
		canonical := canonicalOrigin(parsedURL)
		if _, duplicate := seen[canonical]; duplicate {
			return nil, fmt.Errorf("CORS_ORIGINS must not contain duplicate origins")
		}
		seen[canonical] = struct{}{}
		origins = append(origins, canonical)
	}
	return origins, nil
}

func canonicalOrigin(parsedURL *url.URL) string {
	scheme := strings.ToLower(parsedURL.Scheme)
	hostname := strings.ToLower(parsedURL.Hostname())
	port := parsedURL.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	host := hostname
	if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	if port != "" {
		host = net.JoinHostPort(hostname, port)
	}
	return scheme + "://" + host
}

func allHTTPS(origins []string) bool {
	for _, origin := range origins {
		if !strings.HasPrefix(strings.ToLower(origin), "https://") {
			return false
		}
	}
	return len(origins) > 0
}

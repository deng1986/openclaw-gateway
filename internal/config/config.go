// Package config loads Gateway configuration from environment variables.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Config holds all Gateway configuration.
type Config struct {
	// Server
	Port int

	// PostgreSQL
	PGHost     string
	PGPort     int
	PGUser     string
	PGPassword string
	PGDatabase string
	PGSSLMode  string

	// Redis
	RedisAddr     string
	RedisPassword string
	RedisDB       int

	// Gateway behavior
	FeatureGatewayEnabled bool

	// OpenClaw instances (comma-separated host:port pairs)
	OpenClawInstances string

	// OpenClawURL is the base URL for the OpenClaw HTTP API (e.g. http://openclaw:18789).
	OpenClawURL string

	// OpenClawGatewayToken is the Bearer token for authenticating with OpenClaw's gateway API.
	OpenClawGatewayToken string

	// Feishu
	FeishuAppID     string
	FeishuAppSecret string

	// Message limits
	maxTokensPerSession int

	// Timeouts
	PGTimeout    time.Duration
	RedisTimeout time.Duration
}

// Load reads configuration from environment variables with sensible defaults.
func Load() (*Config, error) {
	port, _ := strconv.Atoi(getEnv("GATEWAY_PORT", "8080"))
	pgPort, _ := strconv.Atoi(getEnv("PG_PORT", "5432"))
	redisDB, _ := strconv.Atoi(getEnv("REDIS_DB", "0"))

	cfg := &Config{
		Port:                  port,
		PGHost:                getEnv("PG_HOST", "localhost"),
		PGPort:                pgPort,
		PGUser:                getEnv("PG_USER", "gateway"),
		PGPassword:            getEnv("PG_PASSWORD", "gateway"),
		PGDatabase:            getEnv("PG_DATABASE", "gateway"),
		PGSSLMode:             getEnv("PG_SSLMODE", "disable"),
		RedisAddr:             getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:         getEnv("REDIS_PASSWORD", ""),
		RedisDB:               redisDB,
		FeatureGatewayEnabled: getEnv("FEATURE_GATEWAY_ENABLED", "true") == "true",
		OpenClawInstances:     getEnv("OPENCLAW_INSTANCES", "localhost:9000"),
		OpenClawURL:           getEnv("OPENCLAW_URL", "http://localhost:18789"),
		OpenClawGatewayToken:  getEnv("OPENCLAW_GATEWAY_TOKEN", ""),
		FeishuAppID:           getEnv("FEISHU_APP_ID", ""),
		FeishuAppSecret:       getEnv("FEISHU_APP_SECRET", ""),
		maxTokensPerSession:   4000, // ~1000 tokens for 4k context window safety margin
		PGTimeout:             5 * time.Second,
		RedisTimeout:          3 * time.Second,
	}

	// Fallback: read token from OpenClaw config file if not set via env.
	if cfg.OpenClawGatewayToken == "" {
		cfg.OpenClawGatewayToken = readOpenClawGatewayToken()
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func (c *Config) validate() error {
	if c.FeishuAppID == "" {
		return fmt.Errorf("FEISHU_APP_ID must be set")
	}
	if c.FeishuAppSecret == "" {
		return fmt.Errorf("FEISHU_APP_SECRET must be set")
	}
	return nil
}

// MaxTokensPerSession returns the configured maximum token budget for history injection.
func (c *Config) MaxTokensPerSession() int {
	if c.maxTokensPerSession <= 0 {
		return 4000
	}
	return c.maxTokensPerSession
}

// PGDSN returns a PostgreSQL connection string.
func (c *Config) PGDSN() string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.PGHost, c.PGPort, c.PGUser, c.PGPassword, c.PGDatabase, c.PGSSLMode,
	)
}

// readOpenClawGatewayToken reads gateway.auth.token from OpenClaw config file.
// Searches standard locations: $OPENCLAW_CONFIG_DIR/openclaw.json, ~/.openclaw/openclaw.json.
func readOpenClawGatewayToken() string {
	paths := []string{}
	if dir := os.Getenv("OPENCLAW_CONFIG_DIR"); dir != "" {
		paths = append(paths, filepath.Join(dir, "openclaw.json"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".openclaw", "openclaw.json"))
		paths = append(paths, filepath.Join(home, ".openclaw-test", "openclaw.json"))
	}

	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var cfg struct {
			Gateway struct {
				Auth struct {
					Token string `json:"token"`
				} `json:"auth"`
			} `json:"gateway"`
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			continue
		}
		if cfg.Gateway.Auth.Token != "" {
			return cfg.Gateway.Auth.Token
		}
	}
	return ""
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

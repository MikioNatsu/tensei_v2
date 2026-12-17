// Package config loads process settings from the environment (and a local .env
// file in development). Economy numbers (energy, prices, rewards) are NOT here:
// they live in the economy_config table so admins can change them live.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv string // development | production | test
	Port   int

	// SiteURL is the public web origin (cookies, links in bot messages).
	SiteURL     string
	CORSOrigins []string

	DatabaseURL    string
	RedisURL       string
	MigrateOnStart bool

	// JWTSecret signs session tokens and guest cookies.
	JWTSecret string
	// IPHashSalt salts stored IP hashes (raw IPs are never stored).
	IPHashSalt string

	BotToken    string
	BotUsername string
	// BotAPIURL overrides the Bot API origin (a local Bot API server, tests).
	BotAPIURL string
	// OwnerTgIDs get the owner role on first login.
	OwnerTgIDs []int64

	// AniListURL is the AniList GraphQL endpoint the worker reads airing
	// times from. Empty turns the schedule sync off.
	AniListURL string

	// Yuuki is the ai_service that answers the Yuuki Café chat. An empty URL
	// turns the chat off; the key is sent as X-Internal-Key.
	Yuuki YuukiConfig

	S3    S3Config
	Media MediaConfig
	InPay InPayConfig

	ShutdownTimeout time.Duration
}

// InPayConfig is the InPay merchant account. Empty = so'm payments disabled.
type InPayConfig struct {
	MerchantID    string
	MerchantToken string
	WebhookSecret string
	BaseURL       string
}

func (c InPayConfig) Configured() bool { return c.MerchantID != "" && c.MerchantToken != "" }

type S3Config struct {
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
	UseSSL          bool
	PublicURL       string // CDN base, e.g. https://cdn.tensei.uz
}

// MediaConfig is where uploaded videos and their HLS output go when S3 is not
// configured (development): a local directory the API serves at URL.
type MediaConfig struct {
	Dir         string
	URL         string // public base of Dir, e.g. http://localhost:8080/media
	MaxUploadMB int64  // largest source video accepted
}

// Load reads the environment. Call Validate before serving traffic.
func Load() *Config {
	loadDotEnv(".env")
	return &Config{
		AppEnv:         str("APP_ENV", "development"),
		Port:           num("PORT", 8080),
		SiteURL:        strings.TrimRight(str("SITE_URL", "http://localhost:3000"), "/"),
		CORSOrigins:    list(str("CORS_ORIGINS", "http://localhost:3000")),
		DatabaseURL:    str("DATABASE_URL", "postgres://postgres:postgres@127.0.0.1:5432/tensei?sslmode=disable"),
		RedisURL:       str("REDIS_URL", "redis://127.0.0.1:6379/0"),
		MigrateOnStart: str("MIGRATE_ON_START", "true") == "true",
		JWTSecret:      str("JWT_SECRET", ""),
		IPHashSalt:     str("IP_HASH_SALT", ""),
		BotToken:       str("BOT_TOKEN", ""),
		BotUsername:    str("BOT_USERNAME", ""),
		BotAPIURL:      str("BOT_API_URL", ""),
		OwnerTgIDs:     ids(str("OWNER_TG_IDS", "")),
		AniListURL:     str("ANILIST_URL", "https://graphql.anilist.co"),
		Yuuki: YuukiConfig{
			URL:     strings.TrimRight(str("YUUKI_URL", ""), "/"),
			Key:     str("YUUKI_KEY", ""),
			Timeout: dur("YUUKI_TIMEOUT", 60*time.Second),
		},
		ShutdownTimeout: dur("SHUTDOWN_TIMEOUT", 15*time.Second),
		Media: MediaConfig{
			Dir:         str("MEDIA_DIR", "data/media"),
			URL:         strings.TrimRight(str("MEDIA_URL", "http://localhost:8080/media"), "/"),
			MaxUploadMB: int64(num("MEDIA_MAX_UPLOAD_MB", 4096)),
		},
		InPay: InPayConfig{
			MerchantID:    str("INPAY_MERCHANT_ID", ""),
			MerchantToken: str("INPAY_MERCHANT_TOKEN", ""),
			WebhookSecret: str("INPAY_WEBHOOK_SECRET", ""),
			BaseURL:       str("INPAY_BASE_URL", ""),
		},
		S3: S3Config{
			Endpoint:        str("S3_ENDPOINT", ""),
			AccessKeyID:     str("S3_ACCESS_KEY", ""),
			SecretAccessKey: str("S3_SECRET_KEY", ""),
			Bucket:          str("S3_BUCKET", ""),
			UseSSL:          str("S3_USE_SSL", "true") == "true",
			PublicURL:       str("S3_PUBLIC_URL", ""),
		},
	}
}

func (c *Config) IsProduction() bool { return c.AppEnv == "production" }

// SiteOrigins is SITE_URL followed by the other CORS origins: where a buyer
// may be sent back after paying.
func (c *Config) SiteOrigins() []string {
	out := []string{c.SiteURL}
	for _, o := range c.CORSOrigins {
		o = strings.TrimRight(o, "/")
		if o != "" && !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return out
}

// devSecret is used outside production when JWT_SECRET is empty, so local runs work
// without setup. Validate refuses it in production.
const devSecret = "dev-only-secret-do-not-use-in-production!!"

// Validate fills development defaults and reports settings that are unsafe or
// missing for the current environment.
func (c *Config) Validate() error {
	var errs []error
	if c.JWTSecret == "" && !c.IsProduction() {
		c.JWTSecret = devSecret
	}
	if c.IPHashSalt == "" && !c.IsProduction() {
		c.IPHashSalt = "dev-salt"
	}
	if c.IsProduction() {
		if len(c.JWTSecret) < 32 || c.JWTSecret == devSecret {
			errs = append(errs, errors.New("JWT_SECRET must be a random value of at least 32 characters"))
		}
		if c.IPHashSalt == "" {
			errs = append(errs, errors.New("IP_HASH_SALT is required"))
		}
		if c.BotToken == "" {
			errs = append(errs, errors.New("BOT_TOKEN is required (Telegram login)"))
		}
		if !strings.HasPrefix(c.SiteURL, "https://") {
			errs = append(errs, errors.New("SITE_URL must be https in production"))
		}
	}
	if c.Port <= 0 || c.Port > 65535 {
		errs = append(errs, fmt.Errorf("PORT %d is out of range", c.Port))
	}
	return errors.Join(errs...)
}

func str(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func num(key string, def int) int {
	if v, err := strconv.Atoi(str(key, "")); err == nil {
		return v
	}
	return def
}

func dur(key string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(str(key, "")); err == nil {
		return v
	}
	return def
}

func list(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func ids(raw string) []int64 {
	var out []int64
	for _, p := range list(raw) {
		if id, err := strconv.ParseInt(p, 10, 64); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// loadDotEnv sets variables from path that are not already set. Missing file is fine.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if _, set := os.LookupEnv(k); !set {
			_ = os.Setenv(k, strings.Trim(strings.TrimSpace(v), `"'`))
		}
	}
}

// YuukiConfig points at ai_service.
type YuukiConfig struct {
	URL     string
	Key     string
	Timeout time.Duration
}

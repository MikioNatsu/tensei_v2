package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateDevelopmentFillsDefaults(t *testing.T) {
	c := &Config{AppEnv: "development", Port: 8080}
	if err := c.Validate(); err != nil {
		t.Fatalf("dev config should be valid: %v", err)
	}
	if c.JWTSecret == "" || c.IPHashSalt == "" {
		t.Fatal("dev defaults not filled")
	}
}

func TestValidateProductionRejectsUnsafe(t *testing.T) {
	c := &Config{AppEnv: "production", Port: 8080, SiteURL: "http://tensei.uz", JWTSecret: "short"}
	err := c.Validate()
	if err == nil {
		t.Fatal("unsafe production config accepted")
	}
	for _, want := range []string{"JWT_SECRET", "IP_HASH_SALT", "BOT_TOKEN", "SITE_URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}

	ok := &Config{AppEnv: "production", Port: 8080, SiteURL: "https://tensei.uz",
		JWTSecret: strings.Repeat("x", 40), IPHashSalt: "salt", BotToken: "1:abc"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("good production config refused: %v", err)
	}
}

func TestParsers(t *testing.T) {
	if got := ids(" 1, 2 ,x,3 "); len(got) != 3 || got[2] != 3 {
		t.Fatalf("ids: %v", got)
	}
	if got := list("a,, b "); len(got) != 2 || got[1] != "b" {
		t.Fatalf("list: %v", got)
	}
}

func TestLoadDotEnvDoesNotOverride(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte("# c\nTENSEI_T1=\"from-file\"\nTENSEI_T2=file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TENSEI_T2", "from-env")
	loadDotEnv(p)
	t.Cleanup(func() { os.Unsetenv("TENSEI_T1") })
	if os.Getenv("TENSEI_T1") != "from-file" || os.Getenv("TENSEI_T2") != "from-env" {
		t.Fatalf("got %q %q", os.Getenv("TENSEI_T1"), os.Getenv("TENSEI_T2"))
	}
}

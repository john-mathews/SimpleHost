package config

import (
	"bufio"
	"log"
	"os"
	"strings"
)

type Config struct {
	JWTSecret      string
	Port           string
	DatabaseDir    string
	UploadDir      string
	SecureCookies  bool
}

var cfg Config

func Load() Config {
	loadEnvFile(".env")

	cfg = Config{
		JWTSecret:     requiredEnv("JWT_SECRET"),
		Port:          envOrDefault("PORT", "8080"),
		DatabaseDir:   envOrDefault("DATABASE_DIR", "./Database"),
		UploadDir:     envOrDefault("UPLOAD_DIR", "simplehostdata"),
		SecureCookies: envOrDefault("SECURE_COOKIES", "true") == "true",
	}

	return cfg
}

func Get() Config {
	return cfg
}

func requiredEnv(key string) string {
	val := os.Getenv(key)
	if val == "" {
		log.Fatalf("Required environment variable %s is not set", key)
	}
	return val
}

func envOrDefault(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func loadEnvFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return // .env file is optional
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		// Don't override existing env vars
		if os.Getenv(key) == "" {
			os.Setenv(key, val)
		}
	}
}

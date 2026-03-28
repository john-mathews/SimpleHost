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
	ResendAPIKey   string
	AppDomain      string
	FromEmail      string
}

var cfg Config

func Load() Config {
	loadEnvFile(".env")

	cfg = Config{
		JWTSecret:     requiredEnv("JWT_SECRET"),
		Port:          requiredEnv("PORT"),
		DatabaseDir:   requiredEnv("DATABASE_DIR"),
		UploadDir:     requiredEnv("UPLOAD_DIR"),
		SecureCookies: requiredEnv("SECURE_COOKIES") == "true",
		ResendAPIKey:  requiredEnv("RESEND_API_KEY"),
		AppDomain:     requiredEnv("APP_DOMAIN"),
		FromEmail:     requiredEnv("FROM_EMAIL"),
	}

	return cfg
}

func Get() Config {
	return cfg
}

func requiredEnv(key string) string {
	val := os.Getenv(key)
	if val == "" {
		log.Fatalf("Required environment variable %s is not set. Check your .env file.", key)
	}
	return val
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

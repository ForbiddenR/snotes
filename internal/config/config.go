package config

import (
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ForbiddenR/snotes/internal/auth"
	"github.com/ForbiddenR/snotes/internal/httpapi"
)

const (
	sessionDay     = 24 * time.Hour
	maxSessionDays = int(math.MaxInt64 / int(sessionDay))
)

type Config struct {
	ListenAddr  string
	DataDir     string
	FrontendDir string
	Auth        auth.Config
	Http        httpapi.Config
}

func Load() (Config, error) {
	mode := strings.ToLower(envOrDefault("SNOTES_AUTH_TYPE", "password"))
	switch mode {
	case "none", "read_only", "password", "totp":
	default:
		return Config{}, fmt.Errorf(
			"SNOTES_AUTH_TYPE must be none, read_only, password, or totp, got %q",
			mode,
		)
	}

	port, err := intEnv("SNOTES_PORT", 8080, 0, 65535)
	if err != nil {
		return Config{}, err
	}

	sessionDays, err := intEnv("SNOTES_SESSION_EXPIRY_DAYS", 30, 1, maxSessionDays)
	if err != nil {
		return Config{}, err
	}

	quickAccessHide, err := boolEnv("SNOTES_QUICK_ACCESS_HIDE", false)
	if err != nil {
		return Config{}, err
	}

	if !quickAccessHide {
		quickAccessHide, err = boolEnv("SNOTES_HIDE_RECENTLY_MODIFIED", false)
		if err != nil {
			return Config{}, err
		}
	}

	quickAccessSort := envOrDefault("SNOTES_QUICK_ACCESS_SORT", "lastModified")
	switch quickAccessSort {
	case "score", "title", "lastModified":
	default:
		return Config{}, fmt.Errorf(
			"SNOTES_QUICK_ACCESS_SORT must be score, title, or lastMOdified, got %q",
			quickAccessSort,
		)
	}

	quickAccessLimit, err := intEnv("SNOTES_QUICK_ACCESS_LIMIT", 4, 0, math.MaxInt)
	if err != nil {
		return Config{}, err
	}

	return Config{
		ListenAddr: net.JoinHostPort(
			envOrDefault("SNOTES_HOST", "0.0.0.0"),
			strconv.Itoa(port),
		),
		DataDir:     envOrDefault("SNOTES_PATH", "./data"),
		FrontendDir: os.Getenv("SNOTES_WEB_DIR"),
		Auth: auth.Config{
			Mode:       mode,
			Username:   os.Getenv("SNOTES_USERNAME"),
			Password:   os.Getenv("SNOTES_PASSWORD"),
			TOTPKey:    os.Getenv("SNOTES_TOTP_KEY"),
			SigningKey: []byte(os.Getenv("SNOTES_SECRET_KEY")),
			TokenTTL:   time.Duration(sessionDays) * sessionDay,
		},
		Http: httpapi.Config{
			AuthType:         mode,
			PathPrefix:       os.Getenv("SNOTES_PATH_PREFIX"),
			QuickAccessHide:  quickAccessHide,
			QuickAccessTitle: envOrDefault("SNOTES_QUICK_ACCESS_TITLE", "RECENTLY MODIFIED"),
			QuickAccessTerm:  envOrDefault("SNOTES_QUICK_ACCESS_TERM", "*"),
			QuickAccessSort:  quickAccessSort,
			QuickAccessLimit: quickAccessLimit,
		},
	}, nil
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func intEnv(name string, fallback, minValue, maxValue int) (int, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback, nil
	}

	value, err := strconv.Atoi(raw)
	if err != nil || value < minValue || value > maxValue {
		return 0, fmt.Errorf("%s must be an integer between %d and %d", name, minValue, maxValue)
	}

	return value, nil
}

func boolEnv(name string, fallback bool) (bool, error) {
	switch strings.ToLower(os.Getenv(name)) {
	case "":
		return fallback, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("%s must be true or false", name)
	}
}

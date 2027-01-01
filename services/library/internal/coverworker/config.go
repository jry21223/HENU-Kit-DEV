package coverworker

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	CapabilityCoverRender    = "cover.render"
	DefaultHeartbeatInterval = 10 * time.Second
	DefaultPollInterval      = 5 * time.Second
	DefaultLeaseSeconds      = 60
	DefaultRenderTimeout     = 30 * time.Second
	DefaultMaxSourceBytes    = 100 << 20 // 100 MiB
	MaxAllowedSourceBytes    = 256 << 20 // 256 MiB
	DefaultMaxWidth          = 640
	DefaultWebPQuality       = 84
)

// Config holds the isolated, narrow-privilege runtime configuration for one
// remote cover-rendering worker process (for example on jerry-wsl).
type Config struct {
	NodeID            string
	NodeName          string
	ProcessID         string
	ProcessName       string
	Version           string
	Source            string
	SlotsTotal        int
	PlatformCoreURL   string
	HeartbeatToken    string
	LibraryURL        string
	ClientID          string
	KeyID             string
	Secret            string
	HeartbeatInterval time.Duration
	PollInterval      time.Duration
	LeaseSeconds      int
	RenderTimeout     time.Duration
	MaxSourceBytes    int64
	MaxWidth          int
	WebPQuality       int
	WorkDir           string
}

func (c *Config) applyDefaults() {
	if strings.TrimSpace(c.ProcessName) == "" {
		c.ProcessName = "cover-render"
	}
	if strings.TrimSpace(c.Version) == "" {
		c.Version = "cover-worker-v1"
	}
	if strings.TrimSpace(c.Source) == "" {
		c.Source = "wsl-cover-worker"
	}
	if c.SlotsTotal == 0 {
		c.SlotsTotal = 1
	}
	if c.HeartbeatInterval == 0 {
		c.HeartbeatInterval = DefaultHeartbeatInterval
	}
	if c.PollInterval == 0 {
		c.PollInterval = DefaultPollInterval
	}
	if c.LeaseSeconds == 0 {
		c.LeaseSeconds = DefaultLeaseSeconds
	}
	if c.RenderTimeout == 0 {
		c.RenderTimeout = DefaultRenderTimeout
	}
	if c.MaxSourceBytes == 0 {
		c.MaxSourceBytes = DefaultMaxSourceBytes
	}
	if c.MaxWidth == 0 {
		c.MaxWidth = DefaultMaxWidth
	}
	if c.WebPQuality == 0 {
		c.WebPQuality = DefaultWebPQuality
	}
}

// Validate checks every security and operational invariant fail-closed.
func (c *Config) Validate() error {
	c.applyDefaults()
	nodeID, err := uuid.Parse(strings.TrimSpace(c.NodeID))
	if err != nil || nodeID == uuid.Nil {
		return errors.New("COVER_WORKER_NODE_ID must be a valid non-nil UUID")
	}
	c.NodeID = nodeID.String()

	procID, err := uuid.Parse(strings.TrimSpace(c.ProcessID))
	if err != nil || procID == uuid.Nil {
		return errors.New("COVER_WORKER_PROCESS_ID must be a valid non-nil UUID")
	}
	c.ProcessID = procID.String()

	c.NodeName = strings.TrimSpace(c.NodeName)
	c.ProcessName = strings.TrimSpace(c.ProcessName)
	c.Version = strings.TrimSpace(c.Version)
	c.Source = strings.TrimSpace(c.Source)
	if len(c.NodeName) == 0 || len(c.NodeName) > 120 {
		return errors.New("COVER_WORKER_NODE_NAME must be 1..120 characters")
	}
	if len(c.ProcessName) == 0 || len(c.ProcessName) > 120 {
		return errors.New("COVER_WORKER_PROCESS_NAME must be 1..120 characters")
	}
	if len(c.Version) == 0 || len(c.Version) > 120 {
		return errors.New("COVER_WORKER_VERSION must be 1..120 characters")
	}
	if len(c.Source) == 0 || len(c.Source) > 120 {
		return errors.New("COVER_WORKER_SOURCE must be 1..120 characters")
	}
	if c.SlotsTotal < 1 || c.SlotsTotal > 4 {
		return errors.New("COVER_WORKER_SLOTS_TOTAL must be between 1 and 4")
	}

	if err := validateHTTPBaseURL("COVER_WORKER_PLATFORM_CORE_URL", c.PlatformCoreURL); err != nil {
		return err
	}
	if err := validateHTTPBaseURL("COVER_WORKER_LIBRARY_URL", c.LibraryURL); err != nil {
		return err
	}
	c.PlatformCoreURL = strings.TrimRight(strings.TrimSpace(c.PlatformCoreURL), "/")
	c.LibraryURL = strings.TrimRight(strings.TrimSpace(c.LibraryURL), "/")

	if len(c.HeartbeatToken) < 32 || strings.TrimSpace(c.HeartbeatToken) != c.HeartbeatToken {
		return errors.New("COVER_WORKER_HEARTBEAT_TOKEN must be a trimmed 32+ character secret")
	}
	c.ClientID = strings.TrimSpace(c.ClientID)
	c.KeyID = strings.TrimSpace(c.KeyID)
	if c.ClientID == "" || c.KeyID == "" {
		return errors.New("COVER_WORKER_CLIENT_ID and COVER_WORKER_KEY_ID are required")
	}
	if len(c.Secret) < 32 || strings.TrimSpace(c.Secret) != c.Secret {
		return errors.New("COVER_WORKER_SECRET must be a trimmed 32+ character secret")
	}
	if subtle.ConstantTimeCompare([]byte(c.HeartbeatToken), []byte(c.Secret)) == 1 {
		return errors.New("COVER_WORKER_HEARTBEAT_TOKEN and COVER_WORKER_SECRET must be distinct")
	}

	if c.HeartbeatInterval < 3*time.Second || c.HeartbeatInterval > 15*time.Second {
		return errors.New("COVER_WORKER_HEARTBEAT_INTERVAL must be between 3s and 15s")
	}
	if c.PollInterval < 1*time.Second || c.PollInterval > 60*time.Second {
		return errors.New("COVER_WORKER_POLL_INTERVAL must be between 1s and 60s")
	}
	if c.LeaseSeconds < 15 || c.LeaseSeconds > 120 {
		return errors.New("COVER_WORKER_LEASE_SECONDS must be between 15 and 120")
	}
	if c.RenderTimeout < 5*time.Second || c.RenderTimeout > 120*time.Second {
		return errors.New("COVER_WORKER_RENDER_TIMEOUT must be between 5s and 120s")
	}
	if c.MaxSourceBytes < 1<<20 || c.MaxSourceBytes > MaxAllowedSourceBytes {
		return errors.New("COVER_WORKER_MAX_SOURCE_BYTES must be between 1 MiB and 256 MiB")
	}
	if c.MaxWidth < 64 || c.MaxWidth > 1600 {
		return errors.New("COVER_WORKER_MAX_WIDTH must be between 64 and 1600")
	}
	if c.WebPQuality < 50 || c.WebPQuality > 95 {
		return errors.New("COVER_WORKER_WEBP_QUALITY must be between 50 and 95")
	}
	return nil
}

func validateHTTPBaseURL(name, raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("%s is required", name)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%s must be a clean http(s) base URL", name)
	}
	return nil
}

func readSecretEnv(envName, fileEnvName string) (string, error) {
	direct := os.Getenv(envName)
	filePath := strings.TrimSpace(os.Getenv(fileEnvName))
	if direct != "" && filePath != "" {
		return "", fmt.Errorf("configure either %s or %s, not both", envName, fileEnvName)
	}
	if filePath != "" {
		raw, err := os.ReadFile(filePath)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", fileEnvName, err)
		}
		return strings.TrimRight(string(raw), "\r\n"), nil
	}
	return direct, nil
}

// LoadConfigFromEnv loads and validates worker settings from COVER_WORKER_* env vars.
func LoadConfigFromEnv() (Config, error) {
	heartbeatToken, err := readSecretEnv("COVER_WORKER_HEARTBEAT_TOKEN", "COVER_WORKER_HEARTBEAT_TOKEN_FILE")
	if err != nil {
		return Config{}, err
	}
	workerSecret, err := readSecretEnv("COVER_WORKER_SECRET", "COVER_WORKER_SECRET_FILE")
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		NodeID:          os.Getenv("COVER_WORKER_NODE_ID"),
		NodeName:        os.Getenv("COVER_WORKER_NODE_NAME"),
		ProcessID:       os.Getenv("COVER_WORKER_PROCESS_ID"),
		ProcessName:     os.Getenv("COVER_WORKER_PROCESS_NAME"),
		Version:         os.Getenv("COVER_WORKER_VERSION"),
		Source:          os.Getenv("COVER_WORKER_SOURCE"),
		PlatformCoreURL: os.Getenv("COVER_WORKER_PLATFORM_CORE_URL"),
		HeartbeatToken:  heartbeatToken,
		LibraryURL:      os.Getenv("COVER_WORKER_LIBRARY_URL"),
		ClientID:        os.Getenv("COVER_WORKER_CLIENT_ID"),
		KeyID:           os.Getenv("COVER_WORKER_KEY_ID"),
		Secret:          workerSecret,
		WorkDir:         strings.TrimSpace(os.Getenv("COVER_WORKER_WORK_DIR")),
	}
	if v := strings.TrimSpace(os.Getenv("COVER_WORKER_SLOTS_TOTAL")); v != "" {
		n, parseErr := strconv.Atoi(v)
		if parseErr != nil {
			return Config{}, errors.New("COVER_WORKER_SLOTS_TOTAL must be an integer")
		}
		cfg.SlotsTotal = n
	}
	if v := strings.TrimSpace(os.Getenv("COVER_WORKER_HEARTBEAT_INTERVAL")); v != "" {
		d, parseErr := time.ParseDuration(v)
		if parseErr != nil {
			return Config{}, errors.New("COVER_WORKER_HEARTBEAT_INTERVAL must be a valid duration")
		}
		cfg.HeartbeatInterval = d
	}
	if v := strings.TrimSpace(os.Getenv("COVER_WORKER_POLL_INTERVAL")); v != "" {
		d, parseErr := time.ParseDuration(v)
		if parseErr != nil {
			return Config{}, errors.New("COVER_WORKER_POLL_INTERVAL must be a valid duration")
		}
		cfg.PollInterval = d
	}
	if v := strings.TrimSpace(os.Getenv("COVER_WORKER_LEASE_SECONDS")); v != "" {
		n, parseErr := strconv.Atoi(v)
		if parseErr != nil {
			return Config{}, errors.New("COVER_WORKER_LEASE_SECONDS must be an integer")
		}
		cfg.LeaseSeconds = n
	}
	if v := strings.TrimSpace(os.Getenv("COVER_WORKER_RENDER_TIMEOUT")); v != "" {
		d, parseErr := time.ParseDuration(v)
		if parseErr != nil {
			return Config{}, errors.New("COVER_WORKER_RENDER_TIMEOUT must be a valid duration")
		}
		cfg.RenderTimeout = d
	}
	if v := strings.TrimSpace(os.Getenv("COVER_WORKER_MAX_SOURCE_BYTES")); v != "" {
		n, parseErr := strconv.ParseInt(v, 10, 64)
		if parseErr != nil {
			return Config{}, errors.New("COVER_WORKER_MAX_SOURCE_BYTES must be an integer")
		}
		cfg.MaxSourceBytes = n
	}
	if v := strings.TrimSpace(os.Getenv("COVER_WORKER_MAX_WIDTH")); v != "" {
		n, parseErr := strconv.Atoi(v)
		if parseErr != nil {
			return Config{}, errors.New("COVER_WORKER_MAX_WIDTH must be an integer")
		}
		cfg.MaxWidth = n
	}
	if v := strings.TrimSpace(os.Getenv("COVER_WORKER_WEBP_QUALITY")); v != "" {
		n, parseErr := strconv.Atoi(v)
		if parseErr != nil {
			return Config{}, errors.New("COVER_WORKER_WEBP_QUALITY must be an integer")
		}
		cfg.WebPQuality = n
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

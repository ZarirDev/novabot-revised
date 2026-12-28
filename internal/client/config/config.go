// Package config implements the novabot-client configuration.
// Stored as JSON at /etc/novabot/client.json (system) or
// ~/.config/novabot/client.json (user).
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

type Config struct {
	Server     string `json:"server"`
	Port       int    `json:"port"`
	HTTPPort   int    `json:"http_port"`
	NoSync     bool   `json:"no_sync"`
	Quiet      bool   `json:"quiet"`
	BootListen string `json:"boot_listen,omitempty"`
	BootToken  string `json:"boot_token,omitempty"`
}

const SystemConfigPath = "/etc/novabot/client.json"

// UserConfigPath returns the per-user config path following XDG conventions.
func UserConfigPath() string {
	if p := os.Getenv("NOVABOT_CLIENT_CONFIG"); p != "" {
		return p
	}

	if runtime.GOOS == "windows" {
		if appData := os.Getenv("AppData"); appData != "" {
			return filepath.Join(appData, "novabot", "client.json")
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "novabot-client.json"
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "novabot", "client.json")
}

// ResolvePath returns the config path, checking an explicit override,
// then the system config, then the user config.
func ResolvePath(override string) string {
	if override != "" {
		return override
	}
	if runtime.GOOS != "windows" {
		if _, err := os.Stat(SystemConfigPath); err == nil {
			return SystemConfigPath
		}
	}
	return UserConfigPath()
}

// Load reads a JSON config file from path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Save writes the config as indented JSON to path.
func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Validate fills in defaults and checks required fields.
func (c *Config) Validate() error {
	if c.Server == "" {
		return errors.New("server address is required (--server or config file)")
	}
	if c.Port == 0 {
		c.Port = 4000
	}
	if c.HTTPPort == 0 {
		c.HTTPPort = 8080
	}
	if c.BootListen == "" {
		c.BootListen = ":9753"
	}
	if c.BootToken == "" {
		c.BootToken = generateToken()
	}
	return nil
}

func generateToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

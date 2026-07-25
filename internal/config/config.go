package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type Ollama struct {
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
}

type Config struct {
	Host   string `json:"host"`
	Port   int    `json:"port"`
	DB     string `json:"db"`
	Ollama Ollama `json:"ollama"`
}

func Default() Config {
	return Config{
		Host: "127.0.0.1",
		Port: 8080,
		DB:   "data/words.db",
		Ollama: Ollama{
			BaseURL: "http://127.0.0.1:11434",
			Model:   "qwen2.5:7b",
		},
	}
}

func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("read config %s: %w", path, err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (c *Config) applyDefaults() {
	def := Default()
	if strings.TrimSpace(c.Host) == "" {
		c.Host = def.Host
	}
	if c.Port == 0 {
		c.Port = def.Port
	}
	if strings.TrimSpace(c.DB) == "" {
		c.DB = def.DB
	}
	if strings.TrimSpace(c.Ollama.BaseURL) == "" {
		c.Ollama.BaseURL = def.Ollama.BaseURL
	}
	if strings.TrimSpace(c.Ollama.Model) == "" {
		c.Ollama.Model = def.Ollama.Model
	}
}

func (c Config) validate() error {
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("invalid port: %d", c.Port)
	}
	return nil
}

func (c Config) Addr() string {
	host := strings.TrimSpace(c.Host)
	if host == "" || host == "0.0.0.0" {
		return fmt.Sprintf(":%d", c.Port)
	}
	return fmt.Sprintf("%s:%d", host, c.Port)
}

func (c Config) ListenURL() string {
	host := strings.TrimSpace(c.Host)
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("http://%s:%d", host, c.Port)
}

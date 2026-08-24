package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	ControlAddr             string
	ProxyAddr               string
	Socks5Addr              string
	Socks5Auth              string
	Socks5Port              int
	DBPath                  string
	MihomoConfigPath        string
	MihomoControllerURL     string
	MihomoRuntimeConfigPath string
	MihomoBinary            string
	MihomoAutoSpawn         bool
	UpstreamHost            string
	AdminOnly               bool
	AdminKey                string
	CheckTarget             string
	CheckTimeout            int
}

func Load() Config {
	cfg := Config{
		ControlAddr:      envOrDefault("CONTROL_ADDR", "127.0.0.1:3481"),
		ProxyAddr:        envOrDefault("PROXY_ADDR", "127.0.0.1:3480"),
		Socks5Addr:       envOrDefault("SOCKS5_ADDR", "127.0.0.1:3482"),
		Socks5Auth:       envOrDefault("SOCKS5_AUTH_MODE", "userpass"),
		Socks5Port:       envIntOrDefault("SOCKS5_DEFAULT_PORT", 0),
		DBPath:           envOrDefault("DB_PATH", "generated/proxy.db"),
		MihomoConfigPath: envOrDefault("MIHOMO_CONFIG_PATH", "generated/config.yaml"),
		UpstreamHost:     envOrDefault("MIHOMO_UPSTREAM_HOST", "127.0.0.1"),
		AdminOnly:        envBoolOrDefault("ADMIN_ONLY", false),
		AdminKey:         envOrDefault("ADMIN_KEY", ""),
		CheckTarget:      envOrDefault("NODE_CHECK_TARGET_URL", "https://ip.123408.xyz/info"),
		CheckTimeout:     envIntOrDefault("NODE_CHECK_TIMEOUT_SEC", 15),
	}
	cfg.MihomoControllerURL = envOrDefault("MIHOMO_CONTROLLER_URL", fmt.Sprintf("http://%s:9090", cfg.UpstreamHost))
	cfg.MihomoRuntimeConfigPath = envOrDefault("MIHOMO_RUNTIME_CONFIG_PATH", "/root/.config/mihomo/config.yaml")
	cfg.MihomoBinary = envOrDefault("MIHOMO_BINARY", "mihomo")
	cfg.MihomoAutoSpawn = envBoolOrDefault("MIHOMO_AUTO_SPAWN", true)
	return cfg
}

func envOrDefault(key, def string) string {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	return v
}

func envIntOrDefault(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func envBoolOrDefault(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

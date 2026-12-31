package config

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const testConfig = `
env: local
server: {host: localhost, port: 5100, public_domain: "ignored.example"}
database: {user: app, password: pass, host: db, port: 5432, name: links, min_conns: 1, max_conns: 4}
redis: {host: cache, port: "6379"}
worker_duration: 90s
log_level: debug
ip_hash_key: key
`

// writeConfig creates config/config.yaml in a new working directory.
func writeConfig(t *testing.T, content string) {
	t.Helper()
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir("config", 0o755))
	require.NoError(t, os.WriteFile("config/config.yaml", []byte(content), 0o600))
	for _, name := range []string{"ENV", "SERVER_HOST", "SERVER_PORT", "DATABASE_HOST", "REDIS_HOST", "REDIS_PORT"} {
		t.Setenv(name, "") // restores the original value when the test ends
		os.Unsetenv(name)
	}
}

func TestNewConfig(t *testing.T) {
	writeConfig(t, testConfig)
	got, err := NewConfig[Config]()
	require.NoError(t, err)
	require.Equal(t, &Config{
		Env:            EnvLocal,
		Server:         Server{Host: "localhost", Port: 5100, PublicDomain: "http://localhost:5100"},
		Database:       Database{User: "app", Password: "pass", Host: "db", Port: 5432, Name: "links", MinConns: 1, MaxConns: 4},
		Redis:          Redis{Host: "cache", Port: "6379"},
		WorkerInterval: 90 * time.Second,
		LogLevel:       "debug",
		IPHashKey:      "key",
	}, got)
}

func TestNewConfigEnvironmentOverridesFile(t *testing.T) {
	writeConfig(t, testConfig)
	t.Setenv("SERVER_PORT", "8081")
	t.Setenv("DATABASE_HOST", "other-db")
	got, err := NewConfig[Config]()
	require.NoError(t, err)
	require.Equal(t, 8081, got.Server.Port)
	require.Equal(t, "http://localhost:8081", got.Server.PublicDomain)
	require.Equal(t, "other-db", got.Database.Host)
	require.Equal(t, 5432, got.Database.Port, "other values must come from the file")
}

func TestNewConfigErrors(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		t.Chdir(t.TempDir())
		_, err := NewConfig[Config]()
		require.ErrorIs(t, err, os.ErrNotExist)
	})
	for name, content := range map[string]string{
		"malformed file": "server: [",
		"wrong type":     "server: {port: abc}",
		"unknown env":    "env: staging",
	} {
		t.Run(name, func(t *testing.T) {
			writeConfig(t, content)
			_, err := NewConfig[Config]()
			require.Error(t, err)
		})
	}
}

func TestValidateLocal(t *testing.T) {
	for _, tt := range []struct {
		server Server
		want   string
	}{
		{Server{}, "http://localhost:8080"},
		{Server{Host: "127.0.0.1", Port: 5100}, "http://127.0.0.1:5100"},
		{Server{Host: "::1", Port: 5100}, "http://[::1]:5100"},
	} {
		conf := Config{Server: tt.server}
		require.NoError(t, conf.Validate())
		require.Equal(t, EnvLocal, conf.Env, "an empty env means local")
		require.Equal(t, tt.want, conf.Server.PublicDomain)
	}
}

func TestValidateProduction(t *testing.T) {
	for _, domain := range []string{"sho.rt", "sho.rt:8443", "notlocalhost.com"} {
		conf := Config{Env: EnvProduction, Server: Server{PublicDomain: domain}}
		require.NoError(t, conf.Validate(), domain)
		require.Equal(t, domain, conf.Server.PublicDomain)
	}
	for _, domain := range []string{"https://sho.rt", "HTTP://sho.rt", "http:sho.rt", "localhost", "LOCALHOST:80", "app.localhost", "bad host"} {
		conf := Config{Env: EnvProduction, Server: Server{PublicDomain: domain}}
		require.Error(t, conf.Validate(), domain)
	}
}

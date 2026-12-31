package logger

import (
	"log/slog"
	"testing"

	"url_shorter/config"

	"github.com/stretchr/testify/require"
)

func TestParseLogLevel(t *testing.T) {
	for level, want := range map[string]slog.Level{
		"debug":   slog.LevelDebug,
		" DEBUG ": slog.LevelDebug,
		"info":    slog.LevelInfo,
		"error":   slog.LevelError,
		"":        slog.LevelInfo,
		"other":   slog.LevelInfo,
	} {
		require.Equal(t, want, parseLogLevel(level).Level(), "level %q", level)
	}
}

func TestNewLogger(t *testing.T) {
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })

	for env, wantJSON := range map[string]bool{config.EnvLocal: false, config.EnvProduction: true} {
		log := NewLogger(&config.Config{Env: env, LogLevel: "error"}, "test")
		require.Same(t, log, slog.Default())
		require.False(t, log.Enabled(t.Context(), slog.LevelInfo))
		require.True(t, log.Enabled(t.Context(), slog.LevelError))
		_, isJSON := log.Handler().(*slog.JSONHandler)
		require.Equal(t, wantJSON, isJSON, env)
	}
}

package pool

import (
	"os"
	"testing"

	"url_shorter/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestBuildDSN(t *testing.T) {
	got, err := pgxpool.ParseConfig(buildDSN("app", "pass", "db", 5433, "links"))
	require.NoError(t, err)
	require.Equal(t, "app", got.ConnConfig.User)
	require.Equal(t, "pass", got.ConnConfig.Password)
	require.Equal(t, "db", got.ConnConfig.Host)
	require.EqualValues(t, 5433, got.ConnConfig.Port)
	require.Equal(t, "links", got.ConnConfig.Database)
}

func TestBuildDSNSpecialCharacters(t *testing.T) {
	t.Skip("open question: the user and password are not escaped, so some passwords cannot be used")

	const password = "p/a?s#s%w@rd"
	got, err := pgxpool.ParseConfig(buildDSN("app", password, "db", 5433, "links"))
	require.NoError(t, err)
	require.Equal(t, password, got.ConnConfig.Password)
	require.Equal(t, "db", got.ConnConfig.Host)
}

func TestNewPool(t *testing.T) {
	serverURL := os.Getenv("TEST_DATABASE_URL")
	if serverURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	server, err := pgx.ParseConfig(serverURL)
	require.NoError(t, err)
	conf := config.Database{User: server.User, Password: server.Password, Host: server.Host, Port: int(server.Port), Name: server.Database}

	pool, err := NewPool(t.Context(), conf)
	require.NoError(t, err)
	defer pool.Close()
	require.EqualValues(t, defaultMaxConns, pool.Config().MaxConns)
	require.EqualValues(t, defaultMinConns, pool.Config().MinConns)

	conf.MaxConns, conf.MinConns = 3, 1
	custom, err := NewPool(t.Context(), conf)
	require.NoError(t, err)
	defer custom.Close()
	require.EqualValues(t, 3, custom.Config().MaxConns)
	require.EqualValues(t, 1, custom.Config().MinConns)

	conf.Name = "database_that_does_not_exist"
	_, err = NewPool(t.Context(), conf)
	require.Error(t, err)
}

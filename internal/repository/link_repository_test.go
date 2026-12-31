package repository

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"url_shorter/internal/entity"
	apperrors "url_shorter/internal/errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// newTestRepo returns a repository on a new, migrated database that is dropped
// when the test ends. Existing databases on the server are never touched.
func newTestRepo(t *testing.T) (LinkRepository, *pgxpool.Pool) {
	t.Helper()
	serverURL := os.Getenv("TEST_DATABASE_URL")
	if serverURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, serverURL)
	require.NoError(t, err)
	t.Cleanup(func() { admin.Close(ctx) })

	name := fmt.Sprintf("url_shorter_test_%d", time.Now().UnixNano())
	_, err = admin.Exec(ctx, "CREATE DATABASE "+name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		require.NoError(t, err)
	})

	testURL, err := url.Parse(serverURL)
	require.NoError(t, err)
	testURL.Path = "/" + name
	pool, err := pgxpool.New(ctx, testURL.String())
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	files, err := filepath.Glob("../../db/migrations/*.sql")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		content, err := os.ReadFile(file)
		require.NoError(t, err)
		up, _, _ := strings.Cut(string(content), "-- migrate:down")
		_, err = pool.Exec(ctx, up)
		require.NoError(t, err, file)
	}
	return NewLinkRepository(pool), pool
}

func newLink(t *testing.T, rawURL string, expiresAt *time.Time) *entity.Link {
	t.Helper()
	link, err := entity.NewLink(rawURL, expiresAt)
	require.NoError(t, err)
	return link
}

func save(t *testing.T, repo LinkRepository, rawURL string, expiresAt *time.Time) *entity.Link {
	t.Helper()
	saved, err := repo.Save(t.Context(), newLink(t, rawURL, expiresAt))
	require.NoError(t, err)
	return saved
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	_, err := pool.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}

// makeStale moves a link's expiration to the past without changing its status.
func makeStale(t *testing.T, pool *pgxpool.Pool, link *entity.Link) {
	t.Helper()
	exec(t, pool, "UPDATE links SET expires_at = now() - interval '1 minute' WHERE id = $1", link.ID)
}

func TestSaveAndGet(t *testing.T) {
	repo, _ := newTestRepo(t)
	expiresAt := time.Now().Add(time.Hour)
	link := newLink(t, "https://example.com/a", &expiresAt)

	saved, err := repo.Save(t.Context(), link)
	require.NoError(t, err)
	require.Positive(t, saved.ID)
	require.Equal(t, link.Code, saved.Code)
	require.Equal(t, link.RawUrl, saved.RawUrl)
	require.Equal(t, link.HashUrl, saved.HashUrl)
	require.Equal(t, entity.ActiveStatus, saved.Status)
	require.WithinDuration(t, expiresAt, *saved.ExpiresAt, time.Millisecond)
	require.WithinDuration(t, time.Now(), saved.CreatedAt, time.Minute)
	require.Nil(t, saved.UpdatedAt)

	for name, get := range map[string]func() (*entity.Link, error){
		"GetByCode":       func() (*entity.Link, error) { return repo.GetByCode(t.Context(), link.Code) },
		"GetActiveByCode": func() (*entity.Link, error) { return repo.GetActiveByCode(t.Context(), link.Code) },
		"GetByHash":       func() (*entity.Link, error) { return repo.GetByHash(t.Context(), link.HashUrl) },
		"GetActiveByHash": func() (*entity.Link, error) { return repo.GetActiveByHash(t.Context(), link.HashUrl) },
	} {
		got, err := get()
		require.NoError(t, err, name)
		require.Equal(t, saved, got, name)
	}
}

func TestSaveReusesActiveLink(t *testing.T) {
	repo, _ := newTestRepo(t)
	expiresAt := time.Now().Add(time.Hour)
	first := save(t, repo, "https://example.com", nil)
	second := save(t, repo, "https://example.com", &expiresAt)
	require.Equal(t, first, second, "the existing link must be returned unchanged")
	require.NotEqual(t, first.ID, save(t, repo, "https://example.com/other", nil).ID)
}

func TestSaveReplacesStaleLink(t *testing.T) {
	repo, pool := newTestRepo(t)
	stale := save(t, repo, "https://example.com", nil)
	makeStale(t, pool, stale)

	fresh := save(t, repo, "https://example.com", nil)
	require.NotEqual(t, stale.Code, fresh.Code)

	old, err := repo.GetByCode(t.Context(), stale.Code)
	require.NoError(t, err)
	require.Equal(t, entity.ExpiredStatus, old.Status)
	require.NotNil(t, old.UpdatedAt)
}

func TestSaveConcurrently(t *testing.T) {
	repo, _ := newTestRepo(t)
	links := make([]*entity.Link, 10)
	for i := range links {
		links[i] = newLink(t, "https://example.com", nil)
	}
	codes, errs := make([]string, len(links)), make([]error, len(links))
	var wg sync.WaitGroup
	for i, link := range links {
		wg.Go(func() {
			saved, err := repo.Save(t.Context(), link)
			if errs[i] = err; err == nil {
				codes[i] = saved.Code
			}
		})
	}
	wg.Wait()
	for i := range links {
		require.NoError(t, errs[i])
		require.Equal(t, codes[0], codes[i], "the same URL must get one short link")
	}
}

func TestSaveRejectsUsedCode(t *testing.T) {
	repo, _ := newTestRepo(t)
	first := save(t, repo, "https://example.com/a", nil)
	second := newLink(t, "https://example.com/b", nil)
	second.Code = first.Code
	_, err := repo.Save(t.Context(), second)
	require.Error(t, err)

	got, err := repo.GetByCode(t.Context(), first.Code)
	require.NoError(t, err)
	require.Equal(t, first, got)
}

func TestGetMissingLink(t *testing.T) {
	repo, _ := newTestRepo(t)
	_, err := repo.GetByCode(t.Context(), "missing")
	require.ErrorIs(t, err, apperrors.ErrLinkNotFound)
	_, err = repo.GetActiveByCode(t.Context(), "missing")
	require.ErrorIs(t, err, apperrors.ErrLinkNotFound)
	_, err = repo.GetByHash(t.Context(), []byte("missing"))
	require.ErrorIs(t, err, apperrors.ErrLinkNotFound)
	_, err = repo.GetActiveByHash(t.Context(), []byte("missing"))
	require.ErrorIs(t, err, apperrors.ErrLinkNotFound)
}

func TestGetActiveSkipsUnavailableLinks(t *testing.T) {
	repo, pool := newTestRepo(t)
	link := save(t, repo, "https://example.com", nil)
	check := func(want error) {
		t.Helper()
		_, err := repo.GetActiveByCode(t.Context(), link.Code)
		require.ErrorIs(t, err, want)
		_, err = repo.GetActiveByHash(t.Context(), link.HashUrl)
		require.ErrorIs(t, err, apperrors.ErrLinkNotFound)
	}
	for status, want := range map[entity.LinkStatus]error{
		entity.ExpiredStatus:  apperrors.ErrLinkExpired,
		entity.DisabledStatus: apperrors.ErrLinkDisabled,
		entity.BlockedStatus:  apperrors.ErrLinkBlocked,
	} {
		exec(t, pool, "UPDATE links SET status = $1 WHERE id = $2", status.String(), link.ID)
		check(want)
	}
	exec(t, pool, "UPDATE links SET status = 'active' WHERE id = $1", link.ID)
	makeStale(t, pool, link)
	check(apperrors.ErrLinkExpired)
}

func TestExpireLinks(t *testing.T) {
	repo, pool := newTestRepo(t)
	future := time.Now().Add(time.Hour)
	forever := save(t, repo, "https://example.com/forever", nil)
	later := save(t, repo, "https://example.com/later", &future)
	stale := save(t, repo, "https://example.com/stale", nil)
	blocked := save(t, repo, "https://example.com/blocked", nil)
	makeStale(t, pool, stale)
	makeStale(t, pool, blocked)
	exec(t, pool, "UPDATE links SET status = 'blocked' WHERE id = $1", blocked.ID)

	codes, err := repo.ExpireLinks(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{stale.Code}, codes)

	for _, tt := range []struct {
		link *entity.Link
		want entity.LinkStatus
	}{{forever, entity.ActiveStatus}, {later, entity.ActiveStatus}, {stale, entity.ExpiredStatus}, {blocked, entity.BlockedStatus}} {
		got, err := repo.GetByCode(t.Context(), tt.link.Code)
		require.NoError(t, err)
		require.Equal(t, tt.want, got.Status, tt.link.RawUrl)
	}

	codes, err = repo.ExpireLinks(t.Context())
	require.NoError(t, err)
	require.Empty(t, codes, "links must be reported only once")
}

func TestSaveClickEvent(t *testing.T) {
	repo, pool := newTestRepo(t)
	link := save(t, repo, "https://example.com", nil)
	// The bytes \xff are invalid UTF-8, which PostgreSQL would reject.
	event, err := entity.NewClickEvent(link.ID, "agent\xff", "Safari\xff", "iOS", "iPhone", "PE", "192.0.2.1",
		true, 303, entity.NewIPHasher([]byte("key")))
	require.NoError(t, err)

	require.NoError(t, repo.SaveClickEvent(t.Context(), event))
	require.Positive(t, event.ID)
	require.WithinDuration(t, time.Now(), event.ClickedAt, time.Minute)

	var got entity.ClickEvent
	err = pool.QueryRow(t.Context(), `SELECT id, link_id, clicked_at, user_agent, browser, os, device_type,
		country, ip_hash, is_bot, status_code FROM click_events`).Scan(&got.ID, &got.LinkID, &got.ClickedAt,
		&got.UserAgent, &got.Browser, &got.Os, &got.DeviceType, &got.Country, &got.IPHash, &got.IsBot, &got.StatusCode)
	require.NoError(t, err)
	require.Equal(t, *event, got)

	event.UserAgent = "agent\xff"
	require.Error(t, repo.SaveClickEvent(t.Context(), event), "the database is expected to reject invalid UTF-8")
}

func TestGetClickStats(t *testing.T) {
	repo, pool := newTestRepo(t)
	link := save(t, repo, "https://example.com", nil)
	other := save(t, repo, "https://example.com/other", nil)

	stats, err := repo.GetClickStats(t.Context(), link.ID)
	require.NoError(t, err)
	require.Equal(t, &entity.LinkStats{ByDay: []entity.ClickCount{}, ByDevice: []entity.ClickCount{}}, stats)

	for _, click := range []struct {
		linkID     int
		at, device string
	}{
		{link.ID, "2026-01-02T00:30:00Z", "iPhone"},
		{link.ID, "2026-01-01T23:30:00-05:00", "iPhone"}, // January 2 in UTC
		{link.ID, "2026-01-01T12:00:00Z", ""},
		{link.ID, "2026-01-03T12:00:00Z", "iPad"},
		{other.ID, "2026-01-03T12:00:00Z", "iPad"},
	} {
		exec(t, pool, "INSERT INTO click_events (link_id, clicked_at, device_type, status_code) VALUES ($1, $2::text::timestamptz, $3, 303)",
			click.linkID, click.at, click.device)
	}

	stats, err = repo.GetClickStats(t.Context(), link.ID)
	require.NoError(t, err)
	require.Equal(t, &entity.LinkStats{
		Total:    4,
		ByDay:    []entity.ClickCount{{Label: "2026-01-01", Total: 1}, {Label: "2026-01-02", Total: 2}, {Label: "2026-01-03", Total: 1}},
		ByDevice: []entity.ClickCount{{Label: "iPhone", Total: 2}, {Label: "", Total: 1}, {Label: "iPad", Total: 1}},
	}, stats)
}

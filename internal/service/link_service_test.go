package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"url_shorter/cache"
	"url_shorter/internal/entity"
	apperrors "url_shorter/internal/errors"
	"url_shorter/internal/repository"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const testCode = "abc1234"

var errBoom = errors.New("boom")

// mockRepo embeds the interface, so calling a method that is not mocked panics.
type mockRepo struct {
	repository.LinkRepository
	mock.Mock
}

func (m *mockRepo) Save(ctx context.Context, link *entity.Link) (*entity.Link, error) {
	args := m.Called(ctx, link)
	return args.Get(0).(*entity.Link), args.Error(1)
}

func (m *mockRepo) GetByCode(ctx context.Context, code string) (*entity.Link, error) {
	args := m.Called(ctx, code)
	return args.Get(0).(*entity.Link), args.Error(1)
}

func (m *mockRepo) GetActiveByCode(ctx context.Context, code string) (*entity.Link, error) {
	args := m.Called(ctx, code)
	return args.Get(0).(*entity.Link), args.Error(1)
}

func (m *mockRepo) ExpireLinks(ctx context.Context) ([]string, error) {
	args := m.Called(ctx)
	return args.Get(0).([]string), args.Error(1)
}

func (m *mockRepo) SaveClickEvent(ctx context.Context, event *entity.ClickEvent) error {
	return m.Called(ctx, event).Error(0)
}

type mockCache struct{ mock.Mock }

func (m *mockCache) Get(ctx context.Context, code string) (*entity.Link, error) {
	args := m.Called(ctx, code)
	return args.Get(0).(*entity.Link), args.Error(1)
}

func (m *mockCache) Set(ctx context.Context, link *entity.Link) error {
	return m.Called(ctx, link).Error(0)
}

func (m *mockCache) Delete(ctx context.Context, code string) error {
	return m.Called(ctx, code).Error(0)
}

var (
	noLink *entity.Link
	_      cache.Cache = (*mockCache)(nil)
)

// newTestService returns a service with mocks. The test fails on any call that
// was not expected and on any expected call that did not happen.
func newTestService(t *testing.T) (LinkService, *mockRepo, *mockCache) {
	t.Helper()
	repo, linkCache := &mockRepo{}, &mockCache{}
	repo.Test(t)
	linkCache.Test(t)
	t.Cleanup(func() { mock.AssertExpectationsForObjects(t, repo, linkCache) })
	return NewLinkService(repo, linkCache), repo, linkCache
}

func testLink(status entity.LinkStatus, expiresAt *time.Time) *entity.Link {
	return &entity.Link{ID: 7, Code: testCode, Status: status, ExpiresAt: expiresAt, RawUrl: "https://example.com"}
}

func TestCreateOrGetLinkCode(t *testing.T) {
	// The repository may return an older link for the same URL. That link, not
	// the requested one, must be cached and returned.
	requested := &entity.Link{Code: "newcode"}
	saved := testLink(entity.ActiveStatus, nil)

	for name, cacheErr := range map[string]error{"cache works": nil, "cache fails": errBoom} {
		t.Run(name, func(t *testing.T) {
			serv, repo, linkCache := newTestService(t)
			repo.On("Save", t.Context(), requested).Return(saved, nil).Once()
			linkCache.On("Set", t.Context(), saved).Return(cacheErr).Once()

			got, err := serv.CreateOrGetLinkCode(t.Context(), requested)
			require.NoError(t, err)
			require.Same(t, saved, got)
		})
	}

	t.Run("save fails", func(t *testing.T) {
		serv, repo, _ := newTestService(t)
		repo.On("Save", t.Context(), requested).Return(noLink, errBoom).Once()

		got, err := serv.CreateOrGetLinkCode(t.Context(), requested)
		require.ErrorIs(t, err, errBoom)
		require.Nil(t, got)
	})
}

func TestGetActiveLinkByCodeCached(t *testing.T) {
	future := time.Now().Add(time.Hour)
	for name, expiresAt := range map[string]*time.Time{"never expires": nil, "expires later": &future} {
		t.Run(name, func(t *testing.T) {
			serv, _, linkCache := newTestService(t) // any repository call fails the test
			cached := testLink(entity.ActiveStatus, expiresAt)
			linkCache.On("Get", t.Context(), testCode).Return(cached, nil).Once()

			got, err := serv.GetActiveLinkByCode(t.Context(), testCode)
			require.NoError(t, err)
			require.Same(t, cached, got)
		})
	}
}

func TestGetActiveLinkByCodeFallsBackToRepository(t *testing.T) {
	past := time.Now().Add(-time.Minute)
	tests := []struct {
		name       string
		cached     *entity.Link
		getErr     error
		wantDelete bool
		deleteErr  error
		setErr     error
	}{
		{name: "not cached", getErr: cache.ErrCacheMiss},
		{name: "cache returns no link"},
		{name: "cache is down", getErr: errBoom, setErr: errBoom},
		{name: "cached link has expired", cached: testLink(entity.ActiveStatus, &past), wantDelete: true},
		{name: "cached link is blocked", cached: testLink(entity.BlockedStatus, nil), wantDelete: true},
		{name: "stale link cannot be deleted", cached: testLink(entity.DisabledStatus, nil), wantDelete: true, deleteErr: errBoom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serv, repo, linkCache := newTestService(t)
			stored := testLink(entity.ActiveStatus, nil)
			linkCache.On("Get", t.Context(), testCode).Return(tt.cached, tt.getErr).Once()
			if tt.wantDelete {
				linkCache.On("Delete", t.Context(), testCode).Return(tt.deleteErr).Once()
			}
			repo.On("GetActiveByCode", t.Context(), testCode).Return(stored, nil).Once()
			linkCache.On("Set", t.Context(), stored).Return(tt.setErr).Once()

			got, err := serv.GetActiveLinkByCode(t.Context(), testCode)
			require.NoError(t, err)
			require.Same(t, stored, got)
		})
	}
}

func TestGetActiveLinkByCodeUnavailable(t *testing.T) {
	for _, want := range []error{
		apperrors.ErrLinkNotFound,
		apperrors.ErrLinkExpired,
		apperrors.ErrLinkDisabled,
		apperrors.ErrLinkBlocked,
		errBoom,
	} {
		t.Run(want.Error(), func(t *testing.T) {
			serv, repo, linkCache := newTestService(t) // nothing may be cached
			linkCache.On("Get", t.Context(), testCode).Return(noLink, cache.ErrCacheMiss).Once()
			repo.On("GetActiveByCode", t.Context(), testCode).Return(noLink, want).Once()

			got, err := serv.GetActiveLinkByCode(t.Context(), testCode)
			require.ErrorIs(t, err, want)
			require.Nil(t, got)
		})
	}
}

func TestExpireActiveLinks(t *testing.T) {
	t.Run("removes every expired link from the cache", func(t *testing.T) {
		serv, repo, linkCache := newTestService(t)
		repo.On("ExpireLinks", t.Context()).Return([]string{"aaaa", "bbbb"}, nil).Once()
		// One failure must not stop the remaining deletions.
		linkCache.On("Delete", t.Context(), "aaaa").Return(errBoom).Once()
		linkCache.On("Delete", t.Context(), "bbbb").Return(nil).Once()

		require.NoError(t, serv.ExpireActiveLinks(t.Context()))
	})
	t.Run("nothing expired", func(t *testing.T) {
		serv, repo, _ := newTestService(t)
		repo.On("ExpireLinks", t.Context()).Return([]string(nil), nil).Once()

		require.NoError(t, serv.ExpireActiveLinks(t.Context()))
	})
	t.Run("repository fails", func(t *testing.T) {
		serv, repo, _ := newTestService(t)
		repo.On("ExpireLinks", t.Context()).Return([]string(nil), errBoom).Once()

		require.ErrorIs(t, serv.ExpireActiveLinks(t.Context()), errBoom)
	})
}

func TestRecordLinkClickEvent(t *testing.T) {
	event := &entity.ClickEvent{LinkID: 7}
	for name, want := range map[string]error{"saved": nil, "repository fails": errBoom} {
		t.Run(name, func(t *testing.T) {
			serv, repo, _ := newTestService(t)
			repo.On("SaveClickEvent", t.Context(), event).Return(want).Once()

			require.ErrorIs(t, serv.RecordLinkClickEvent(t.Context(), event), want)
		})
	}
}

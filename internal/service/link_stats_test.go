package service

import (
	"context"
	"testing"
	"time"

	"url_shorter/internal/entity"
	apperrors "url_shorter/internal/errors"

	"github.com/stretchr/testify/require"
)

func (m *mockRepo) GetClickStats(ctx context.Context, linkID int) (*entity.LinkStats, error) {
	args := m.Called(ctx, linkID)
	return args.Get(0).(*entity.LinkStats), args.Error(1)
}

func TestGetLinkStats(t *testing.T) {
	past, future := time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	tests := []struct {
		name      string
		status    entity.LinkStatus
		expiresAt *time.Time
		want      string
	}{
		{"never expires", entity.ActiveStatus, nil, "active"},
		{"not expired yet", entity.ActiveStatus, &future, "active"},
		{"expired, worker has not run yet", entity.ActiveStatus, &past, "expired"},
		{"expired by the worker", entity.ExpiredStatus, &past, "expired"},
		{"blocked and past its expiration", entity.BlockedStatus, &past, "blocked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serv, repo, _ := newTestService(t)
			link := testLink(tt.status, tt.expiresAt)
			days := []entity.ClickCount{{Label: "2026-12-31", Total: 3}}
			repo.On("GetByCode", t.Context(), testCode).Return(link, nil).Once()
			repo.On("GetClickStats", t.Context(), link.ID).Return(&entity.LinkStats{Total: 3, ByDay: days}, nil).Once()

			got, err := serv.GetLinkStats(t.Context(), testCode)
			require.NoError(t, err)
			require.Equal(t, &entity.LinkStats{Status: tt.want, ExpiresAt: tt.expiresAt, Total: 3, ByDay: days}, got)
		})
	}
}

func TestGetLinkStatsErrors(t *testing.T) {
	t.Run("link not found", func(t *testing.T) {
		serv, repo, _ := newTestService(t)
		repo.On("GetByCode", t.Context(), testCode).Return(noLink, apperrors.ErrLinkNotFound).Once()

		got, err := serv.GetLinkStats(t.Context(), testCode)
		require.ErrorIs(t, err, apperrors.ErrLinkNotFound)
		require.Nil(t, got)
	})
	t.Run("counting clicks fails", func(t *testing.T) {
		serv, repo, _ := newTestService(t)
		repo.On("GetByCode", t.Context(), testCode).Return(testLink(entity.ActiveStatus, nil), nil).Once()
		repo.On("GetClickStats", t.Context(), 7).Return((*entity.LinkStats)(nil), errBoom).Once()

		got, err := serv.GetLinkStats(t.Context(), testCode)
		require.ErrorIs(t, err, errBoom)
		require.Nil(t, got)
	})
}

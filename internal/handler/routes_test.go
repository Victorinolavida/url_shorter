package handler

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"url_shorter/config"
	"url_shorter/internal/entity"
	apperrors "url_shorter/internal/errors"
	"url_shorter/internal/service"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	testCode   = "abc1234"
	testTarget = "https://example.com/path?q=1"
	testIP     = "192.0.2.1"
	iPhoneUA   = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
	botUA      = "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
)

var (
	errBoom    = errors.New("password=secret")
	testHasher = entity.NewIPHasher([]byte("key"))
)

type mockService struct{ mock.Mock }

var _ service.LinkService = (*mockService)(nil)

func (m *mockService) CreateOrGetLinkCode(ctx context.Context, link *entity.Link) (*entity.Link, error) {
	args := m.Called(ctx, link)
	return args.Get(0).(*entity.Link), args.Error(1)
}

func (m *mockService) ExpireActiveLinks(ctx context.Context) error {
	return m.Called(ctx).Error(0)
}

func (m *mockService) GetActiveLinkByCode(ctx context.Context, code string) (*entity.Link, error) {
	args := m.Called(ctx, code)
	return args.Get(0).(*entity.Link), args.Error(1)
}

func (m *mockService) RecordLinkClickEvent(ctx context.Context, event *entity.ClickEvent) error {
	return m.Called(ctx, event).Error(0)
}

func (m *mockService) GetLinkStats(ctx context.Context, code string) (*entity.LinkStats, error) {
	args := m.Called(ctx, code)
	return args.Get(0).(*entity.LinkStats), args.Error(1)
}

// newTestRouter returns the real routes backed by a mocked service. The test
// fails on any unexpected service call and on any expected call that is missing.
func newTestRouter(t *testing.T) (http.Handler, *mockService) {
	t.Helper()
	serv := &mockService{}
	serv.Test(t)
	t.Cleanup(func() { serv.AssertExpectations(t) })
	router := chi.NewRouter()
	NewHandler(&config.Server{PublicDomain: "https://sho.rt"}, serv, testHasher).RegisterRoutes(router)
	return router, serv
}

func send(router http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, r)
	return rec
}

func createRequest(body string) *http.Request {
	return httptest.NewRequest(http.MethodPost, "/url-shorten", strings.NewReader(body))
}

func TestCreateLink(t *testing.T) {
	expiresAt := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		name     string
		body     string
		duration time.Duration // requested expiration, zero for none
		saved    *entity.Link
		want     string
	}{
		{
			name:  "never expires",
			body:  `{"url":"` + testTarget + `"}`,
			saved: &entity.Link{Code: testCode},
			want:  `{"url":"https://sho.rt/abc1234","expires_at":null}`,
		},
		{
			// A reused link keeps its own expiration, which is what must be reported.
			name:     "reports the saved link's expiration",
			body:     `{"url":"` + testTarget + `","expires_in":"24h"}`,
			duration: 24 * time.Hour,
			saved:    &entity.Link{Code: testCode, ExpiresAt: &expiresAt},
			want:     `{"url":"https://sho.rt/abc1234","expires_at":"2030-01-02T03:04:05Z"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, serv := newTestRouter(t)
			var requested *entity.Link
			serv.On("CreateOrGetLinkCode", mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) { requested = args.Get(1).(*entity.Link) }).
				Return(tt.saved, nil).Once()

			before := time.Now()
			rec := send(router, createRequest(tt.body))
			after := time.Now()

			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			require.JSONEq(t, tt.want, rec.Body.String())

			hash := sha256.Sum256([]byte(testTarget))
			require.Equal(t, testTarget, requested.RawUrl)
			require.Equal(t, hash[:], requested.HashUrl)
			require.Len(t, requested.Code, 7)
			if tt.duration == 0 {
				require.Nil(t, requested.ExpiresAt)
			} else {
				require.WithinRange(t, *requested.ExpiresAt, before.Add(tt.duration), after.Add(tt.duration))
			}
		})
	}
}

func TestCreateLinkRejectsInvalidBody(t *testing.T) {
	tests := []struct {
		name, body string
		status     int
		want       string
	}{
		{"empty", "", http.StatusBadRequest, "invalid request body"},
		{"malformed", "{", http.StatusBadRequest, "invalid request body"},
		{"unknown field", `{"url":"https://example.com","code":"mine"}`, http.StatusBadRequest, "invalid request body"},
		{"missing url", `{}`, http.StatusBadRequest, apperrors.ErrUrlEmpty.Error()},
		{"too large", `{"url":"` + strings.Repeat("a", 8192) + `"}`, http.StatusRequestEntityTooLarge, "request body too large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, _ := newTestRouter(t) // any service call fails the test
			rec := send(router, createRequest(tt.body))
			require.Equal(t, tt.status, rec.Code)
			require.JSONEq(t, `{"error":"`+tt.want+`"}`, rec.Body.String())
		})
	}
}

func TestCreateLinkServiceFails(t *testing.T) {
	router, serv := newTestRouter(t)
	serv.On("CreateOrGetLinkCode", mock.Anything, mock.Anything).Return((*entity.Link)(nil), errBoom).Once()

	rec := send(router, createRequest(`{"url":"https://example.com"}`))
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.JSONEq(t, `{"error":"something went wrong"}`, rec.Body.String())
}

func redirectRequest(userAgent string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/"+testCode, nil)
	r.RemoteAddr = testIP + ":4321"
	r.Header.Set("User-Agent", userAgent)
	return r
}

func TestRedirectRecordsClick(t *testing.T) {
	tests := []struct {
		name      string
		userAgent string
		recordErr error
		want      entity.ClickEvent
	}{
		{"phone", iPhoneUA, nil, entity.ClickEvent{Browser: "Safari", Os: "iOS", DeviceType: "iPhone"}},
		{"bot", botUA, nil, entity.ClickEvent{Browser: "Googlebot", IsBot: true}},
		{"no user agent", "", nil, entity.ClickEvent{}},
		// The visitor must reach the page even if the click cannot be saved.
		{"recording fails", iPhoneUA, errBoom, entity.ClickEvent{Browser: "Safari", Os: "iOS", DeviceType: "iPhone"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, serv := newTestRouter(t)
			want := tt.want
			want.LinkID, want.UserAgent, want.Country = 7, tt.userAgent, "PE"
			want.IPHash, want.StatusCode = testHasher.Hash(testIP), http.StatusSeeOther
			serv.On("GetActiveLinkByCode", mock.Anything, testCode).
				Return(&entity.Link{ID: 7, RawUrl: testTarget}, nil).Once()
			serv.On("RecordLinkClickEvent", mock.Anything, &want).Return(tt.recordErr).Once()

			r := redirectRequest(tt.userAgent)
			r.Header.Set("CloudFront-Viewer-Country", "PE")
			// No proxy is trusted, so a visitor cannot choose the recorded IP.
			r.Header.Set("X-Forwarded-For", "198.51.100.9")

			rec := send(router, r)
			require.Equal(t, http.StatusSeeOther, rec.Code)
			require.Equal(t, testTarget, rec.Header().Get("Location"))
		})
	}
}

func TestRedirectWithoutValidEvent(t *testing.T) {
	router, serv := newTestRouter(t) // recording a click fails the test
	serv.On("GetActiveLinkByCode", mock.Anything, testCode).
		Return(&entity.Link{ID: 0, RawUrl: testTarget}, nil).Once()

	rec := send(router, redirectRequest(iPhoneUA))
	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, testTarget, rec.Header().Get("Location"))
}

func TestRedirectUnavailable(t *testing.T) {
	const notFound = "link not found or expired"
	tests := []struct {
		err    error
		status int
		want   string
	}{
		{apperrors.ErrLinkNotFound, http.StatusNotFound, notFound},
		{apperrors.ErrLinkExpired, http.StatusNotFound, notFound},
		{apperrors.ErrLinkDisabled, http.StatusNotFound, notFound},
		{apperrors.ErrLinkBlocked, http.StatusNotFound, notFound},
		{errBoom, http.StatusInternalServerError, "something went wrong"},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			router, serv := newTestRouter(t) // recording a click fails the test
			serv.On("GetActiveLinkByCode", mock.Anything, testCode).Return((*entity.Link)(nil), tt.err).Once()

			rec := send(router, redirectRequest(iPhoneUA))
			require.Equal(t, tt.status, rec.Code)
			require.Empty(t, rec.Header().Get("Location"))
			require.JSONEq(t, `{"error":"`+tt.want+`"}`, rec.Body.String())
		})
	}
}

func TestRedirectWithoutCode(t *testing.T) {
	rec := httptest.NewRecorder()
	h := NewHandler(&config.Server{}, nil, nil)
	h.HandleRedirect(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestStats(t *testing.T) {
	router, serv := newTestRouter(t)
	serv.On("GetLinkStats", mock.Anything, testCode).Return(&entity.LinkStats{
		Status:   "active",
		Total:    3,
		ByDay:    []entity.ClickCount{{Label: "2026-12-31", Total: 3}},
		ByDevice: []entity.ClickCount{},
	}, nil).Once()

	rec := send(router, httptest.NewRequest(http.MethodGet, "/links/"+testCode+"/stats", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{
		"url": "https://sho.rt/abc1234",
		"status": "active",
		"expires_at": null,
		"total_clicks": 3,
		"by_day": [{"label": "2026-12-31", "total": 3}],
		"by_device": []
	}`, rec.Body.String())
}

func TestStatsErrors(t *testing.T) {
	tests := []struct {
		err    error
		status int
		want   string
	}{
		{apperrors.ErrLinkNotFound, http.StatusNotFound, "link not found"},
		{errBoom, http.StatusInternalServerError, "something went wrong"},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			router, serv := newTestRouter(t)
			serv.On("GetLinkStats", mock.Anything, testCode).Return((*entity.LinkStats)(nil), tt.err).Once()

			rec := send(router, httptest.NewRequest(http.MethodGet, "/links/"+testCode+"/stats", nil))
			require.Equal(t, tt.status, rec.Code)
			require.JSONEq(t, `{"error":"`+tt.want+`"}`, rec.Body.String())
		})
	}
}

func TestPublicURL(t *testing.T) {
	for domain, want := range map[string]string{
		"http://localhost:5100": "http://localhost:5100/abc1234",
		"https://sho.rt/":       "https://sho.rt/abc1234",
		"sho.rt":                "https://sho.rt/abc1234",
	} {
		h := NewHandler(&config.Server{PublicDomain: domain}, nil, nil)
		require.Equal(t, want, h.publicURL(testCode), "domain %q", domain)
	}
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name, remoteAddr, forwarded string
		hops                        int
		want                        string
	}{
		{"direct", "192.0.2.1:80", "", 0, "192.0.2.1"},
		{"IPv6", "[2001:db8::1]:80", "", 0, "2001:db8::1"},
		{"address without port", "192.0.2.1", "", 0, "192.0.2.1"},
		{"header ignored without trusted proxies", "192.0.2.1:80", "198.51.100.1", 0, "192.0.2.1"},
		{"one proxy uses the last entry", "192.0.2.1:80", "203.0.113.9, 198.51.100.1", 1, "198.51.100.1"},
		{"two proxies", "192.0.2.1:80", "203.0.113.9, 198.51.100.1, 198.51.100.2", 2, "198.51.100.1"},
		{"fewer entries than proxies", "192.0.2.1:80", "198.51.100.1", 2, "192.0.2.1"},
		{"invalid entry", "192.0.2.1:80", "unknown", 1, "192.0.2.1"},
		{"no header behind a proxy", "192.0.2.1:80", "", 1, "192.0.2.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tt.remoteAddr
			if tt.forwarded != "" {
				r.Header.Set("X-Forwarded-For", tt.forwarded)
			}
			require.Equal(t, tt.want, clientIP(r, tt.hops))
		})
	}
}

package httpserver

import (
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"url_shorter/config"

	"github.com/stretchr/testify/require"
)

func send(method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	NewHttpServer(config.Server{}).Mux().ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHealth(t *testing.T) {
	rec := send(http.MethodGet, "/health")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotEmpty(t, rec.Header().Get("X-Request-Id"))
}

func TestErrorsAreJSON(t *testing.T) {
	rec := send(http.MethodGet, "/no/such/page")
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.JSONEq(t, `{"error":"resource not found"}`, rec.Body.String())

	rec = send(http.MethodPost, "/health")
	require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	require.JSONEq(t, `{"error":"method not allowed"}`, rec.Body.String())
}

var (
	assetPattern = regexp.MustCompile(`(?:href|src)="(/assets/[^"]+)"`)
	idPattern    = regexp.MustCompile(`'#([a-z-]+)'`)
)

func TestPages(t *testing.T) {
	for path, title := range map[string]string{
		"/":                 "<title>URL Shorter</title>",
		"/pages/statistics": "<title>Statistics | URL Shorter</title>",
	} {
		t.Run(path, func(t *testing.T) {
			page := send(http.MethodGet, path)
			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Header().Get("Content-Type"), "text/html")
			html := page.Body.String()
			require.Contains(t, html, title)

			assets := assetPattern.FindAllStringSubmatch(html, -1)
			require.Len(t, assets, 2, "want one stylesheet and one script")
			for _, match := range assets {
				asset := send(http.MethodGet, match[1])
				require.Equal(t, http.StatusOK, asset.Code, match[1])
				if strings.HasSuffix(match[1], ".css") {
					require.Contains(t, asset.Header().Get("Content-Type"), "text/css")
					continue
				}
				require.Contains(t, asset.Header().Get("Content-Type"), "javascript")
				ids := idPattern.FindAllStringSubmatch(asset.Body.String(), -1)
				require.NotEmpty(t, ids)
				for _, id := range ids {
					require.Contains(t, html, `id="`+id[1]+`"`, "%s uses an element the page does not have", match[1])
				}
			}
		})
	}
}

func TestFormatServerAddress(t *testing.T) {
	require.Equal(t, "localhost:8080", formatServerAddress("", 0))
	require.Equal(t, "0.0.0.0:5100", formatServerAddress("0.0.0.0", 5100))
}

func TestStartAndShutdown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())

	server := NewHttpServer(config.Server{Host: "127.0.0.1", Port: port})
	stopped := make(chan error, 1)
	go func() { stopped <- server.Start() }()

	require.Eventually(t, func() bool {
		response, err := http.Get("http://" + formatServerAddress("127.0.0.1", port) + "/health")
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == http.StatusOK
	}, 5*time.Second, 10*time.Millisecond)

	require.NoError(t, server.Shutdown(t.Context()))
	require.ErrorIs(t, <-stopped, http.ErrServerClosed)
}

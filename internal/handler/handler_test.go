package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"url_shorter/config"
)

// postInvalid sends payload to HandleCreateCode and returns the status and
// error message. The service is nil because an invalid request must be rejected
// before the service is used.
func postInvalid(t *testing.T, payload CreateRequest) (int, string) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(&config.Server{PublicDomain: "http://localhost:5100"}, nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/url-shorten", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	h.HandleCreateCode(rec, req)

	var response struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("response %q is not JSON: %v", rec.Body, err)
	}
	return rec.Code, response.Error
}

func TestHandleCreateCodeInvalidURLReturnsBadRequest(t *testing.T) {
	tests := []struct {
		name string
		url  string
	}{
		{"empty", ""},
		{"too long", "https://example.com/" + strings.Repeat("a", 2048)},
		{"unsupported scheme", "ftp://example.com/file"},
		{"missing hostname", "https://"},
		{"port out of range", "http://example.com:65536"},
		{"user info", "https://user:password@example.com"},
		{"missing scheme", "example.com"},
		{"non-numeric port", "http://example.com:abc"},
		{"port overflows an integer", "http://example.com:99999999999999999999"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, message := postInvalid(t, CreateRequest{URL: tt.url})
			if status != http.StatusBadRequest {
				t.Errorf("status = %d, want %d (error: %q)", status, http.StatusBadRequest, message)
			}
			if message == "" {
				t.Error("error message is empty")
			}
		})
	}
}

func TestHandleCreateCodeUserInfoMessage(t *testing.T) {
	_, message := postInvalid(t, CreateRequest{URL: "https://user:password@example.com"})
	if !strings.Contains(message, "not allowed") {
		t.Errorf("error = %q, want it to say that user info is not allowed", message)
	}
}

func TestHandleCreateCodeInvalidExpirationReturnsBadRequest(t *testing.T) {
	for _, expiresIn := range invalidExpirations {
		t.Run(expiresIn, func(t *testing.T) {
			status, message := postInvalid(t, CreateRequest{URL: "https://example.com", ExpiresIn: &expiresIn})
			if status != http.StatusBadRequest {
				t.Errorf("status = %d, want %d", status, http.StatusBadRequest)
			}
			if !strings.Contains(message, "expires_in") {
				t.Errorf("error = %q, want it to name expires_in", message)
			}
		})
	}
}

package httpjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apperrors "url_shorter/internal/errors"
)

// limit is the maximum body size documented in openapi.yaml (8 KiB).
const limit = 8192

type payload struct {
	Name string `json:"name"`
}

func decode(body string) (*payload, error) {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	return DecodeRequest[payload](httptest.NewRecorder(), r)
}

// bodyOfSize returns a valid JSON body that is exactly size bytes long.
func bodyOfSize(size int) string {
	const empty = `{"name":""}`
	return `{"name":"` + strings.Repeat("a", size-len(empty)) + `"}`
}

func TestDecodeRequestValid(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"object", `{"name":"ana"}`, "ana"},
		{"surrounding whitespace", " \n{\"name\":\"ana\"}\n ", "ana"},
		{"missing field", `{}`, ""},
		{"exactly at the size limit", bodyOfSize(limit), strings.Repeat("a", limit-len(`{"name":""}`))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decode(tt.body)
			if err != nil {
				t.Fatal(err)
			}
			if got.Name != tt.want {
				t.Errorf("Name has %d bytes, want %d", len(got.Name), len(tt.want))
			}
		})
	}
}

func TestDecodeRequestInvalid(t *testing.T) {
	tests := []struct {
		name, body string
		want       error
	}{
		{"empty", "", ErrEmptyBody},
		{"only whitespace", " \n\t", ErrEmptyBody},
		{"malformed", `{name}`, ErrInvalidJSON},
		{"cut short", `{"name":"a`, ErrInvalidJSON},
		{"wrong field type", `{"name":1}`, ErrInvalidJSON},
		{"wrong JSON type", `["name"]`, ErrInvalidJSON},
		{"unknown field", `{"name":"a","other":1}`, ErrInvalidJSON},
		{"second JSON value", `{"name":"a"}{"name":"b"}`, ErrInvalidJSON},
		{"text after the value", `{"name":"a"} oops`, ErrInvalidJSON},
		{"value over the size limit", bodyOfSize(limit + 1), ErrBodyTooLarge},
		{"padding over the size limit", `{"name":"a"}` + strings.Repeat(" ", limit), ErrBodyTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decode(tt.body)
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if got != nil {
				t.Errorf("payload = %+v, want nil on error", got)
			}
		})
	}
}

func TestDecodeRequestWithoutBody(t *testing.T) {
	for name, r := range map[string]*http.Request{"nil request": nil, "nil body": {}} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeRequest[payload](httptest.NewRecorder(), r); !errors.Is(err, ErrEmptyBody) {
				t.Errorf("error = %v, want %v", err, ErrEmptyBody)
			}
		})
	}
}

func TestWriteJsonResponse(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteJsonResponse(rec, payload{Name: "ana"}, http.StatusCreated); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	var got payload
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Name != "ana" {
		t.Errorf("body = %q (%v)", rec.Body, err)
	}
}

func TestWriteJsonResponseUnsupportedData(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteJsonResponse(rec, make(chan int), http.StatusOK); err == nil {
		t.Error("want an error for data that JSON cannot represent")
	}
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}

// checkError verifies that the response is exactly {"error": message}.
func checkError(t *testing.T, rec *httptest.ResponseRecorder, status int, message string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d", rec.Code, status)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body %q is not a JSON error: %v", rec.Body, err)
	}
	if len(got) != 1 || got["error"] != message {
		t.Errorf("body = %v, want only error = %q", got, message)
	}
}

func TestWriteErrResponse(t *testing.T) {
	const invalidBody, internal = "invalid request body", "something went wrong"
	wrapped := fmt.Errorf("%w: more detail", apperrors.ErrInvalidExpiration)
	tests := []struct {
		name    string
		err     error
		status  int
		message string
	}{
		{"body too large", ErrBodyTooLarge, http.StatusRequestEntityTooLarge, "request body too large"},
		{"empty body", ErrEmptyBody, http.StatusBadRequest, invalidBody},
		{"parser details are hidden", fmt.Errorf("%w: detail", ErrInvalidJSON), http.StatusBadRequest, invalidBody},
		{"link not found", apperrors.ErrLinkNotFound, http.StatusNotFound, apperrors.ErrLinkNotFound.Error()},
		{"invalid URL", apperrors.ErrInvalidURL, http.StatusBadRequest, apperrors.ErrInvalidURL.Error()},
		{"invalid scheme", apperrors.ErrInvalidURLSchema, http.StatusBadRequest, apperrors.ErrInvalidURLSchema.Error()},
		{"invalid hostname", apperrors.ErrInvalidHostname, http.StatusBadRequest, apperrors.ErrInvalidHostname.Error()},
		{"invalid port", apperrors.ErrInvalidPort, http.StatusBadRequest, apperrors.ErrInvalidPort.Error()},
		{"missing port", apperrors.ErrNoPortFound, http.StatusBadRequest, apperrors.ErrNoPortFound.Error()},
		{"user info", apperrors.ErrNoUserInfo, http.StatusBadRequest, apperrors.ErrNoUserInfo.Error()},
		{"URL too long", apperrors.ErrUrlToBig, http.StatusBadRequest, apperrors.ErrUrlToBig.Error()},
		{"empty URL", apperrors.ErrUrlEmpty, http.StatusBadRequest, apperrors.ErrUrlEmpty.Error()},
		{"wrapped error keeps its detail", wrapped, http.StatusBadRequest, wrapped.Error()},
		{"internal details are hidden", errors.New("password=secret"), http.StatusInternalServerError, internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			WriteErrResponse(rec, tt.err)
			checkError(t, rec, tt.status, tt.message)
		})
	}
}

func TestWriteFixedErrors(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteNotFound(rec)
	checkError(t, rec, http.StatusNotFound, "resource not found")

	rec = httptest.NewRecorder()
	WriteNotMethodNotAllowed(rec)
	checkError(t, rec, http.StatusMethodNotAllowed, "method not allowed")
}

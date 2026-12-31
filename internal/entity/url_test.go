package entity

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"

	apperrors "url_shorter/internal/errors"
)

// urlOfLength returns a valid URL that is exactly n bytes long.
func urlOfLength(n int) string {
	prefix := "https://example.com/"
	return prefix + strings.Repeat("a", n-len(prefix))
}

func TestNewURLValid(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{"http", "http://example.com"},
		{"https with path, query and fragment", "https://example.com/path?q=1#frag"},
		{"uppercase scheme", "HTTPS://example.com"},
		{"lowest port", "http://example.com:1"},
		{"highest port", "http://example.com:65535"},
		{"IPv6 host", "http://[::1]:8080/path"},
		{"maximum length", urlOfLength(2048)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewURL(tt.raw)
			if err != nil {
				t.Fatalf("NewURL(%q) error = %v", tt.raw, err)
			}
			if got.Raw != tt.raw {
				t.Errorf("Raw = %q, want %q", got.Raw, tt.raw)
			}
			want := sha256.Sum256([]byte(tt.raw))
			if !bytes.Equal(got.Hash, want[:]) {
				t.Errorf("Hash = %x, want %x", got.Hash, want)
			}
		})
	}
}

func TestNewURLInvalid(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want error
	}{
		{"empty", "", apperrors.ErrUrlEmpty},
		{"only whitespace", " \t\n", apperrors.ErrUrlEmpty},
		{"one byte over the maximum length", urlOfLength(2049), apperrors.ErrUrlToBig},
		{"unsupported scheme", "ftp://example.com/file", apperrors.ErrInvalidURLSchema},
		{"javascript scheme", "javascript:alert(1)", apperrors.ErrInvalidURLSchema},
		{"path without scheme", "/only/a/path", apperrors.ErrInvalidURLSchema},
		{"missing hostname", "https://", apperrors.ErrInvalidHostname},
		{"port without hostname", "https://:80", apperrors.ErrInvalidHostname},
		{"port zero", "http://example.com:0", apperrors.ErrInvalidPort},
		{"port over the maximum", "http://example.com:65536", apperrors.ErrInvalidPort},
		{"username and password", "https://user:password@example.com", apperrors.ErrNoUserInfo},
		{"username only", "https://user@example.com", apperrors.ErrNoUserInfo},
		{"missing scheme", "example.com", apperrors.ErrInvalidURL},
		{"non-numeric port", "http://example.com:abc", apperrors.ErrInvalidURL},
		{"port overflows an integer", "http://example.com:99999999999999999999", apperrors.ErrInvalidURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewURL(tt.raw)
			if err == nil {
				t.Fatalf("NewURL(%q) = %+v, want an error", tt.raw, got)
			}
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if got != nil {
				t.Errorf("url = %+v, want nil on error", got)
			}
		})
	}
}

func TestNewURLTrimsSurroundingWhitespace(t *testing.T) {
	padded, err := NewURL("  https://example.com ")
	if err != nil {
		t.Fatal(err)
	}
	clean, err := NewURL("https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	if padded.Raw != clean.Raw {
		t.Errorf("Raw = %q, want %q", padded.Raw, clean.Raw)
	}
	if !bytes.Equal(padded.Hash, clean.Hash) {
		t.Error("the same URL with surrounding whitespace has a different hash")
	}
}

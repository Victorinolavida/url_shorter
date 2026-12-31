package entity

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"

	apperrors "url_shorter/internal/errors"
)

// newTestEvent creates an event with a fixed visitor and the given values.
func newTestEvent(linkID int, userAgent, ip string, statusCode int, hasher *IPHasher) (*ClickEvent, error) {
	return NewClickEvent(linkID, userAgent, "Safari", "iOS", "iPhone", "PE", ip, true, statusCode, hasher)
}

func TestNewClickEvent(t *testing.T) {
	hasher := NewIPHasher([]byte("key"))
	got, err := newTestEvent(7, "agent", "192.0.2.1", http.StatusSeeOther, hasher)
	if err != nil {
		t.Fatal(err)
	}
	if got.LinkID != 7 || got.UserAgent != "agent" || got.Browser != "Safari" || got.Os != "iOS" ||
		got.DeviceType != "iPhone" || got.Country != "PE" || !got.IsBot || got.StatusCode != http.StatusSeeOther {
		t.Errorf("unexpected event: %+v", got)
	}
	if !bytes.Equal(got.IPHash, hasher.Hash("192.0.2.1")) {
		t.Errorf("IPHash = %x, want the hashed IP", got.IPHash)
	}
}

func TestNewClickEventLinkID(t *testing.T) {
	if _, err := newTestEvent(1, "", "", http.StatusSeeOther, nil); err != nil {
		t.Errorf("link ID 1: error = %v", err)
	}
	for _, id := range []int{0, -1} {
		if got, err := newTestEvent(id, "", "", http.StatusSeeOther, nil); !errors.Is(err, apperrors.ErrInvalidLinkID) || got != nil {
			t.Errorf("link ID %d: got %+v, %v; want %v", id, got, err, apperrors.ErrInvalidLinkID)
		}
	}
}

// The accepted codes must match the database's chck_click_events_status_code constraint.
func TestNewClickEventStatusCode(t *testing.T) {
	for _, code := range []int{301, 302, 303, 410} {
		if _, err := newTestEvent(1, "", "", code, nil); err != nil {
			t.Errorf("status %d: error = %v", code, err)
		}
	}
	for _, code := range []int{0, 200, 307, 404} {
		if got, err := newTestEvent(1, "", "", code, nil); !errors.Is(err, apperrors.ErrInvalidStatusCode) || got != nil {
			t.Errorf("status %d: got %+v, %v; want %v", code, got, err, apperrors.ErrInvalidStatusCode)
		}
	}
}

func TestNewClickEventWithoutIPHash(t *testing.T) {
	tests := []struct {
		name   string
		ip     string
		hasher *IPHasher
	}{
		{"no hasher", "192.0.2.1", nil},
		{"no key", "192.0.2.1", NewIPHasher(nil)},
		{"no IP", "", NewIPHasher([]byte("key"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newTestEvent(1, "", tt.ip, http.StatusSeeOther, tt.hasher)
			if err != nil {
				t.Fatal(err)
			}
			if got.IPHash != nil {
				t.Errorf("IPHash = %x, want nil", got.IPHash)
			}
		})
	}
}

func TestNewClickEventTruncatesUserAgent(t *testing.T) {
	a := func(n int) string { return strings.Repeat("a", n) }
	tests := []struct {
		name, userAgent, want string
	}{
		{"empty", "", ""},
		{"at the limit", a(512), a(512)},
		{"over the limit", a(513), a(512)},
		{"character ends at the limit", a(510) + "éb", a(510) + "é"},
		{"character cut by the limit is dropped", a(511) + "é", a(511)},
		{"invalid bytes do not count toward the limit", "\xff" + a(512), a(512)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newTestEvent(1, tt.userAgent, "", http.StatusSeeOther, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got.UserAgent != tt.want {
				t.Errorf("UserAgent has %d bytes, want %d", len(got.UserAgent), len(tt.want))
			}
		})
	}
}

// PostgreSQL rejects invalid UTF-8, so one bad byte would lose the click.
func TestNewClickEventRemovesInvalidUTF8(t *testing.T) {
	got, err := NewClickEvent(1, "agent\xff/1", "brow\xffser", "o\xffs", "dev\xffice", "P\xffE",
		"", false, http.StatusSeeOther, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []struct{ name, got, want string }{
		{"UserAgent", got.UserAgent, "agent/1"},
		{"Browser", got.Browser, "browser"},
		{"Os", got.Os, "os"},
		{"DeviceType", got.DeviceType, "device"},
		{"Country", got.Country, "PE"},
	} {
		if field.got != field.want {
			t.Errorf("%s = %q, want %q", field.name, field.got, field.want)
		}
	}
}

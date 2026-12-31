package entity

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	apperrors "url_shorter/internal/errors"
)

func TestNewLink(t *testing.T) {
	const raw = "https://example.com/path"
	future := time.Now().Add(time.Hour)
	for name, expiresAt := range map[string]*time.Time{
		"never expires": nil,
		"expires later": &future,
	} {
		t.Run(name, func(t *testing.T) {
			link, err := NewLink(raw, expiresAt)
			if err != nil {
				t.Fatal(err)
			}
			if link.RawUrl != raw {
				t.Errorf("RawUrl = %q, want %q", link.RawUrl, raw)
			}
			if hash := sha256.Sum256([]byte(raw)); !bytes.Equal(link.HashUrl, hash[:]) {
				t.Errorf("HashUrl = %x, want %x", link.HashUrl, hash)
			}
			if len(link.Code) != 7 {
				t.Errorf("Code = %q, want 7 characters", link.Code)
			}
			if link.ExpiresAt != expiresAt {
				t.Errorf("ExpiresAt = %v, want %v", link.ExpiresAt, expiresAt)
			}
		})
	}
}

func TestNewLinkInvalid(t *testing.T) {
	past := time.Now().Add(-time.Second)
	tests := []struct {
		name      string
		raw       string
		expiresAt *time.Time
		want      error
	}{
		{"invalid URL", "ftp://example.com", nil, apperrors.ErrInvalidURLSchema},
		{"expiration in the past", "https://example.com", &past, apperrors.ErrInvalidExpiration},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			link, err := NewLink(tt.raw, tt.expiresAt)
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if link != nil {
				t.Errorf("link = %+v, want nil on error", link)
			}
		})
	}
}

func TestLinkStatus(t *testing.T) {
	past, future := time.Now().Add(-time.Minute), time.Now().Add(time.Minute)
	tests := []struct {
		name        string
		status      LinkStatus
		expiresAt   *time.Time
		wantActive  bool
		wantExpired bool
		wantErr     error
	}{
		{"active, never expires", ActiveStatus, nil, true, false, nil},
		{"active, not expired yet", ActiveStatus, &future, true, false, nil},
		// The worker has not updated the status yet, but the link must not work.
		{"active, past its expiration", ActiveStatus, &past, true, true, apperrors.ErrLinkExpired},
		{"expired", ExpiredStatus, &past, false, true, apperrors.ErrLinkExpired},
		{"disabled", DisabledStatus, nil, false, false, apperrors.ErrLinkDisabled},
		{"blocked", BlockedStatus, nil, false, false, apperrors.ErrLinkBlocked},
		{"blocked takes priority over expiration", BlockedStatus, &past, false, true, apperrors.ErrLinkBlocked},
		{"unknown status", "other", nil, false, false, apperrors.ErrLinkNotFound},
		{"empty status", "", nil, false, false, apperrors.ErrLinkNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			link := &Link{Status: tt.status, ExpiresAt: tt.expiresAt}
			if got := link.IsActive(); got != tt.wantActive {
				t.Errorf("IsActive() = %v, want %v", got, tt.wantActive)
			}
			if got := link.IsExpired(); got != tt.wantExpired {
				t.Errorf("IsExpired() = %v, want %v", got, tt.wantExpired)
			}
			if err := link.ValidateActive(); !errors.Is(err, tt.wantErr) {
				t.Errorf("ValidateActive() = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// The strings are stored in the database and checked by its chck_status constraint.
func TestLinkStatusString(t *testing.T) {
	for want, status := range map[string]LinkStatus{
		"active":   ActiveStatus,
		"expired":  ExpiredStatus,
		"disabled": DisabledStatus,
		"blocked":  BlockedStatus,
	} {
		if got := status.String(); got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	}
}

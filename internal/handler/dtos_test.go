package handler

import (
	"errors"
	"testing"
	"time"

	apperrors "url_shorter/internal/errors"
)

var invalidExpirations = []string{
	"",
	"abc",
	"24",        // missing unit
	"7d",        // days are not supported by Go durations
	"0s",        // must be positive
	"-1h",       // must be positive
	"99999999h", // overflows time.Duration
}

func TestCalculateExpirationNever(t *testing.T) {
	got, err := CalculateExpiration(nil)
	if err != nil || got != nil {
		t.Errorf("got %v, %v; want no expiration and no error", got, err)
	}
}

func TestCalculateExpirationValid(t *testing.T) {
	for _, expiresIn := range []string{"1s", "30m", "24h", "1h30m", "720h"} {
		t.Run(expiresIn, func(t *testing.T) {
			duration, err := time.ParseDuration(expiresIn)
			if err != nil {
				t.Fatal(err)
			}
			before := time.Now()
			got, err := CalculateExpiration(&expiresIn)
			after := time.Now()
			if err != nil {
				t.Fatal(err)
			}
			if got.Before(before.Add(duration)) || got.After(after.Add(duration)) {
				t.Errorf("expiration = %v, want %v from now", got, duration)
			}
		})
	}
}

func TestCalculateExpirationInvalid(t *testing.T) {
	for _, expiresIn := range invalidExpirations {
		t.Run(expiresIn, func(t *testing.T) {
			got, err := CalculateExpiration(&expiresIn)
			if !errors.Is(err, apperrors.ErrInvalidExpiration) {
				t.Errorf("error = %v, want %v", err, apperrors.ErrInvalidExpiration)
			}
			if got != nil {
				t.Errorf("expiration = %v, want nil on error", got)
			}
		})
	}
}

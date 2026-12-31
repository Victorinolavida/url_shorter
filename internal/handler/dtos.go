package handler

import (
	"fmt"
	"time"

	apperrors "url_shorter/internal/errors"
)

type CreateRequest struct {
	URL       string  `json:"url"`
	ExpiresIn *string `json:"expires_in"`
}

type CreateResponse struct {
	URL       string     `json:"url"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func CalculateExpiration(expiresIn *string) (*time.Time, error) {
	if expiresIn == nil {
		return nil, nil // Never expires
	}

	duration, err := time.ParseDuration(*expiresIn)
	if err != nil || duration <= 0 {
		return nil, fmt.Errorf("%w: expires_in must be a positive duration such as 30m or 24h", apperrors.ErrInvalidExpiration)
	}

	expiresAt := time.Now().Add(duration)
	return &expiresAt, nil
}

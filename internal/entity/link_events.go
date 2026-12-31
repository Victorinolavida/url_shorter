package entity

import (
	"slices"
	"strings"
	"time"

	apperrors "url_shorter/internal/errors"
)

const maxUserAgentSize = 512

var validStatusCode = []int{301, 303, 302, 410}

type ClickEvent struct {
	ID         int
	LinkID     int
	ClickedAt  time.Time
	UserAgent  string
	Browser    string
	Os         string
	DeviceType string
	Country    string
	IPHash     []byte
	IsBot      bool
	StatusCode int
}

func NewClickEvent(
	linkID int,
	userAgent, browser, osReq, deviceType,
	country, ip string, isBot bool, statusCode int,
	hasher *IPHasher,
) (*ClickEvent, error) {
	if linkID <= 0 {
		return nil, apperrors.ErrInvalidLinkID
	}
	if !slices.Contains(validStatusCode, statusCode) {
		return nil, apperrors.ErrInvalidStatusCode
	}
	var ipHash []byte
	if hasher != nil && ip != "" {
		ipHash = hasher.Hash(ip)
	}
	return &ClickEvent{
		LinkID:     linkID,
		UserAgent:  truncateUA(userAgent),
		Browser:    validText(browser),
		Os:         validText(osReq),
		IsBot:      isBot,
		DeviceType: validText(deviceType),
		Country:    validText(country),
		IPHash:     ipHash,
		StatusCode: statusCode,
	}, nil
}

// validText removes invalid UTF-8, which PostgreSQL rejects. These values come
// from request headers, so they can contain any bytes.
func validText(s string) string {
	return strings.ToValidUTF8(s, "")
}

func truncateUA(s string) string {
	s = validText(s)
	if len(s) <= maxUserAgentSize {
		return s
	}
	// cut on a byte boundary, then drop any broken trailing UTF-8
	return validText(s[:maxUserAgentSize])
}

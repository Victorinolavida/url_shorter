package entity

import "time"

type ClickCount struct {
	Label string `json:"label"`
	Total int64  `json:"total"`
}

type LinkStats struct {
	URL       string       `json:"url"`
	Status    string       `json:"status"`
	ExpiresAt *time.Time   `json:"expires_at"`
	Total     int64        `json:"total_clicks"`
	ByDay     []ClickCount `json:"by_day"`
	ByDevice  []ClickCount `json:"by_device"`
}

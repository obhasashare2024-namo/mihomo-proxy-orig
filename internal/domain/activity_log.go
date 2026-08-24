package domain

import "time"

type ActivityLog struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Detail    string    `json:"detail"`
	Tone      string    `json:"tone"`
	CreatedAt time.Time `json:"createdAt"`
}

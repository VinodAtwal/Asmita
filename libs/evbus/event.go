package evbus

import (
	"time"

	"github.com/google/uuid"
)

type Event struct {
	ID       string
	Type     string
	Source   string
	Time     time.Time
	CorrID   string
	TenantID string
	Region   string
	Payload  []byte
}

func NewEvent(eventType, source string) (Event, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Event{}, err
	}
	return Event{
		ID:     id.String(),
		Type:   eventType,
		Source: source,
		Time:   time.Now().UTC(),
	}, nil
}

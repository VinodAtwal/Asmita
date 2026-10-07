package evbus

import (
	"time"

	"github.com/VinodAtwal/Pramanik/libs/ids"
)

type Event struct {
	ID       string
	Type     string
	Source   string
	Time     time.Time
	CorrID   string
	OpID     string
	TenantID string
	Region   string
	Payload  []byte
}

func NewEvent(eventType, source string) (Event, error) {
	id, err := ids.New()
	if err != nil {
		return Event{}, err
	}
	return Event{
		ID:     id,
		Type:   eventType,
		Source: source,
		Time:   time.Now().UTC(),
	}, nil
}

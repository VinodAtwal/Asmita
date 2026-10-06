package evbus

import (
	"testing"
	"time"
)

func TestNewEvent(t *testing.T) {
	e, err := NewEvent("forms.v1.definition.published", "definitions")
	if err != nil {
		t.Fatalf("NewEvent returned error: %v", err)
	}
	if e.ID == "" {
		t.Error("ID is empty")
	}
	if e.Type != "forms.v1.definition.published" {
		t.Errorf("Type = %q", e.Type)
	}
	if e.Source != "definitions" {
		t.Errorf("Source = %q", e.Source)
	}
	if e.Time.IsZero() {
		t.Error("Time is zero")
	}
	if time.Since(e.Time) > time.Minute || e.Time.After(time.Now().UTC().Add(time.Minute)) {
		t.Errorf("Time = %v, not near now", e.Time)
	}
	if e.TenantID != "" || e.Region != "" || e.CorrID != "" {
		t.Error("NewEvent must leave caller-set envelope fields empty")
	}

	e2, err := NewEvent("forms.v1.definition.published", "definitions")
	if err != nil {
		t.Fatalf("second NewEvent returned error: %v", err)
	}
	if e2.ID == e.ID {
		t.Error("IDs must be unique")
	}
}

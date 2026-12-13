package services

import (
	"testing"

	"buildbid/backend/internal/models"
)

func TestNotificationBroker_PublishesToTargetUserOnly(t *testing.T) {
	broker := &NotificationBroker{
		subscribers: make(map[uint]map[chan models.Notification]struct{}),
	}

	ownerCh, unsubOwner := broker.Subscribe(10)
	defer unsubOwner()
	otherCh, unsubOther := broker.Subscribe(20)
	defer unsubOther()

	broker.Publish(models.Notification{
		ID:     1,
		UserID: 10,
		Title:  "New quotation received",
		Body:   "Kuzey Construction submitted a quotation.",
	})

	select {
	case got := <-ownerCh:
		if got.Title != "New quotation received" || got.UserID != 10 {
			t.Fatalf("unexpected notification: %+v", got)
		}
	default:
		t.Fatalf("expected owner channel to receive notification")
	}

	select {
	case unexpected := <-otherCh:
		t.Fatalf("non-target user received notification: %+v", unexpected)
	default:
	}
}

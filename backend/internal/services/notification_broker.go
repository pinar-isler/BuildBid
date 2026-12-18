package services

import (
	"sync"

	"buildbid/backend/internal/models"
)

// NotificationBroker is an in-memory, single-instance fan-out broker that delivers
// newly committed notifications to connected SSE clients per user ID.
type NotificationBroker struct {
	mu          sync.RWMutex
	subscribers map[uint]map[chan models.Notification]struct{}
}

var DefaultNotificationBroker = &NotificationBroker{
	subscribers: make(map[uint]map[chan models.Notification]struct{}),
}

// Subscribe registers a buffered channel for userID and returns an unsubscribe cleanup function.
func (b *NotificationBroker) Subscribe(userID uint) (chan models.Notification, func()) {
	ch := make(chan models.Notification, 16)
	b.mu.Lock()
	if b.subscribers[userID] == nil {
		b.subscribers[userID] = make(map[chan models.Notification]struct{})
	}
	b.subscribers[userID][ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			b.mu.Lock()
			if subs, ok := b.subscribers[userID]; ok {
				delete(subs, ch)
				if len(subs) == 0 {
					delete(b.subscribers, userID)
				}
			}
			b.mu.Unlock()
			close(ch)
		})
	}

	return ch, cleanup
}

// Publish sends a notification to all active SSE subscribers for n.UserID without blocking.
func (b *NotificationBroker) Publish(n models.Notification) {
	if n.UserID == 0 {
		return
	}
	b.mu.RLock()
	subs := b.subscribers[n.UserID]
	for ch := range subs {
		select {
		case ch <- n:
		default:
			// Drop if client buffer is full so uploads never block on slow connections.
		}
	}
	b.mu.RUnlock()
}

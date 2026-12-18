package services

import (
	"sync"

	"buildbid/backend/internal/models"
)

// SSEEvent represents a named real-time server-sent event (e.g., chat.message, chat.read, chat.typing).
type SSEEvent struct {
	Event string
	Data  any
}

// NotificationBroker is an in-memory, single-instance fan-out broker that delivers
// newly committed notifications and real-time events to connected SSE clients per user ID.
type NotificationBroker struct {
	mu          sync.RWMutex
	subscribers map[uint]map[chan models.Notification]struct{}
	eventSubs   map[uint]map[chan SSEEvent]struct{}
}

var DefaultNotificationBroker = &NotificationBroker{
	subscribers: make(map[uint]map[chan models.Notification]struct{}),
	eventSubs:   make(map[uint]map[chan SSEEvent]struct{}),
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

// SubscribeEvents registers a buffered channel for named SSE events for userID.
func (b *NotificationBroker) SubscribeEvents(userID uint) (chan SSEEvent, func()) {
	ch := make(chan SSEEvent, 32)
	b.mu.Lock()
	if b.eventSubs == nil {
		b.eventSubs = make(map[uint]map[chan SSEEvent]struct{})
	}
	if b.eventSubs[userID] == nil {
		b.eventSubs[userID] = make(map[chan SSEEvent]struct{})
	}
	b.eventSubs[userID][ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			b.mu.Lock()
			if subs, ok := b.eventSubs[userID]; ok {
				delete(subs, ch)
				if len(subs) == 0 {
					delete(b.eventSubs, userID)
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

// PublishEvent sends a named SSE event (chat.message, chat.read, chat.typing, etc.) to userID without blocking.
func (b *NotificationBroker) PublishEvent(userID uint, event string, data any) {
	if userID == 0 || event == "" {
		return
	}
	ev := SSEEvent{Event: event, Data: data}
	b.mu.RLock()
	subs := b.eventSubs[userID]
	for ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
	b.mu.RUnlock()
}

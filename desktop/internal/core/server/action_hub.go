package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// ErrNoCardSurface indicates no live inline or desktop WebView surface claimed the action.
var ErrNoCardSurface = errors.New("no live card surface available for action")

// ActionHub routes live UI actions (describe_elements, click_sequence, etc.) from MCP/HTTP callers
// to any active inline poller (Antigravity, DSH, Codex MCP Apps) or desktop SSE subscriber
// (Chalkboard slots & Detached windows), resolving on the first reply.
type ActionHub struct {
	mu            sync.Mutex
	pollWaiters   map[string]map[chan map[string]any]struct{}
	pollQueue     map[string][]map[string]any
	lastPollAt    map[string]time.Time
	sseSubs       map[string]map[chan map[string]any]struct{}
	surfaceNotify map[string]map[chan struct{}]struct{}
	pending       map[string]chan map[string]any
}

// NewActionHub constructs an empty ActionHub.
func NewActionHub() *ActionHub {
	return &ActionHub{
		pollWaiters:   map[string]map[chan map[string]any]struct{}{},
		pollQueue:     map[string][]map[string]any{},
		lastPollAt:    map[string]time.Time{},
		sseSubs:       map[string]map[chan map[string]any]struct{}{},
		surfaceNotify: map[string]map[chan struct{}]struct{}{},
		pending:       map[string]chan map[string]any{},
	}
}

func newActionRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "act-" + hex.EncodeToString(b[:])
}

func (h *ActionHub) notifySurfaceLocked(cardID string) {
	for ch := range h.surfaceNotify[cardID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// SubscribeSSE registers a desktop WebView SSE listener for live ui_action events on cardID.
func (h *ActionHub) SubscribeSSE(cardID string) (<-chan map[string]any, func()) {
	ch := make(chan map[string]any, 8)
	h.mu.Lock()
	if h.sseSubs[cardID] == nil {
		h.sseSubs[cardID] = map[chan map[string]any]struct{}{}
	}
	h.sseSubs[cardID][ch] = struct{}{}
	h.notifySurfaceLocked(cardID)
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if subs := h.sseSubs[cardID]; subs != nil {
			delete(subs, ch)
			if len(subs) == 0 {
				delete(h.sseSubs, cardID)
			}
		}
		h.mu.Unlock()
	}
}

// HasActiveSurface reports whether cardID has either a recent inline poller or an open SSE subscriber.
func (h *ActionHub) HasActiveSurface(cardID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hasActiveSurfaceLocked(cardID)
}

func (h *ActionHub) hasActiveSurfaceLocked(cardID string) bool {
	if len(h.sseSubs[cardID]) > 0 || len(h.pollWaiters[cardID]) > 0 {
		return true
	}
	if ts, ok := h.lastPollAt[cardID]; ok && time.Since(ts) < 6*time.Second {
		return true
	}
	return false
}

func (h *ActionHub) waitForSurface(ctx context.Context, cardID string, maxWait time.Duration) bool {
	h.mu.Lock()
	if h.hasActiveSurfaceLocked(cardID) {
		h.mu.Unlock()
		return true
	}
	ch := make(chan struct{}, 1)
	if h.surfaceNotify[cardID] == nil {
		h.surfaceNotify[cardID] = map[chan struct{}]struct{}{}
	}
	h.surfaceNotify[cardID][ch] = struct{}{}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if m := h.surfaceNotify[cardID]; m != nil {
			delete(m, ch)
			if len(m) == 0 {
				delete(h.surfaceNotify, cardID)
			}
		}
		h.mu.Unlock()
	}()

	timer := time.NewTimer(maxWait)
	defer timer.Stop()
	select {
	case <-ch:
		return true
	case <-timer.C:
		return h.HasActiveSurface(cardID)
	case <-ctx.Done():
		return false
	}
}

// Poll waits up to wait for an incoming ui_action request targeting cardID (used by inline chat frames).
func (h *ActionHub) Poll(ctx context.Context, cardID string, wait time.Duration) (map[string]any, bool) {
	if wait < 100*time.Millisecond {
		wait = 100 * time.Millisecond
	}
	if wait > 3*time.Second {
		wait = 3 * time.Second
	}

	h.mu.Lock()
	h.lastPollAt[cardID] = time.Now()
	h.notifySurfaceLocked(cardID)
	if q := h.pollQueue[cardID]; len(q) > 0 {
		req := q[0]
		h.pollQueue[cardID] = q[1:]
		if len(h.pollQueue[cardID]) == 0 {
			delete(h.pollQueue, cardID)
		}
		h.mu.Unlock()
		return req, true
	}
	ch := make(chan map[string]any, 1)
	if h.pollWaiters[cardID] == nil {
		h.pollWaiters[cardID] = map[chan map[string]any]struct{}{}
	}
	h.pollWaiters[cardID][ch] = struct{}{}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if ws := h.pollWaiters[cardID]; ws != nil {
			delete(ws, ch)
			if len(ws) == 0 {
				delete(h.pollWaiters, cardID)
			}
		}
		h.mu.Unlock()
	}()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case req := <-ch:
		return req, true
	case <-timer.C:
		return nil, false
	case <-ctx.Done():
		return nil, false
	}
}

// Reply resolves an in-flight Dispatch call with the first arriving frame response.
func (h *ActionHub) Reply(requestID string, resp map[string]any) bool {
	if requestID == "" {
		return false
	}
	h.mu.Lock()
	ch := h.pending[requestID]
	if ch != nil {
		delete(h.pending, requestID)
	}
	h.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case ch <- resp:
		return true
	default:
		return false
	}
}

// Dispatch delivers payload to all active surfaces of cardID and awaits the first response.
// If no surface is active after a brief grace window and ensureSurface is provided, it invokes
// ensureSurface(cardID) (e.g. opening an inactive detached desktop card window) and waits for connection.
func (h *ActionHub) Dispatch(
	ctx context.Context,
	cardID string,
	payload map[string]any,
	ensureSurface func(cardID string),
) (map[string]any, error) {
	if !h.HasActiveSurface(cardID) {
		if !h.waitForSurface(ctx, cardID, 350*time.Millisecond) {
			if ensureSurface != nil {
				ensureSurface(cardID)
				if !h.waitForSurface(ctx, cardID, 3500*time.Millisecond) {
					return nil, ErrNoCardSurface
				}
				// Give newly mounted detached iframe a brief beat to bind its load handler.
				time.Sleep(120 * time.Millisecond)
			} else {
				return nil, ErrNoCardSurface
			}
		}
	}

	reqID := newActionRequestID()
	req := make(map[string]any, len(payload)+2)
	for k, v := range payload {
		req[k] = v
	}
	req["cardId"] = cardID
	req["requestId"] = reqID

	replyCh := make(chan map[string]any, 1)
	h.mu.Lock()
	h.pending[reqID] = replyCh

	// Deliver to inline pollers (prefer immediate waiter wakeup, else queue if poller seen recently).
	deliveredPoll := false
	if waiters := h.pollWaiters[cardID]; len(waiters) > 0 {
		for w := range waiters {
			select {
			case w <- req:
				deliveredPoll = true
			default:
			}
		}
	}
	if !deliveredPoll {
		if ts, ok := h.lastPollAt[cardID]; ok && time.Since(ts) < 6*time.Second {
			h.pollQueue[cardID] = append(h.pollQueue[cardID], req)
		}
	}

	// Broadcast to any open desktop SSE subscribers (Detached windows & Chalkboard slots).
	for sub := range h.sseSubs[cardID] {
		select {
		case sub <- req:
		default:
		}
	}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.pending, reqID)
		h.mu.Unlock()
	}()

	select {
	case resp := <-replyCh:
		return resp, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

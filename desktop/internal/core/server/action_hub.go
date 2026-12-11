package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

// ErrNoCardSurface indicates no live inline or desktop WebView surface claimed the action.
var ErrNoCardSurface = errors.New("no live card surface available for action")

const (
	pollClientTTL      = 25 * time.Second
	maxPollClientQueue = 32
)

type pollClient struct {
	waiter   chan map[string]any
	queue    []map[string]any
	lastSeen time.Time
}

// ActionHub routes live UI actions (describe_elements, click_sequence, type_text, etc.) from MCP/HTTP callers
// to every active inline poller (per-clientID fan-out so multiple open chat frames never steal from each other)
// and every desktop SSE subscriber (Infinity Chalkboard slots, Detached windows, hidden audio companions),
// resolving each request on the first arriving response.
type ActionHub struct {
	mu                sync.Mutex
	pollClients       map[string]map[string]*pollClient
	sseSubs           map[string]map[chan map[string]any]struct{}
	surfaceNotify     map[string]map[chan struct{}]struct{}
	sseNotify         map[string]map[chan struct{}]struct{}
	inlineAudioLocked map[string]bool
	pending           map[string]pendingEntry
}

type pendingEntry struct {
	cardID string
	ch     chan map[string]any
}

// NewActionHub constructs an empty ActionHub.
func NewActionHub() *ActionHub {
	return &ActionHub{
		pollClients:       map[string]map[string]*pollClient{},
		sseSubs:           map[string]map[chan map[string]any]struct{}{},
		surfaceNotify:     map[string]map[chan struct{}]struct{}{},
		sseNotify:         map[string]map[chan struct{}]struct{}{},
		inlineAudioLocked: map[string]bool{},
		pending:           map[string]pendingEntry{},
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

func (h *ActionHub) notifySSELocked(cardID string) {
	for ch := range h.sseNotify[cardID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (h *ActionHub) prunePollClientsLocked(cardID string, now time.Time) {
	clients := h.pollClients[cardID]
	if len(clients) == 0 {
		return
	}
	for id, cl := range clients {
		if cl.waiter == nil && now.Sub(cl.lastSeen) > pollClientTTL {
			delete(clients, id)
		}
	}
	if len(clients) == 0 {
		delete(h.pollClients, cardID)
	}
}

// SubscribeSSE registers a desktop WebView SSE listener for live ui_action events on cardID.
func (h *ActionHub) SubscribeSSE(cardID string) (<-chan map[string]any, func()) {
	ch := make(chan map[string]any, 16)
	h.mu.Lock()
	if h.sseSubs[cardID] == nil {
		h.sseSubs[cardID] = map[chan map[string]any]struct{}{}
	}
	h.sseSubs[cardID][ch] = struct{}{}
	h.notifySurfaceLocked(cardID)
	h.notifySSELocked(cardID)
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

// HasSSESurface reports whether cardID currently has at least one connected desktop/direct SSE surface.
func (h *ActionHub) HasSSESurface(cardID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sseSubs[cardID]) > 0
}

// IsInlineAudioLocked reports whether the most recent inline frame report indicated Chromium autoplay lock.
func (h *ActionHub) IsInlineAudioLocked(cardID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.inlineAudioLocked[cardID]
}

// WaitForSSESurface waits up to maxWait for an SSE surface (such as the hidden WKWebView audio companion) to connect.
func (h *ActionHub) WaitForSSESurface(ctx context.Context, cardID string, maxWait time.Duration) bool {
	h.mu.Lock()
	if len(h.sseSubs[cardID]) > 0 {
		h.mu.Unlock()
		return true
	}
	ch := make(chan struct{}, 1)
	if h.sseNotify[cardID] == nil {
		h.sseNotify[cardID] = map[chan struct{}]struct{}{}
	}
	h.sseNotify[cardID][ch] = struct{}{}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if m := h.sseNotify[cardID]; m != nil {
			delete(m, ch)
			if len(m) == 0 {
				delete(h.sseNotify, cardID)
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
		return h.HasSSESurface(cardID)
	case <-ctx.Done():
		return false
	}
}

// HasActiveSurface reports whether cardID has either an active inline poller or an open SSE subscriber.
func (h *ActionHub) HasActiveSurface(cardID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hasActiveSurfaceLocked(cardID)
}

func (h *ActionHub) hasActiveSurfaceLocked(cardID string) bool {
	if len(h.sseSubs[cardID]) > 0 {
		return true
	}
	now := time.Now()
	h.prunePollClientsLocked(cardID, now)
	return len(h.pollClients[cardID]) > 0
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

// Poll waits up to wait for an incoming ui_action request targeting cardID for a specific inline clientID.
func (h *ActionHub) Poll(ctx context.Context, cardID, clientID string, wait time.Duration) (map[string]any, bool) {
	if wait < 100*time.Millisecond {
		wait = 100 * time.Millisecond
	}
	if wait > 10*time.Second {
		wait = 10 * time.Second
	}
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		clientID = "default"
	}

	now := time.Now()
	h.mu.Lock()
	h.prunePollClientsLocked(cardID, now)
	if h.pollClients[cardID] == nil {
		h.pollClients[cardID] = map[string]*pollClient{}
	}
	cl := h.pollClients[cardID][clientID]
	if cl == nil {
		cl = &pollClient{}
		h.pollClients[cardID][clientID] = cl
	}
	cl.lastSeen = now
	h.notifySurfaceLocked(cardID)

	if len(cl.queue) > 0 {
		req := cl.queue[0]
		cl.queue = cl.queue[1:]
		h.mu.Unlock()
		return req, true
	}

	ch := make(chan map[string]any, 1)
	cl.waiter = ch
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if clients := h.pollClients[cardID]; clients != nil {
			if cur := clients[clientID]; cur == cl && cur.waiter == ch {
				cur.waiter = nil
				cur.lastSeen = time.Now()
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
	ent, ok := h.pending[requestID]
	if ok {
		delete(h.pending, requestID)
		if resMap, okRes := resp["result"].(map[string]any); okRes {
			if locked, okLock := resMap["audioLocked"].(bool); okLock {
				h.inlineAudioLocked[ent.cardID] = locked
			}
		}
	}
	h.mu.Unlock()
	if !ok || ent.ch == nil {
		return false
	}
	select {
	case ent.ch <- resp:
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
	now := time.Now()
	h.mu.Lock()
	h.pending[reqID] = pendingEntry{cardID: cardID, ch: replyCh}
	h.prunePollClientsLocked(cardID, now)

	// Fan out to every active inline poller client for cardID.
	for _, cl := range h.pollClients[cardID] {
		if cl.waiter != nil {
			select {
			case cl.waiter <- req:
				cl.waiter = nil
				cl.lastSeen = now
				continue
			default:
			}
		}
		if len(cl.queue) < maxPollClientQueue {
			cl.queue = append(cl.queue, req)
		}
	}

	// Broadcast to any open desktop SSE subscribers (Detached windows, Chalkboard slots, hidden audio).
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

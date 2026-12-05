package web

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/karatekaneen/shoppr/internal/store"
)

// topic names what changed: a shopping list or a to-do list. Their ids come
// from different tables, so the kind keeps them apart.
type topic struct {
	kind byte
	id   int64
}

func listTopic(id int64) topic { return topic{'l', id} }
func todoTopic(id int64) topic { return topic{'t', id} }

// hub fans out "this list changed" signals to the browsers that show a list.
// Signals carry no data: a browser that receives one fetches the list through
// the normal, access-checked routes.
type hub struct {
	mu     sync.Mutex
	subs   map[topic]map[chan struct{}]struct{}
	closed bool
	done   chan struct{}
}

func newHub() *hub {
	return &hub{subs: map[topic]map[chan struct{}]struct{}{}, done: make(chan struct{})}
}

// subscribe returns a channel that receives a value when the list changes,
// and a function that ends the subscription.
func (h *hub) subscribe(listID topic) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[listID] == nil {
		h.subs[listID] = map[chan struct{}]struct{}{}
	}
	h.subs[listID][ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs[listID], ch)
		if len(h.subs[listID]) == 0 {
			delete(h.subs, listID)
		}
	}
}

// publish signals every subscriber of the lists. It never blocks: a
// subscriber that has not yet handled the previous signal gets one signal for
// both.
func (h *hub) publish(listIDs ...topic) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range listIDs {
		for ch := range h.subs[id] {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

// close ends every open event stream, so that the server can shut down.
func (h *hub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		h.closed = true
		close(h.done)
	}
}

// Shutdown ends open event streams. Register it with http.Server.RegisterOnShutdown.
func (s *Server) Shutdown() { s.events.close() }

const eventKeepAlive = 25 * time.Second

// listEvents streams server-sent events for a list: a "change" event whenever
// someone changes it.
func (s *Server) listEvents(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	return s.stream(w, r, listTopic(l.ID), func() bool {
		_, _, err := s.store.ListForUser(r.Context(), u.ID, l.ID)
		return err == nil
	})
}

// todoEvents streams server-sent events for a to-do list.
func (s *Server) todoEvents(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	return s.stream(w, r, todoTopic(l.ID), func() bool {
		_, _, err := s.store.TodoListForUser(r.Context(), u.ID, l.ID)
		return err == nil
	})
}

// stream sends a "change" event whenever the topic changes, as long as
// allowed reports that the user still has access.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, t topic, allowed func() bool) error {
	rc := http.NewResponseController(w)
	// The stream outlives the server's write timeout.
	if err := rc.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	changes, unsubscribe := s.events.subscribe(t)
	defer unsubscribe()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte("retry: 3000\n\n")); err != nil {
		return nil
	}
	if err := rc.Flush(); err != nil {
		return nil
	}

	keepAlive := time.NewTicker(eventKeepAlive)
	defer keepAlive.Stop()
	for {
		var message string
		select {
		case <-r.Context().Done():
			return nil
		case <-s.events.done:
			return nil
		case <-keepAlive.C:
			message = ": keep-alive\n\n"
		case <-changes:
			// Stop as soon as the user loses access, e.g. leaves the household.
			if !allowed() {
				return nil
			}
			message = "event: change\ndata: {}\n\n"
		}
		if _, err := w.Write([]byte(message)); err != nil {
			return nil
		}
		if err := rc.Flush(); err != nil {
			return nil
		}
	}
}

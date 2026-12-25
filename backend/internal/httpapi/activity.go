package httpapi

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/store"
)

// Activity tracking for the dashboard counts.
//
// A person's last-seen time is written at most once an hour, and an API key's
// last-used time at most once an hour. Writes happen after the response is
// finished, with their own short timeout, and a failed write is ignored, so
// tracking never fails or slows a request.

const activityWriteEvery = time.Hour

type activityKey struct{}

type activityMark struct {
	userID string
	key    *store.APIKey
}

func markSeen(r *http.Request, userID string) {
	if m, ok := r.Context().Value(activityKey{}).(*activityMark); ok && userID != "" {
		m.userID = userID
	}
}

func markKeyUsed(r *http.Request, key *store.APIKey) {
	if key != nil {
		audit.MarkViaAPI(r.Context())
	}
	if m, ok := r.Context().Value(activityKey{}).(*activityMark); ok && key != nil {
		k := *key
		m.key = &k
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("hijack not supported")
}

var (
	activityMu   sync.Mutex
	activityLast = map[string]time.Time{}
)

func activityDue(id string, now time.Time) bool {
	activityMu.Lock()
	defer activityMu.Unlock()
	if last, ok := activityLast[id]; ok && now.Sub(last) < activityWriteEvery {
		return false
	}
	activityLast[id] = now
	if len(activityLast) > 20000 {
		for k, v := range activityLast {
			if now.Sub(v) >= activityWriteEvery {
				delete(activityLast, k)
			}
		}
	}
	return true
}

func (s *Server) withActivity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mark := &activityMark{}
		r = r.WithContext(audit.WithViaAPISlot(context.WithValue(r.Context(), activityKey{}, mark)))
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status < 200 || sw.status >= 300 {
			return
		}
		now := time.Now().UTC()
		if mark.key != nil {
			id := "k:" + mark.key.ID
			if !activityDue(id, now) {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := s.Store.TouchAPIKeyUsed(ctx, mark.key.BusinessID, mark.key.ID, now); err != nil {
				activityMu.Lock()
				delete(activityLast, id)
				activityMu.Unlock()
			}
			return
		}
		if mark.userID != "" {
			id := "u:" + mark.userID
			if !activityDue(id, now) {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := s.Store.TouchUserSeen(ctx, mark.userID, now); err != nil {
				activityMu.Lock()
				delete(activityLast, id)
				activityMu.Unlock()
			}
		}
	})
}

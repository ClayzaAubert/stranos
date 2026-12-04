package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"
)

const maxStreamsPerUser = 5

func (s *Server) acquireStream(userID string) bool {
	s.sseMu.Lock()
	defer s.sseMu.Unlock()
	if s.sse == nil {
		s.sse = map[string]int{}
	}
	if s.sse[userID] >= maxStreamsPerUser {
		return false
	}
	s.sse[userID]++
	return true
}

func (s *Server) releaseStream(userID string) {
	s.sseMu.Lock()
	defer s.sseMu.Unlock()
	if s.sse[userID] > 0 {
		s.sse[userID]--
	}
}

type sseWriter struct {
	w http.ResponseWriter
	f http.Flusher
}

func newSSE(w http.ResponseWriter) (*sseWriter, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	f.Flush()
	return &sseWriter{w: w, f: f}, true
}

func (s *sseWriter) send(id int64, name string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if id > 0 {
		if _, err := fmt.Fprintf(s.w, "id: %d\n", id); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, raw); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}

func (s *sseWriter) ping() error {
	if _, err := fmt.Fprintf(s.w, ": ping\n\n"); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}

func (s *Server) handleProjectStream(w http.ResponseWriter, r *http.Request) {
	sw, err := requireUser(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	pr, err := s.ownProject(r, pathID(r, "id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	if !s.acquireStream(sw.User.ID) {
		respondError(w, r, fmt.Errorf("too many streams"))
		return
	}
	defer s.releaseStream(sw.User.ID)
	sse, ok := newSSE(w)
	if !ok {
		respondError(w, r, fmt.Errorf("streaming unsupported"))
		return
	}
	sub := s.Bus.Subscribe(pr.ID, "")
	defer sub.Close()

	_ = sse.send(0, "project.updated", s.projectDTO(r.Context(), pr))
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if err := sse.ping(); err != nil {
				return
			}
		case ev, ok := <-sub.C():
			if !ok {
				return
			}
			name := ev.Name
			switch name {
			case "project.updated":
				if pr, err := s.Store.GetProject(r.Context(), ev.ProjectID); err == nil && pr != nil {
					_ = sse.send(ev.ID, name, s.projectDTO(r.Context(), pr))
				}
			case "release.updated":
				rel := ev.ReleaseID
				if rl, err := s.Store.GetRelease(r.Context(), rel); err == nil && rl != nil {
					_ = sse.send(ev.ID, name, releaseDTO(rl, pr.ActiveReleaseID))
				}
			case "release.event", "log":
				_ = sse.send(ev.ID, name, ev.Data)
			default:
				_ = sse.send(ev.ID, name, ev.Data)
			}
		}
	}
}

func (s *Server) handleReleaseStream(w http.ResponseWriter, r *http.Request) {
	rel, pr, err := s.loadReleaseForUser(r, pathID(r, "rid"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	sw := sessionFrom(r.Context())
	if !s.acquireStream(sw.User.ID) {
		respondError(w, r, fmt.Errorf("too many streams"))
		return
	}
	defer s.releaseStream(sw.User.ID)
	sse, ok := newSSE(w)
	if !ok {
		respondError(w, r, fmt.Errorf("streaming unsupported"))
		return
	}
	wantLogs := r.URL.Query().Get("logs") == "1"
	sub := s.Bus.Subscribe(rel.ProjectID, rel.ID)
	defer sub.Close()

	lastID, _ := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64)
	if evs, err := s.Store.ListEvents(r.Context(), rel.ID, lastID, 500); err == nil {
		for _, e := range evs {
			_ = sse.send(e.ID, "release.event", map[string]any{
				"release_id": rel.ID, "stage": e.Stage, "level": e.Level, "message": e.Message, "created_at": ts(e.CreatedAt),
			})
		}
	}
	var logOffset int64
	if wantLogs {
		if data, err := s.Pipeline.ReadLogs(r.Context(), rel.ID, 0); err == nil && len(data) > 0 {
			lines := splitLines(string(data))
			_ = sse.send(0, "log", map[string]any{"offset": int64(len(data)), "lines": lines})
			logOffset = int64(len(data))
		}
	}
	_ = sse.send(0, "release.updated", releaseDTO(rel, pr.ActiveReleaseID))
	if isFinal(rel.Status) {
		_ = sse.send(0, "end", map[string]any{"release_id": rel.ID, "status": rel.Status})
		return
	}

	heartbeat := time.NewTicker(15 * time.Second)
	logTick := time.NewTicker(time.Second)
	defer heartbeat.Stop()
	defer logTick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if err := sse.ping(); err != nil {
				return
			}
		case <-logTick.C:
			if !wantLogs {
				continue
			}
			st, err := os.Stat(logPath(s.Cfg.BuildLogDir, rel.ID))
			if err != nil || st.Size() <= logOffset {
				continue
			}
			data, err := s.Pipeline.ReadLogs(r.Context(), rel.ID, logOffset)
			if err != nil || len(data) == 0 {
				continue
			}
			logOffset += int64(len(data))
			_ = sse.send(0, "log", map[string]any{"offset": logOffset, "lines": splitLines(string(data))})
		case ev, ok := <-sub.C():
			if !ok {
				return
			}
			if ev.Name == "log" && !wantLogs {
				continue
			}
			if ev.Name == "release.updated" {
				if rl, err := s.Store.GetRelease(r.Context(), rel.ID); err == nil && rl != nil {
					_ = sse.send(ev.ID, "release.updated", releaseDTO(rl, pr.ActiveReleaseID))
					if isFinal(rl.Status) {
						_ = sse.send(0, "end", map[string]any{"release_id": rl.ID, "status": rl.Status})
						return
					}
				}
				continue
			}
			_ = sse.send(ev.ID, ev.Name, ev.Data)
		}
	}
}

func splitLines(s string) []string {
	lines := []string{}
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func logPath(dir, id string) string {
	return dir + string(os.PathSeparator) + id + ".log"
}

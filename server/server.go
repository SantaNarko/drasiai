package main

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFiles embed.FS

type Server struct {
	hub   *Hub
	limMu sync.Mutex
	lim   map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func NewServer() *Server { return &Server{hub: NewHub(), lim: map[string]*bucket{}} }

func clientIP(r *http.Request) string {
	// behind Tailscale Funnel / a proxy the real address is in X-Forwarded-For
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		return strings.TrimSpace(strings.Split(f, ",")[0])
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// allow about 4 actions a second per address, bursts of 20
func (s *Server) allow(r *http.Request) bool {
	ip := clientIP(r)
	s.limMu.Lock()
	defer s.limMu.Unlock()
	b := s.lim[ip]
	now := time.Now()
	if b == nil {
		b = &bucket{tokens: 20, last: now}
		s.lim[ip] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * 4
	if b.tokens > 20 {
		b.tokens = 20
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (s *Server) cleanLoop() {
	for range time.Tick(time.Minute) {
		s.hub.Clean()
		s.limMu.Lock()
		for ip, b := range s.lim {
			if time.Since(b.last) > 10*time.Minute {
				delete(s.lim, ip)
			}
		}
		s.limMu.Unlock()
	}
}

func cors(w http.ResponseWriter) {
	// the apps (and the web page from another address) talk to this server, without cookies
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFiles, "web")
	static := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		writeJSON(w, 200, map[string]any{"app": "drasiai", "version": version, "rooms": s.hub.Count()})
	})
	mux.HandleFunc("/api/events", s.events)
	mux.HandleFunc("/api/", s.api)
	return mux
}

type req struct {
	Room   string `json:"room"`
	Token  string `json:"token"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
	Lang   string `json:"lang"`
	Level  int    `json:"level"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Result string `json:"result"`
	ID     string `json:"id"`
	Mode   string `json:"mode"`
	Write  *bool  `json:"write"`
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	cors(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	if r.Method != http.MethodPost {
		fail(w, 405, errBadState)
		return
	}
	if !s.allow(r) {
		fail(w, 429, errTooFast)
		return
	}
	var q req
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&q); err != nil {
		fail(w, 400, err)
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/api/")
	switch action {
	case "create":
		room, p, err := s.hub.Create(q.Name, q.Avatar, q.Lang, q.Level, q.Mode, q.Write != nil && *q.Write)
		if err != nil {
			fail(w, 503, err)
			return
		}
		writeJSON(w, 200, map[string]string{"room": room.Code, "token": p.token, "id": p.ID})
		return
	case "join":
		room, p, err := s.hub.Join(q.Room, q.Name, q.Avatar)
		if err != nil {
			code := 400
			if err == errNoRoom {
				code = 404
			}
			fail(w, code, err)
			return
		}
		writeJSON(w, 200, map[string]string{"room": room.Code, "token": p.token, "id": p.ID})
		return
	}
	room := s.hub.Get(q.Room)
	if room == nil {
		fail(w, 404, errNoRoom)
		return
	}
	room.mu.Lock()
	defer room.mu.Unlock()
	p := room.byToken(q.Token)
	if p == nil {
		fail(w, 403, errGone)
		return
	}
	p.lastSeen = time.Now()
	var err error
	switch action {
	case "start":
		err = room.Start(p)
	case "spin":
		err = room.Spin(p)
	case "choose":
		err = room.Choose(p, q.Kind)
	case "finish":
		err = room.Finish(p, q.Result)
	case "custom":
		err = room.AddCustom(p, q.Kind, q.Text)
	case "settings":
		err = room.Settings(p, q.Lang, q.Level, q.Mode, q.Write)
	case "write":
		err = room.WriteTask(p, q.Text)
	case "deck":
		err = room.UseDeck(p)
	case "kick":
		err = room.Kick(p, q.ID)
	case "leave":
		room.Leave(p)
	case "state":
	default:
		fail(w, 404, errBadState)
		return
	}
	if err != nil {
		fail(w, 409, err)
		return
	}
	if action == "leave" {
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, 200, room.viewFor(p))
}

// events streams the room to one player (Server-Sent Events): a full state every time something changes
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	cors(w)
	room := s.hub.Get(r.URL.Query().Get("room"))
	if room == nil {
		fail(w, 404, errNoRoom)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, errBadState)
		return
	}
	tok := r.URL.Query().Get("token")
	room.mu.Lock()
	p := room.byToken(tok)
	if p == nil {
		room.mu.Unlock()
		fail(w, 403, errGone)
		return
	}
	ch := make(chan struct{}, 1)
	room.subs[ch] = true
	p.conns++
	room.changed() // everyone sees this player online
	room.mu.Unlock()
	defer func() {
		room.mu.Lock()
		delete(room.subs, ch)
		p.conns--
		p.lastSeen = time.Now()
		room.changed()
		room.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	send := func() bool {
		room.mu.Lock()
		if p.token != tok { // removed from the room
			room.mu.Unlock()
			_, _ = w.Write([]byte("event: gone\ndata: {}\n\n"))
			fl.Flush()
			return false
		}
		b, _ := json.Marshal(room.viewFor(p))
		room.mu.Unlock()
		if _, err := w.Write([]byte("data: " + string(b) + "\n\n")); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	if !send() {
		return
	}
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			time.Sleep(30 * time.Millisecond) // join quick changes into one update
			select {
			case <-ch:
			default:
			}
			if !send() {
				return
			}
		case <-ping.C:
			if _, err := w.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// viewFor marks who is online and builds the view (caller holds room.mu)
func (r *Room) viewFor(p *Player) View {
	for _, q := range r.Players {
		q.Online = q.conns > 0
	}
	return r.View(p)
}

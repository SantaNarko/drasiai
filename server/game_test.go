package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func post(t *testing.T, url string, body map[string]any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	r, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(r.Body).Decode(&m)
	return r.StatusCode, m
}

func TestDecks(t *testing.T) {
	for _, l := range []string{"lt", "en"} {
		a, b, c := len(Deck(l, 14, "truth")), len(Deck(l, 16, "truth")), len(Deck(l, 18, "truth"))
		if !(a >= 20 && b > a && c > b) {
			t.Fatalf("%s truths %d %d %d", l, a, b, c)
		}
		if len(Deck(l, 18, "dare")) < 40 || len(Deck(l, 14, "pair")) < 15 || len(Deck(l, 18, "pair")) <= len(Deck(l, 16, "pair")) {
			t.Fatal("dares or pairs")
		}
	}
}

func TestGame(t *testing.T) {
	s := NewServer()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	_, c := post(t, ts.URL+"/api/create", map[string]any{"name": "Vakaris", "avatar": "😎", "lang": "lt", "level": 16})
	room, host := c["room"].(string), c["token"].(string)
	if len(room) != 4 {
		t.Fatal(c)
	}
	code, _ := post(t, ts.URL+"/api/join", map[string]any{"room": "ZZZZ", "name": "x"})
	if code != 404 {
		t.Fatal("no room", code)
	}
	_, j := post(t, ts.URL+"/api/join", map[string]any{"room": strings.ToLower(room), "name": "Ąžuolas", "avatar": "🐻"})
	guest := j["token"].(string)
	code, _ = post(t, ts.URL+"/api/join", map[string]any{"room": room, "name": "ąžuolas"})
	if code != 400 {
		t.Fatal("same name allowed", code)
	}
	// stream
	resp, err := http.Get(ts.URL + "/api/events?room=" + room + "&token=" + guest)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rd := bufio.NewReader(resp.Body)
	line, _ := rd.ReadString('\n')
	if !strings.HasPrefix(line, "data: ") || !strings.Contains(line, `"phase":"lobby"`) || strings.Contains(line, guest) {
		t.Fatal("stream", line)
	}
	code, _ = post(t, ts.URL+"/api/start", map[string]any{"room": room, "token": guest})
	if code != 409 {
		t.Fatal("guest started", code)
	}
	post(t, ts.URL+"/api/custom", map[string]any{"room": room, "token": guest, "kind": "dare", "text": "  Sušok\tpolką  "})
	_, st := post(t, ts.URL+"/api/start", map[string]any{"room": room, "token": host})
	if st["phase"] != "result" {
		t.Fatal(st)
	}
	_, st = post(t, ts.URL+"/api/spin", map[string]any{"room": room, "token": host})
	if st["phase"] != "spinning" {
		t.Fatal(st)
	}
	turn := st["turn"].(string)
	if turn != j["id"] {
		t.Fatal("spinner picked itself")
	}
	code, _ = post(t, ts.URL+"/api/choose", map[string]any{"room": room, "token": guest, "kind": "dare"})
	if code != 409 {
		t.Fatal("chose while spinning")
	}
	time.Sleep(spinTime + 200*time.Millisecond)
	code, _ = post(t, ts.URL+"/api/choose", map[string]any{"room": room, "token": host, "kind": "dare"})
	if code != 409 {
		t.Fatal("host chose for guest")
	}
	_, st = post(t, ts.URL+"/api/choose", map[string]any{"room": room, "token": guest, "kind": "dare"})
	card := st["card"].(map[string]any)
	if st["phase"] != "task" || card["kind"] != "dare" || card["text"] == "" {
		t.Fatal(st)
	}
	_, st = post(t, ts.URL+"/api/finish", map[string]any{"room": room, "token": guest, "result": "done"})
	ps := st["players"].([]any)
	if ps[1].(map[string]any)["score"].(float64) != 2 || st["spinner"] != j["id"] {
		t.Fatal(st)
	}
	// stream got updates and shows the guest online
	deadline := time.Now().Add(2 * time.Second)
	seen := false
	for time.Now().Before(deadline) && !seen {
		l, _ := rd.ReadString('\n')
		if strings.Contains(l, `"online":true`) && strings.Contains(l, `"phase":"result"`) {
			seen = true
		}
	}
	if !seen {
		t.Fatal("no live update")
	}
	// own tasks never go to the writer
	r := s.hub.Get(room)
	r.mu.Lock()
	for i := 0; i < 200; i++ {
		c := r.draw("dare", j["id"].(string))
		if c.Custom {
			t.Fatal("got own custom task")
		}
	}
	got := false
	for i := 0; i < 300 && !got; i++ {
		c := r.draw("dare", "someone-else")
		got = c.Custom && c.Text == "Sušok polką" && c.By == "Ąžuolas"
		delete(r.used, "c:Sušok polką")
	}
	r.mu.Unlock()
	if !got {
		t.Fatal("custom task never drawn")
	}
	// leaving host passes host on
	post(t, ts.URL+"/api/leave", map[string]any{"room": room, "token": host})
	r.mu.Lock()
	if r.HostID != j["id"] || r.Phase != "lobby" {
		t.Fatal("host not passed", r.HostID, r.Phase)
	}
	r.mu.Unlock()
}

func TestBottleAndWriting(t *testing.T) {
	h := NewHub()
	r, a, _ := h.Create("A", "", "lt", 14, "bottle", true)
	_, b, _ := h.Join(r.Code, "B", "")
	r.mu.Lock()
	if err := r.Start(a); err != nil {
		t.Fatal(err)
	}
	if err := r.Spin(a); err != nil {
		t.Fatal(err)
	}
	r.mu.Unlock()
	time.Sleep(spinTime + 150*time.Millisecond)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Phase != "writing" || r.Card.Kind != "pair" || r.Pair != a.ID || r.Turn != b.ID {
		t.Fatal("bottle", r.Phase, r.Card, r.Pair)
	}
	if err := r.WriteTask(b, "x"); err != errNotYou {
		t.Fatal("B wrote own task", err)
	}
	if err := r.WriteTask(a, "  Sušokite  tango "); err != nil || r.Card.Text != "Sušokite tango" || r.Phase != "task" || r.Card.By != "A" {
		t.Fatal(err, r.Card)
	}
	if err := r.Finish(a, "done"); err != nil { // the partner may finish a pair task
		t.Fatal(err)
	}
	if a.Score != 1 || b.Score != 1 || r.Spinner != b.ID {
		t.Fatal("scores", a.Score, b.Score)
	}
	// truth/dare with writing: deck button works
	r.Mode = "td"
	_ = r.Spin(b)
	r.Phase = "choosing"
	if err := r.Choose(a, "truth"); err != nil || r.Phase != "writing" {
		t.Fatal(err, r.Phase)
	}
	if err := r.UseDeck(a); err != nil || r.Card.Text == "" || r.Card.Custom {
		t.Fatal(err, r.Card)
	}
}

func TestClean(t *testing.T) {
	if got := clean("  a‮b\x00c   d ", 20); got != "a b c d" {
		t.Fatalf("%q", got)
	}
	if got := clean(strings.Repeat("ž", 50), 20); len([]rune(got)) != 20 {
		t.Fatal(got)
	}
}

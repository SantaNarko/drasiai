package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxRooms    = 300
	maxPlayers  = 16
	maxCustom   = 200
	roomIdle    = 3 * time.Hour
	spinTime    = 3200 * time.Millisecond
	codeLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ" // no I or O, they look like 1 and 0
)

type Player struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Avatar   string `json:"avatar"`
	Score    int    `json:"score"`
	Truths   int    `json:"truths"`
	Dares    int    `json:"dares"`
	Skips    int    `json:"skips"`
	Online   bool   `json:"online"`
	token    string
	conns    int
	lastSeen time.Time
}

type Card struct {
	Kind   string `json:"kind"` // truth | dare | pair (spin the bottle: two players together)
	Text   string `json:"text"`
	Custom bool   `json:"custom"`
	By     string `json:"by,omitempty"`
}

type Room struct {
	mu       sync.Mutex
	Code     string
	Lang     string
	Level    int    // 14, 16 or 18
	Mode     string // td (truth or dare) | bottle (spin the bottle) | mix
	Write    bool   // the spinner writes the question instead of a card
	HostID   string
	Players  []*Player
	Phase    string // lobby | spinning | choosing | writing | task | result
	Pair     string // spin the bottle: the player who spun and does the task together with Turn
	Turn     string // player who has to answer
	Spinner  string // player who may spin next
	Card     *Card
	Result   string // done | skip
	SpinAt   int64
	Round    int
	Custom   []Card
	used     map[string]bool
	version  int
	lastAct  time.Time
	subs     map[chan struct{}]bool
	spinTmr  *time.Timer
	History  []string
}

type Hub struct {
	mu    sync.Mutex
	rooms map[string]*Room
}

func NewHub() *Hub { return &Hub{rooms: map[string]*Room{}} }

func randID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func randInt(n int) int {
	if n <= 1 {
		return 0
	}
	v, _ := rand.Int(rand.Reader, big.NewInt(int64(n)))
	return int(v.Int64())
}

// clean trims, removes control characters and limits the length (in letters, not bytes)
func clean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return s
}

func cleanAvatar(a string) string {
	a = strings.TrimSpace(a)
	if a == "" || utf8.RuneCountInString(a) > 8 || len(a) > 32 {
		return "🙂"
	}
	return a
}

var (
	errNoRoom   = errors.New("room not found")
	errFull     = errors.New("room is full")
	errTooMany  = errors.New("too many rooms right now, try again later")
	errNotYou   = errors.New("not your turn")
	errNotHost  = errors.New("only the host can do that")
	errBadState = errors.New("not now")
	errName     = errors.New("name taken")
	errEmpty    = errors.New("empty")
)

func normMode(m string) string {
	switch m {
	case "bottle", "mix":
		return m
	}
	return "td"
}

func (h *Hub) Create(name, avatar, lang string, level int, mode string, write bool) (*Room, *Player, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.rooms) >= maxRooms {
		return nil, nil, errTooMany
	}
	code := ""
	for i := 0; i < 50; i++ {
		var sb strings.Builder
		for j := 0; j < 4; j++ {
			sb.WriteByte(codeLetters[randInt(len(codeLetters))])
		}
		if _, ok := h.rooms[sb.String()]; !ok {
			code = sb.String()
			break
		}
	}
	if code == "" {
		return nil, nil, errTooMany
	}
	r := &Room{Code: code, Lang: normLang(lang), Level: normLevel(level), Mode: normMode(mode), Write: write, Phase: "lobby", used: map[string]bool{}, subs: map[chan struct{}]bool{}, lastAct: time.Now()}
	p := newPlayer(name, avatar)
	r.Players = []*Player{p}
	r.HostID = p.ID
	r.Spinner = p.ID
	h.rooms[code] = r
	return r, p, nil
}

func newPlayer(name, avatar string) *Player {
	name = clean(name, 20)
	if name == "" {
		name = "?"
	}
	return &Player{ID: randID(6), Name: name, Avatar: cleanAvatar(avatar), token: randID(16), lastSeen: time.Now()}
}

func normLang(l string) string {
	if l == "en" {
		return "en"
	}
	return "lt"
}

func normLevel(l int) int {
	switch {
	case l >= 18:
		return 18
	case l >= 16:
		return 16
	}
	return 14
}

func (h *Hub) Get(code string) *Room {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rooms[strings.ToUpper(strings.TrimSpace(code))]
}

func (h *Hub) Join(code, name, avatar string) (*Room, *Player, error) {
	r := h.Get(code)
	if r == nil {
		return nil, nil, errNoRoom
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.Players) >= maxPlayers {
		return nil, nil, errFull
	}
	p := newPlayer(name, avatar)
	for _, q := range r.Players {
		if strings.EqualFold(q.Name, p.Name) {
			return nil, nil, errName
		}
	}
	r.Players = append(r.Players, p)
	r.log("join", p.Name)
	r.changed()
	return r, p, nil
}

// Clean removes rooms nobody has used for a while
func (h *Hub) Clean() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for code, r := range h.rooms {
		r.mu.Lock()
		idle := time.Since(r.lastAct) > roomIdle
		empty := true
		for _, p := range r.Players {
			if p.conns > 0 || time.Since(p.lastSeen) < 10*time.Minute {
				empty = false
			}
		}
		r.mu.Unlock()
		if idle || (empty && time.Since(r.lastAct) > 30*time.Minute) {
			delete(h.rooms, code)
		}
	}
}

func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.rooms)
}

// ----- inside a room (callers hold r.mu) -----

func (r *Room) byToken(tok string) *Player {
	for _, p := range r.Players {
		if p.token == tok && tok != "" {
			return p
		}
	}
	return nil
}

func (r *Room) byID(id string) *Player {
	for _, p := range r.Players {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (r *Room) changed() {
	r.version++
	r.lastAct = time.Now()
	for ch := range r.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (r *Room) log(kind, text string) {
	r.History = append(r.History, kind+"\x1f"+text)
	if len(r.History) > 30 {
		r.History = r.History[len(r.History)-30:]
	}
}

func (r *Room) Start(p *Player) error {
	if p.ID != r.HostID {
		return errNotHost
	}
	if r.Phase != "lobby" {
		return errBadState
	}
	if len(r.Players) < 2 {
		return errors.New("need at least 2 players")
	}
	r.Phase = "result" // waiting for the first spin
	r.Spinner = p.ID
	r.changed()
	return nil
}

func (r *Room) Spin(p *Player) error {
	if r.Phase != "result" {
		return errBadState
	}
	if p.ID != r.Spinner && p.ID != r.HostID {
		return errNotYou
	}
	if len(r.Players) < 2 {
		return errors.New("need at least 2 players")
	}
	// pick someone else than the spinner; prefer players who had fewer turns
	cands := []*Player{}
	minTurns := 1 << 30
	for _, q := range r.Players {
		if q.ID == r.Spinner {
			continue
		}
		t := q.Truths + q.Dares + q.Skips
		if t < minTurns {
			minTurns = t
		}
	}
	for _, q := range r.Players {
		if q.ID != r.Spinner && q.Truths+q.Dares+q.Skips <= minTurns+1 {
			cands = append(cands, q)
		}
	}
	t := cands[randInt(len(cands))]
	r.Turn = t.ID
	r.Phase = "spinning"
	r.Card = nil
	r.Pair = ""
	r.Result = ""
	r.Round++
	r.SpinAt = time.Now().UnixMilli()
	round := r.Round
	if r.spinTmr != nil {
		r.spinTmr.Stop()
	}
	r.spinTmr = time.AfterFunc(spinTime, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.Phase == "spinning" && r.Round == round {
			if r.Mode == "bottle" || (r.Mode == "mix" && randInt(3) == 0) {
				r.Pair = r.Spinner
				r.startTask("pair")
			} else {
				r.Phase = "choosing"
			}
			r.changed()
		}
	})
	r.changed()
	return nil
}

func (r *Room) Choose(p *Player, kind string) error {
	if r.Phase != "choosing" {
		return errBadState
	}
	if p.ID != r.Turn {
		return errNotYou
	}
	if kind != "truth" && kind != "dare" {
		return errBadState
	}
	r.startTask(kind)
	r.changed()
	return nil
}

// startTask either lets the spinner write the question or takes a card
func (r *Room) startTask(kind string) {
	if r.Write {
		r.Card = &Card{Kind: kind}
		r.Phase = "writing"
		return
	}
	r.Card = r.draw(kind, r.Turn)
	r.Phase = "task"
}

// WriteTask: the spinner (or the host) writes the question for this turn
func (r *Room) WriteTask(p *Player, text string) error {
	if r.Phase != "writing" || r.Card == nil {
		return errBadState
	}
	if p.ID != r.Spinner && p.ID != r.HostID {
		return errNotYou
	}
	text = clean(text, 200)
	if text == "" {
		return errEmpty
	}
	r.Card = &Card{Kind: r.Card.Kind, Text: text, Custom: true, By: p.Name}
	r.Phase = "task"
	r.changed()
	return nil
}

// UseDeck: while writing, take a card from the deck instead
func (r *Room) UseDeck(p *Player) error {
	if r.Phase != "writing" || r.Card == nil {
		return errBadState
	}
	if p.ID != r.Spinner && p.ID != r.HostID && p.ID != r.Turn {
		return errNotYou
	}
	r.Card = r.draw(r.Card.Kind, r.Turn)
	r.Phase = "task"
	r.changed()
	return nil
}

func (r *Room) draw(kind, forID string) *Card {
	// player-written tasks first come up about a third of the time (never your own)
	var mine []Card
	for _, c := range r.Custom {
		if c.Kind == kind && c.By != forID && !r.used["c:"+c.Text] {
			mine = append(mine, c)
		}
	}
	if len(mine) > 0 && randInt(3) == 0 {
		c := mine[randInt(len(mine))]
		r.used["c:"+c.Text] = true
		by := r.byID(c.By)
		name := ""
		if by != nil {
			name = by.Name
		}
		return &Card{Kind: kind, Text: c.Text, Custom: true, By: name}
	}
	deck := Deck(r.Lang, r.Level, kind)
	fresh := []string{}
	for _, t := range deck {
		if !r.used[t] {
			fresh = append(fresh, t)
		}
	}
	if len(fresh) == 0 { // everything was used: start the deck again
		for _, t := range deck {
			delete(r.used, t)
		}
		fresh = deck
	}
	t := fresh[randInt(len(fresh))]
	r.used[t] = true
	return &Card{Kind: kind, Text: t}
}

func (r *Room) Finish(p *Player, result string) error {
	if r.Phase != "task" || r.Card == nil {
		return errBadState
	}
	if p.ID != r.Turn && p.ID != r.HostID && !(r.Card.Kind == "pair" && p.ID == r.Pair) {
		return errNotYou
	}
	t := r.byID(r.Turn)
	if t == nil {
		return errBadState
	}
	switch result {
	case "done":
		if r.Card.Kind == "pair" {
			t.Score++
			t.Dares++
			if pr := r.byID(r.Pair); pr != nil {
				pr.Score++
			}
		} else if r.Card.Kind == "dare" {
			t.Score += 2
			t.Dares++
		} else {
			t.Score++
			t.Truths++
		}
	case "skip":
		t.Score--
		t.Skips++
	default:
		return errBadState
	}
	r.Result = result
	r.Phase = "result"
	r.Spinner = t.ID // the one who answered spins next
	r.log(result, t.Name)
	r.changed()
	return nil
}

func (r *Room) AddCustom(p *Player, kind, text string) error {
	text = clean(text, 200)
	if text == "" {
		return errEmpty
	}
	if kind != "truth" && kind != "dare" && kind != "pair" {
		return errBadState
	}
	n := 0
	for _, c := range r.Custom {
		if c.By == p.ID {
			n++
		}
		if strings.EqualFold(c.Text, text) {
			return nil
		}
	}
	if n >= 30 || len(r.Custom) >= maxCustom {
		return errors.New("too many own tasks")
	}
	r.Custom = append(r.Custom, Card{Kind: kind, Text: text, Custom: true, By: p.ID})
	r.changed()
	return nil
}

func (r *Room) Settings(p *Player, lang string, level int, mode string, write *bool) error {
	if p.ID != r.HostID {
		return errNotHost
	}
	if mode != "" {
		r.Mode = normMode(mode)
	}
	if write != nil {
		r.Write = *write
	}
	if lang != "" {
		r.Lang = normLang(lang)
	}
	if level != 0 {
		r.Level = normLevel(level)
	}
	r.changed()
	return nil
}

func (r *Room) Kick(p *Player, id string) error {
	if p.ID != r.HostID {
		return errNotHost
	}
	if id == p.ID {
		return errBadState
	}
	r.remove(id)
	return nil
}

func (r *Room) Leave(p *Player) { r.remove(p.ID) }

func (r *Room) remove(id string) {
	out := r.Players[:0]
	var gone *Player
	for _, q := range r.Players {
		if q.ID == id {
			gone = q
			continue
		}
		out = append(out, q)
	}
	r.Players = out
	if gone == nil {
		return
	}
	gone.token = "" // its stream closes on the next update
	r.log("leave", gone.Name)
	if len(r.Players) == 0 {
		r.changed()
		return
	}
	if r.HostID == id {
		r.HostID = r.Players[0].ID
	}
	if r.Spinner == id {
		r.Spinner = r.HostID
	}
	if (r.Turn == id || r.Pair == id) && r.Phase != "lobby" {
		r.Phase = "result"
		r.Card = nil
		r.Spinner = r.HostID
	}
	if len(r.Players) < 2 && r.Phase != "lobby" {
		r.Phase = "lobby"
		r.Card = nil
	}
	r.changed()
}

// View is what every player sees (no tokens)
type View struct {
	Code    string    `json:"code"`
	Lang    string    `json:"lang"`
	Level   int       `json:"level"`
	Mode    string    `json:"mode"`
	Write   bool      `json:"write"`
	Pair    string    `json:"pair"`
	Host    string    `json:"host"`
	Players []*Player `json:"players"`
	Phase   string    `json:"phase"`
	Turn    string    `json:"turn"`
	Spinner string    `json:"spinner"`
	Card    *Card     `json:"card"`
	Result  string    `json:"result"`
	SpinAt  int64     `json:"spinAt"`
	SpinMs  int64     `json:"spinMs"`
	Now     int64     `json:"now"`
	Round   int       `json:"round"`
	Custom  int       `json:"custom"`
	Mine    []Card    `json:"mine"`
	You     string    `json:"you"`
	Version int       `json:"version"`
	Log     []string  `json:"log"`
}

func (r *Room) View(p *Player) View {
	mine := []Card{}
	for _, c := range r.Custom {
		if c.By == p.ID {
			mine = append(mine, Card{Kind: c.Kind, Text: c.Text})
		}
	}
	return View{Code: r.Code, Lang: r.Lang, Level: r.Level, Mode: r.Mode, Write: r.Write, Pair: r.Pair, Host: r.HostID, Players: r.Players, Phase: r.Phase, Turn: r.Turn,
		Spinner: r.Spinner, Card: r.Card, Result: r.Result, SpinAt: r.SpinAt, SpinMs: spinTime.Milliseconds(), Now: time.Now().UnixMilli(),
		Round: r.Round, Custom: len(r.Custom), Mine: mine, You: p.ID, Version: r.version, Log: r.History}
}

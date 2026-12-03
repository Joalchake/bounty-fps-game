package main

import (
	"io"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

const maxRooms = 128

type browserRoom struct {
	*match
	codeIndex    [32]byte
	roomKey      [32]byte
	closed       bool
	profileSeats map[string]string
}

type browserHost struct {
	mu        sync.RWMutex
	rooms     map[[32]byte]*browserRoom
	codes     *joinCodes
	worlds    []arena
	profiles  *profileStore
	lastSweep time.Time
}

func newBrowserHost(worlds []arena, profiles *profileStore, key string) (*browserHost, error) {
	codes, err := newJoinCodes(key)
	if err != nil {
		return nil, err
	}
	return &browserHost{rooms: make(map[[32]byte]*browserRoom), codes: codes, worlds: worlds, profiles: profiles}, nil
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil &&
		u.Path == "" && u.RawQuery == "" && u.Fragment == "" && strings.EqualFold(u.Host, r.Host)
}

func (s *browserHost) api(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, response{Error: "Open the game website to access its lobbies."})
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/_yard/health" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "Bounty Yard\n")
		return
	}
	create, join, poll := r.URL.Path == "/_yard/create", r.URL.Path == "/_yard/join", r.URL.Path == "/_yard/poll"
	if r.Method != http.MethodPost || !create && !join && !poll {
		writeJSON(w, http.StatusNotFound, response{Error: "That game endpoint does not exist."})
		return
	}
	in, ok := readGameRequest(w, r)
	if !ok {
		return
	}
	if !poll && in.Version != clientVersion {
		writeJSON(w, http.StatusConflict, response{Error: "Refresh the game page to get the latest version."})
		return
	}
	now := time.Now()
	if create {
		s.create(w, in, now, serverIP(r))
		return
	}

	code := strings.ToUpper(strings.TrimSpace(in.Code))
	s.mu.RLock()
	var room *browserRoom
	if roomKey, ok := s.codes.resolve(code); ok {
		room = s.rooms[roomKey]
	}
	s.mu.RUnlock()
	if room != nil {
		room.Lock()
		if !room.closed {
			var p *player
			var out response
			var status int
			if join {
				p, out, status = s.connect(room, in, now)
			} else {
				p, out, status = pollPlayer(room.match, in, now)
				if status == http.StatusOK && in.Action.Type == "leave" {
					s.clearDeparted(room)
				}
			}
			if status == http.StatusOK {
				out.Code = code
			}
			body, err := encodeGameResponse(room.match, p, status, out, now)
			room.Unlock()
			writeGameResponse(w, body, status, err)
			return
		}
		room.Unlock()
	}
	if poll {
		writeJSON(w, http.StatusUnauthorized, response{Error: "Your seat expired. Join the lobby again."})
	} else {
		writeJSON(w, http.StatusNotFound, response{Error: "That lobby code was not found. Check the code with the host."})
	}
}

func (s *browserHost) create(w http.ResponseWriter, in request, now time.Time, ip netip.Addr) {
	room := &browserRoom{match: newMatch(s.worlds[0], s.worlds[1:]...), profileSeats: make(map[string]string)}
	room.Lock()
	code, status := s.register(room, ip)
	if status != http.StatusOK {
		room.Unlock()
		message := "Could not open a lobby. Try again."
		if status == http.StatusServiceUnavailable {
			message = "All lobby slots are in use. Try again in a moment."
		}
		writeJSON(w, status, response{Error: message})
		return
	}
	p, out, status := s.connect(room, in, now)
	if p == nil {
		room.closed = true
		s.remove(room)
	} else {
		p.Host = true
		out.Code = code
	}
	body, err := encodeGameResponse(room.match, p, status, out, now)
	room.Unlock()
	writeGameResponse(w, body, status, err)
}

func (s *browserHost) connect(room *browserRoom, in request, now time.Time) (*player, response, int) {
	p, out, status := joinPlayer(room.match, in.Name, "", "", now)
	if p == nil {
		return p, out, status
	}
	credential, profile, err := s.profiles.acquire(in.Profile)
	if err != nil {
		room.disconnect(out.Token)
		log.Print("Could not load a player stash from storage.")
		return nil, response{Error: "Your stash is temporarily unavailable. Try again."}, http.StatusServiceUnavailable
	}
	p.useProfile(profile)
	room.profileSeats[out.Token] = credential
	out.Profile = credential
	return p, out, status
}

func (s *browserHost) register(room *browserRoom, ip netip.Addr) (string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.rooms) >= maxRooms {
		return "", http.StatusServiceUnavailable
	}
	code, roomKey, err := s.codes.issue(ip)
	if err != nil {
		return "", http.StatusInternalServerError
	}
	room.codeIndex, room.roomKey = s.codes.index(code), roomKey
	s.rooms[roomKey] = room
	return code, http.StatusOK
}

func (s *browserHost) remove(room *browserRoom) {
	s.mu.Lock()
	if s.rooms[room.roomKey] == room {
		delete(s.rooms, room.roomKey)
		delete(s.codes.entries, room.codeIndex)
	}
	s.mu.Unlock()
}

func (s *browserHost) clearDeparted(room *browserRoom) {
	for token, credential := range room.profileSeats {
		if room.players[token] == nil {
			delete(room.profileSeats, token)
			s.profiles.release(credential)
		}
	}
	if len(room.players) == 0 {
		room.closed = true
		s.remove(room)
		return
	}
	var first *player
	for _, p := range room.players {
		if p.Host {
			return
		}
		if first == nil || p.ID < first.ID {
			first = p
		}
	}
	if first != nil {
		first.Host = true
	}
}

func (s *browserHost) tick(now time.Time) {
	s.mu.RLock()
	rooms := make([]*browserRoom, 0, len(s.rooms))
	for _, room := range s.rooms {
		rooms = append(rooms, room)
	}
	s.mu.RUnlock()
	sweep := now.Sub(s.lastSweep) >= time.Second
	if sweep {
		s.lastSweep = now
	}
	for _, room := range rooms {
		room.tick(now)
		if sweep {
			room.Lock()
			s.clearDeparted(room)
			room.Unlock()
		}
	}
}

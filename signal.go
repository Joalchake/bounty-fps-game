package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	signalTTL    = 35 * time.Second
	firstLANCode = 10_000_000
	lanCodeCount = (1 << 24) + (1 << 20) + (1 << 16)
)

type signalRelay struct {
	mu     sync.Mutex
	rooms  map[string]*signalRoom
	origin string
	proxy  netip.Prefix
}

type signalRoom struct {
	key     string
	seen    time.Time
	pending map[string]*signalOffer
}

type signalOffer struct {
	Ticket     string `json:"ticket"`
	SDP        string `json:"sdp"`
	answer     string
	dispatched bool
	created    time.Time
}

type signalRequest struct {
	Type   string `json:"type"`
	Code   string `json:"code"`
	Key    string `json:"key"`
	Ticket string `json:"ticket"`
	SDP    string `json:"sdp"`
}

type signalResponse struct {
	Key    string         `json:"key,omitempty"`
	Ticket string         `json:"ticket,omitempty"`
	SDP    string         `json:"sdp,omitempty"`
	Offers []*signalOffer `json:"offers,omitempty"`
	Error  string         `json:"error,omitempty"`
}

func newSignalRelay(origin string, proxy netip.Prefix) *signalRelay {
	return &signalRelay{rooms: make(map[string]*signalRoom), origin: origin, proxy: proxy}
}

// Different networks often use the same private IPv4 address. For a public
// relay, scope codes by the sender's internet address or IPv6 LAN prefix.
func (s *signalRelay) network(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip, _ := netip.ParseAddr(host)
	ip = ip.Unmap()
	if s.proxy.Contains(ip) {
		ip, _ = netip.ParseAddr(r.Header.Get("X-Real-IP"))
		ip = ip.Unmap()
	}
	switch {
	case !ip.IsValid():
		return ""
	case lanIP(ip):
		return "local"
	case ip.Is6():
		return netip.PrefixFrom(ip, 64).Masked().String()
	default:
		return ip.String()
	}
}

func (s *signalRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Origin")
	status, out := http.StatusForbidden, signalResponse{Error: "This website cannot use the LAN signaling relay."}
	if sameOrigin(r) || (s.origin != "" && origin == s.origin) {
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			var in signalRequest
			r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
			if json.NewDecoder(r.Body).Decode(&in) == nil {
				status, out = s.exchange(s.network(r), in, time.Now())
			} else {
				status, out = http.StatusBadRequest, signalResponse{Error: "Invalid signaling request."}
			}
		} else {
			status, out = http.StatusMethodNotAllowed, signalResponse{Error: "Send a JSON signaling request."}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out)
}

func (s *signalRelay) exchange(network string, in signalRequest, now time.Time) (int, signalResponse) {
	code, err := strconv.Atoi(in.Code)
	if network == "" || err != nil || len(in.Code) != 8 || code < firstLANCode || code >= firstLANCode+lanCodeCount {
		return http.StatusBadRequest, signalResponse{Error: "Enter the eight-digit LAN code."}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, room := range s.rooms {
		if now.Sub(room.seen) > signalTTL {
			delete(s.rooms, id)
		}
	}
	id := network + "/" + in.Code
	room := s.rooms[id]
	if in.Type == "host" {
		if room != nil {
			return http.StatusConflict, signalResponse{Error: "There is already a live host with this LAN code. Close the other lobby or wait for it to expire."}
		}
		if len(s.rooms) >= maxRooms {
			return http.StatusServiceUnavailable, signalResponse{Error: "The signaling relay is full. Try again shortly."}
		}
		key, err := randomToken()
		if err != nil {
			return http.StatusInternalServerError, signalResponse{Error: "Could not open the LAN lobby."}
		}
		s.rooms[id] = &signalRoom{key: key, seen: now, pending: make(map[string]*signalOffer)}
		return http.StatusOK, signalResponse{Key: key}
	}
	if room == nil {
		return http.StatusNotFound, signalResponse{Error: "No host with that code was found on this network."}
	}
	for ticket, offer := range room.pending {
		if now.Sub(offer.created) > signalTTL {
			delete(room.pending, ticket)
		}
	}
	switch in.Type {
	case "poll", "answer", "close":
		if in.Key != room.key {
			return http.StatusUnauthorized, signalResponse{Error: "This host registration expired."}
		}
		room.seen = now
		if in.Type == "close" {
			delete(s.rooms, id)
			return http.StatusOK, signalResponse{}
		}
		if in.Type == "answer" {
			if offer := room.pending[in.Ticket]; offer != nil && in.SDP != "" {
				offer.answer = in.SDP
				return http.StatusOK, signalResponse{}
			}
			return http.StatusNotFound, signalResponse{Error: "This join request expired."}
		}
		var out signalResponse
		for _, offer := range room.pending {
			if !offer.dispatched {
				offer.dispatched = true
				copy := *offer
				out.Offers = append(out.Offers, &copy)
			}
		}
		return http.StatusOK, out
	case "join":
		if in.SDP == "" || len(room.pending) >= maxPlayers {
			return http.StatusConflict, signalResponse{Error: "The host has too many pending connections. Try again shortly."}
		}
		ticket, err := randomToken()
		if err != nil {
			return http.StatusInternalServerError, signalResponse{Error: "Could not request a connection to this host."}
		}
		room.pending[ticket] = &signalOffer{Ticket: ticket, SDP: in.SDP, created: now}
		return http.StatusOK, signalResponse{Ticket: ticket}
	case "wait":
		if offer := room.pending[in.Ticket]; offer != nil {
			out := signalResponse{SDP: offer.answer}
			if offer.answer != "" {
				delete(room.pending, in.Ticket)
			}
			return http.StatusOK, out
		}
		return http.StatusNotFound, signalResponse{Error: "This join request expired."}
	default:
		return http.StatusBadRequest, signalResponse{Error: "Unknown signaling action."}
	}
}

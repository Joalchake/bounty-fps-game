package main

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestSignalExchange(t *testing.T) {
	s := newSignalRelay("", netip.Prefix{})
	now := time.Unix(100, 0)
	const code = "27826071"
	exchange := func(network, kind, key, ticket, sdp string, status int) signalResponse {
		t.Helper()
		got, response := s.exchange(network, signalRequest{Type: kind, Code: code, Key: key, Ticket: ticket, SDP: sdp}, now)
		if got != status {
			t.Fatalf("%s returned %d, want %d: %+v", kind, got, status, response)
		}
		return response
	}
	first := exchange("network A", "host", "", "", "", http.StatusOK)
	exchange("network A", "host", "", "", "", http.StatusConflict)
	exchange("network B", "join", "", "", "guest offer", http.StatusNotFound)
	second := exchange("network B", "host", "", "", "", http.StatusOK)
	guest := exchange("network A", "join", "", "", "guest offer", http.StatusOK)
	exchange("network A", "poll", second.Key, "", "", http.StatusUnauthorized)
	offers := exchange("network A", "poll", first.Key, "", "", http.StatusOK).Offers
	if len(offers) != 1 || offers[0].Ticket != guest.Ticket || offers[0].SDP != "guest offer" {
		t.Fatalf("unexpected offers: %+v", offers)
	}
	exchange("network A", "answer", first.Key, guest.Ticket, "host answer", http.StatusOK)
	if answer := exchange("network A", "wait", "", guest.Ticket, "", http.StatusOK); answer.SDP != "host answer" {
		t.Fatalf("guest did not receive the answer: %+v", answer)
	}
	exchange("network A", "wait", "", guest.Ticket, "", http.StatusNotFound)
	exchange("network A", "close", first.Key, "", "", http.StatusOK)
	now = now.Add(signalTTL + time.Second)
	exchange("network B", "host", "", "", "", http.StatusOK)
}

func TestSignalRelayUsesOnlyTrustedClientAddress(t *testing.T) {
	s := newSignalRelay("https://player.example", netip.MustParsePrefix("127.0.0.1/32"))
	req := httptest.NewRequest(http.MethodPost, "https://relay.example/_signal/", strings.NewReader(`{"type":"host","code":"27826071"}`))
	req.RemoteAddr = "127.0.0.1:8000"
	req.Header.Set("X-Real-IP", "203.0.113.200")
	req.Header.Set("Origin", "https://player.example")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "https://player.example" {
		t.Fatalf("trusted cross-origin relay returned %d: %s", rec.Code, rec.Body.String())
	}
	if s.rooms["203.0.113.200/27826071"] == nil {
		t.Fatal("proxy client IP did not scope the lobby")
	}
	req.RemoteAddr = "203.0.113.201:8000"
	if got := s.network(req); got != "203.0.113.201" {
		t.Fatalf("an untrusted sender overrode its public address: %s", got)
	}
}

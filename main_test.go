package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLANLobbyRequests(t *testing.T) {
	world := arena{
		Bounds: bounds{20, 20},
		Spawns: [][2]float64{{-7, 0}, {7, 0}},
	}
	const secret = "local-admin"
	s := server{game: newMatch(world), admin: secret}
	post := func(route, addr, origin string, in request, want int) response {
		t.Helper()
		data, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://192.168.1.7:27182/_yard/"+route, bytes.NewReader(data))
		req.RemoteAddr = addr
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		s.api(rec, req)
		if rec.Code != want {
			t.Fatalf("%s returned %d: %s", route, rec.Code, rec.Body)
		}
		if origin != "" && want < 400 && rec.Header().Get("Access-Control-Allow-Origin") != origin {
			t.Fatalf("missing CORS header for %s", origin)
		}
		var out response
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	host := post("join", "127.0.0.1:30001", "", request{Name: "Astra", Admin: secret}, http.StatusOK)
	if !host.State.Players[0].Host || host.Token == "" {
		t.Fatal("host did not get a lobby session")
	}
	guest := post("join", "192.168.1.21:30002", "https://example.github.io", request{Name: "Flux", Admin: secret}, http.StatusOK)
	if guest.State.Players[1].Host {
		t.Fatal("LAN guest was given host controls")
	}
	post("join", "192.168.1.21:30003", "https://unrelated.example", request{Name: "Blocked"}, http.StatusForbidden)
	if result := post("poll", "192.168.1.21:30002", "https://example.github.io", request{Token: guest.Token, Action: action{Type: "start"}}, http.StatusOK); result.Error == "" {
		t.Fatal("guest could start the round")
	}
	for i := 0; i < 14; i++ {
		post("join", "192.168.1.21:30002", "https://example.github.io", request{Name: fmt.Sprintf("Guest %d", i)}, http.StatusOK)
	}
	post("join", "192.168.1.21:30002", "https://example.github.io", request{Name: "Overflow"}, http.StatusConflict)
	result := post("poll", "127.0.0.1:30001", "", request{Token: host.Token, Action: action{Type: "start"}}, http.StatusOK)
	if result.State.Stage != "play" {
		t.Fatalf("round did not start: %s", result.Error)
	}
	result = post("poll", "192.168.1.21:30002", "https://example.github.io", request{Token: guest.Token, Action: action{Type: "deploy", Weapon: "rail"}}, http.StatusOK)
	p := result.State.Players[1]
	if p.Weapon != "rail" || !p.Alive || p.Bounty != 1 {
		t.Fatalf("guest did not spawn with loadout: %+v", p)
	}
}

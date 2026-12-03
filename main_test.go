package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestLANLobbyRequests(t *testing.T) {
	world := arena{
		Bounds: bounds{20, 20},
		Spawns: [][2]float64{{-7, 0}, {7, 0}},
	}
	const secret = "local-admin"
	page, err := url.Parse("https://play.example/game/?join=old#private")
	if err != nil {
		t.Fatal(err)
	}
	invite := inviteLink(*page, "C0A80107")
	if invite != "https://play.example/game/?c=C0A80107" {
		t.Fatalf("invite link = %q", invite)
	}
	s := server{
		game: newMatch(world), admin: secret, playerOrigin: "https://play.example",
		codes: []address{{IP: "192.168.1.7", Code: "C0A80107", Link: invite}},
	}
	post := func(route, addr, origin string, in request, want int) response {
		t.Helper()
		if route == "join" && in.Version == 0 {
			in.Version = clientVersion
		}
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
	post("join", "127.0.0.1:30001", "", request{Name: "Old client", Version: clientVersion - 1}, http.StatusConflict)
	host := post("join", "127.0.0.1:30001", "", request{Name: "Astra", Admin: secret}, http.StatusOK)
	if host.Version != clientVersion || !host.State.Players[0].Host || host.Token == "" || len(host.Codes) != 1 || host.Codes[0].Link != invite {
		t.Fatal("host did not get a lobby session")
	}
	guest := post("join", "192.168.1.21:30002", "https://play.example", request{Name: "Flux", Admin: secret}, http.StatusOK)
	if guest.State.Players[1].Host {
		t.Fatal("LAN guest was given host controls")
	}
	post("join", "192.168.1.21:30003", "https://unrelated.example", request{Name: "Blocked"}, http.StatusForbidden)
	if result := post("poll", "192.168.1.21:30002", "https://example.github.io", request{Token: guest.Token, Action: action{Type: "start"}}, http.StatusOK); result.Error == "" {
		t.Fatal("guest could start the round")
	}
	for i := 0; i < 13; i++ {
		post("join", "192.168.1.21:30002", "https://example.github.io", request{Name: fmt.Sprintf("Guest %d", i)}, http.StatusOK)
	}
	lastSeat := post("join", "192.168.1.21:30002", "https://example.github.io", request{Name: "Guest 13"}, http.StatusOK)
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
	result = post("poll", "192.168.1.21:30002", "https://example.github.io", request{
		Token: guest.Token, Life: p.Life, Input: controls{Weapon: knifeWeapon, Throw: true},
	}, http.StatusOK)
	if result.State.Players[1].Weapon != knifeWeapon || result.State.Players[1].Ammo != 0 {
		t.Fatal("weapon hotkey input did not equip the knife")
	}

	slideTap := request{Token: guest.Token, Life: p.Life - 1, Input: controls{Forward: 1, Sprint: true, Slide: true}}
	result = post("poll", "192.168.1.21:30002", "https://example.github.io", slideTap, http.StatusOK)
	if result.State.Players[1].Slide != nil {
		t.Fatal("slide input from a previous life was accepted")
	}
	slideTap.Life = p.Life
	result = post("poll", "192.168.1.21:30002", "https://example.github.io", slideTap, http.StatusOK)
	if slide := result.State.Players[1].Slide; slide == nil || slide.Boosted || slide.Start != result.State.Now || slide.Z != -1 {
		t.Fatalf("slide tap was not started and sent to clients: %+v", slide)
	}

	jump := request{Token: guest.Token, Life: p.Life - 1, Input: controls{Jump: true}}
	result = post("poll", "192.168.1.21:30002", "https://example.github.io", jump, http.StatusOK)
	if result.State.Players[1].Jumped != 0 {
		t.Fatal("jump input from a previous life was accepted")
	}
	jump.Life = p.Life
	result = post("poll", "192.168.1.21:30002", "https://example.github.io", jump, http.StatusOK)
	if result.State.Players[1].Jumped != result.State.Now {
		t.Fatal("jump was not started and sent to clients")
	}
	if result.State.Players[1].Slide != nil {
		t.Fatal("jump did not end the active slide")
	}
	post("poll", "192.168.1.21:30002", "https://example.github.io", request{Token: lastSeat.Token, Action: action{Type: "leave"}}, http.StatusOK)
	late := post("join", "192.168.1.21:30002", "https://example.github.io", request{Name: "Late guest"}, http.StatusOK)
	p = late.State.Players[len(late.State.Players)-1]
	if late.State.Stage != "play" || p.ID != late.ID || p.Active || p.Alive || !late.State.Players[1].Alive {
		t.Fatalf("late join did not receive the live round as a spectator: %+v", p)
	}
	result = post("poll", "192.168.1.21:30002", "https://example.github.io", request{Token: late.Token, Action: action{Type: "deploy", Weapon: "rail"}}, http.StatusOK)
	if result.Error == "" {
		t.Fatal("a late spectator was able to deploy")
	}
}

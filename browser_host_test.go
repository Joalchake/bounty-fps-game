package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func browserRequest(t *testing.T, s *browserHost, route, origin string, in request, status int) response {
	t.Helper()
	if route != "poll" && in.Version == 0 {
		in.Version = clientVersion
	}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "https://yard.example/_yard/"+route, bytes.NewReader(data))
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{
		IP: net.IPv4(10, 23, 45, 67), Port: 10000,
	}))
	req.RemoteAddr = "198.51.100.15:51500"
	if route == "join" {
		req.RemoteAddr = "[2001:db8:beef::7]:51500"
	}
	req.Header.Set("X-Forwarded-For", "203.0.113.42")
	req.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()
	s.api(rec, req)
	if rec.Code != status {
		t.Fatalf("%s returned %d, want %d: %s", route, rec.Code, status, rec.Body)
	}
	for _, address := range []string{"10.23.45.67", "198.51.100.15", "2001:db8:beef::7", "203.0.113.42"} {
		if strings.Contains(rec.Body.String(), address) {
			t.Fatalf("%s exposed an address: %s", route, rec.Body)
		}
	}
	var out response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func testBrowserHost(t *testing.T, worlds []arena, profiles *profileStore) *browserHost {
	t.Helper()
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	s, err := newBrowserHost(worlds, profiles, key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBrowserLobbiesAreIndependent(t *testing.T) {
	worlds, err := loadArenas()
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := openProfileStore("")
	if err != nil {
		t.Fatal(err)
	}
	s := testBrowserHost(t, worlds, profiles)
	const origin = "https://yard.example"
	browserRequest(t, s, "create", "https://other.example", request{Name: "Blocked"}, http.StatusForbidden)
	first := browserRequest(t, s, "create", origin, request{Name: "Host"}, http.StatusOK)
	second := browserRequest(t, s, "create", origin, request{Name: "Host", Profile: first.Profile}, http.StatusOK)
	if len(first.Code) != joinCodeLength || strings.Trim(first.Code, joinCodeAlphabet) != "" ||
		first.Code == second.Code || first.Token == second.Token || second.Profile != first.Profile {
		t.Fatal("room and seat credentials did not stay distinct from the browser profile")
	}
	index := s.codes.index(first.Code)
	sealed := s.codes.entries[index]
	destination, err := s.codes.cipher.Open(nil, nil, sealed, index[:])
	if err != nil || len(destination) != 32 || netip.AddrFrom16([16]byte(destination[:16])).Unmap().String() != "10.23.45.67" ||
		bytes.Contains(sealed, destination[:16]) {
		t.Fatal("the room code was not mapped to the encrypted server address")
	}
	otherIndex := s.codes.index(second.Code)
	secondDestination := s.codes.entries[otherIndex]
	s.codes.entries[otherIndex] = sealed
	browserRequest(t, s, "join", origin, request{Name: "Blocked", Code: second.Code}, http.StatusNotFound)
	s.codes.entries[otherIndex] = secondDestination
	guest := browserRequest(t, s, "join", origin, request{
		Name: "Guest", Code: strings.ToLower(first.Code), Admin: first.Token,
	}, http.StatusOK)
	if len(guest.State.Players) != 2 || !guest.State.Players[0].Host || guest.State.Players[1].Host || guest.Profile == first.Profile {
		t.Fatal("unexpected room members, host controls, or profile")
	}
	other := browserRequest(t, s, "poll", origin, request{Token: second.Token, Code: second.Code}, http.StatusOK)
	if len(other.State.Players) != 1 || other.Profile != "" {
		t.Fatal("poll exposed another room's members or profile credential")
	}
	browserRequest(t, s, "poll", origin, request{Token: guest.Token, Code: second.Code}, http.StatusUnauthorized)
	browserRequest(t, s, "join", origin, request{Name: "Third", Code: first.Code}, http.StatusOK)
	started := browserRequest(t, s, "poll", origin, request{
		Token: first.Token, Code: first.Code, Action: action{Type: "start"},
	}, http.StatusOK)
	if started.State.Stage != "play" {
		t.Fatalf("the server did not start the round: %s", started.Error)
	}
	browserRequest(t, s, "poll", origin, request{Token: first.Token, Code: first.Code, Action: action{Type: "leave"}}, http.StatusOK)
	s.tick(time.Now())
	promoted := browserRequest(t, s, "poll", origin, request{
		Token: guest.Token, Code: first.Code, Action: action{Type: "deploy", Weapon: "rail"},
	}, http.StatusOK)
	if len(promoted.State.Players) != 2 || !promoted.State.Players[0].Host ||
		promoted.State.Stage != "play" || !promoted.State.Players[0].Alive {
		t.Fatal("the server did not keep the round running after the creator left")
	}
	s.tick(time.Now().Add(time.Minute))
	browserRequest(t, s, "poll", origin, request{Token: guest.Token, Code: first.Code}, http.StatusUnauthorized)
	if len(s.rooms) != 0 || len(s.codes.entries) != 0 {
		t.Fatal("expired lobbies still occupy room slots")
	}
}

func TestWebsiteServesGameAndLobbyAPI(t *testing.T) {
	worlds, err := loadArenas()
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := openProfileStore("")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := websiteHandler(testBrowserHost(t, worlds, profiles))
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range []struct{ path, text string }{
		{"/", "Online multiplayer"},
		{"/app.js", "join-form"},
		{"/maps.json", "switchyard"},
		{"/_yard/health", "Bounty Yard"},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, page.path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), page.text) {
			t.Errorf("unexpected response from %s (status %d)", page.path, rec.Code)
		}
	}
}

func TestBrowserStashFollowsProfileAcrossLobbiesAndRestart(t *testing.T) {
	worlds, err := loadArenas()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, err := openProfileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := testBrowserHost(t, worlds, store)
	const origin = "https://yard.example"
	unknown := strings.Repeat("01", 24)
	first := browserRequest(t, s, "create", origin, request{Name: "Astra", Profile: unknown}, http.StatusOK)
	if first.Profile == unknown || len(first.Profile) != 48 {
		t.Fatal("the server accepted an unrecognized profile credential")
	}
	second := browserRequest(t, s, "create", origin, request{Name: "Astra", Profile: first.Profile}, http.StatusOK)
	changeMode := action{Type: "settings", Settings: settings{Mode: "extraction", Teams: "random", Map: "random", Goal: "time", Minutes: 10, Target: 15}}
	for _, room := range []response{first, second} {
		if out := browserRequest(t, s, "poll", origin, request{Token: room.Token, Code: room.Code, Action: changeMode}, http.StatusOK); out.Error != "" {
			t.Fatal(out.Error)
		}
	}
	if out := browserRequest(t, s, "poll", origin, request{
		Token: first.Token, Code: first.Code, Action: action{Type: "buy", Item: "heal"},
	}, http.StatusOK); out.Error != "" {
		t.Fatal(out.Error)
	}
	other := browserRequest(t, s, "poll", origin, request{Token: second.Token, Code: second.Code}, http.StatusOK)
	if other.State.Extraction == nil || other.State.Extraction.Coins != startingFunds().Coins-15 || other.State.Extraction.Stash.Heal != startingFunds().Stash.Heal+1 {
		t.Fatal("the second room did not see the purchase made by the same browser")
	}
	for _, room := range []response{first, second} {
		browserRequest(t, s, "poll", origin, request{Token: room.Token, Code: room.Code, Action: action{Type: "leave"}}, http.StatusOK)
	}
	if len(store.entries) != 0 {
		t.Fatal("departed profiles were not released from the disk-backed cache")
	}
	reopened, err := openProfileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s = testBrowserHost(t, worlds, reopened)
	third := browserRequest(t, s, "create", origin, request{Name: "Astra", Profile: first.Profile}, http.StatusOK)
	result := browserRequest(t, s, "poll", origin, request{Token: third.Token, Code: third.Code, Action: changeMode}, http.StatusOK)
	if third.Profile != first.Profile || result.State.Extraction == nil || result.State.Extraction.Coins != other.State.Extraction.Coins || result.State.Extraction.Stash != other.State.Extraction.Stash {
		t.Fatal("the saved profile did not survive a fresh server")
	}
}

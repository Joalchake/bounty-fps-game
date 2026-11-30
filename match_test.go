package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSpawnSafetyAndBounty(t *testing.T) {
	start := time.Unix(100, 0)
	game := newMatch(arena{Bounds: bounds{20, 20}})
	game.stage = "play"
	attacker := &player{
		Name: "Amber", Active: true, Alive: true, HP: 100, Bounty: 2, Ammo: 8, Weapon: "rail",
		Spawned: start.UnixMilli(), nextShot: start.Add(spawnSilence), input: controls{Fire: true},
	}
	victim := &player{
		Name: "Teal", Active: true, Alive: true, HP: 100, Bounty: 3,
		Spawned: start.UnixMilli(), Z: -8,
	}
	game.players["a"], game.players["b"] = attacker, victim
	step := func(at time.Time) {
		attacker.lastSeen, victim.lastSeen = at, at
		game.tick(at)
	}

	step(start.Add(spawnSilence - time.Millisecond))
	if attacker.Ammo != 8 || victim.HP != 100 {
		t.Fatal("a newly spawned player fired early")
	}
	step(start.Add(spawnSilence))
	if attacker.Ammo != 7 || victim.HP != 100 {
		t.Fatal("the attacker should fire while both players remain shielded")
	}
	step(start.Add(spawnShield - time.Millisecond))
	if attacker.Ammo != 6 || victim.HP != 100 {
		t.Fatal("the victim took damage inside the five-second window")
	}
	step(start.Add(spawnShield + time.Second))
	if victim.HP != 28 {
		t.Fatalf("damage after the shield expired: got %d health", victim.HP)
	}
	step(start.Add(spawnShield + 2*time.Second))
	if attacker.Bounty != 5 || victim.Bounty != 1 || victim.Alive || attacker.Kills != 1 || victim.Deaths != 1 {
		t.Fatalf("bounty transfer failed: attacker=%+v victim=%+v", attacker, victim)
	}
}

func TestTeamsTargetAndManualAssignments(t *testing.T) {
	game := newMatch(arena{Bounds: bounds{20, 20}})
	game.config = settings{Mode: "teams", Teams: "manual", Goal: "bounty", Minutes: 15, Target: 5}
	now := time.Unix(100, 0)
	alpha := &player{ID: 1, Team: 1, Host: true}
	bravo := &player{ID: 2, Team: 1}
	game.players["a"], game.players["b"] = alpha, bravo
	if err := game.start(now); err == nil {
		t.Fatal("accepted a team match with one empty team")
	}
	if err := game.command(alpha, action{Type: "team", Player: 2, Team: 2}, now); err != nil {
		t.Fatal(err)
	}
	if err := game.start(now); err != nil {
		t.Fatal(err)
	}
	if score := game.scores(); score != [2]int{} {
		t.Fatalf("starting bounties counted as score: %v", score)
	}
	bravo.Bounty = 5
	game.eliminate(alpha, bravo, now)
	if game.stage != "end" || game.winner != "Amber wins" {
		t.Fatalf("target did not end round: %s %s", game.stage, game.winner)
	}
}

func TestSwitchyardSpawnCoverage(t *testing.T) {
	data, err := content.ReadFile("web/arena.json")
	if err != nil {
		t.Fatal(err)
	}
	var yard arena
	if err := json.Unmarshal(data, &yard); err != nil {
		t.Fatal(err)
	}
	if len(yard.Zones) != 3 {
		t.Fatalf("expected three playable areas, got %d", len(yard.Zones))
	}
	for _, zone := range yard.Zones {
		var counts [2]int
		for _, position := range yard.Spawns {
			x, z := position[0], position[1]
			if yard.clear(x, z, zone.bounds) {
				if x < 0 {
					counts[0]++
				} else {
					counts[1]++
				}
			}
		}
		for i, count := range counts {
			if count < zone.Max/2 {
				t.Errorf("zone %d side %d has %d usable spawns", zone.Max, i, count)
			}
		}
	}
}

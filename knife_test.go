package main

import (
	"math"
	"testing"
	"time"
)

func TestWeaponSwitchPreservesMagazineAndSpawnLock(t *testing.T) {
	start := time.Unix(200, 0)
	m := newMatch(arena{Bounds: bounds{20, 20}, Spawns: [][2]float64{{-10, 0}, {10, 0}}})
	m.stage = "play"
	p := &player{Active: true}
	if !m.deploy(p, "pulse", start) {
		t.Fatal("could not deploy")
	}
	p.Ammo = 12
	m.reload(p, start)
	reloadAt := p.ReloadAt

	p.equip("scatter", start)
	if p.Weapon != "scatter" || p.Ammo != 6 || p.ReloadAt != 0 {
		t.Fatalf("scatter did not start with its own magazine: %+v", p)
	}
	p.Ammo = 2
	p.equip(knifeWeapon, start)
	m.reload(p, start)
	if p.Weapon != knifeWeapon || p.Ammo != 0 || p.ReloadAt != 0 || p.nextShot != start.Add(spawnSilence) {
		t.Fatalf("knife changed magazine or spawn lockout: %+v", p)
	}
	p.equip("invalid", start)
	if p.Weapon != knifeWeapon {
		t.Fatal("invalid weapon changed the loadout")
	}
	p.equip("pulse", start)
	if p.Ammo != 12 || p.ReloadAt != reloadAt {
		t.Fatalf("switching did not restore the in-progress reload: %+v", p)
	}
	p.equip("scatter", start)
	if p.Ammo != 2 {
		t.Fatalf("switching refilled the scatter magazine: %d", p.Ammo)
	}
	p.equip("pulse", start.Add(2*time.Second))
	if p.Ammo != 24 || p.ReloadAt != 0 {
		t.Fatalf("holstered reload did not complete: %+v", p)
	}
}

func TestKnifeSwingRespectsSpawnLockAndDealsFixedDamage(t *testing.T) {
	start := time.Unix(200, 0)
	m := newMatch(arena{Bounds: bounds{60, 60}})
	m.stage = "play"
	attacker := &player{ID: 1, Alive: true, Active: true, Weapon: knifeWeapon, HP: maxHealth,
		nextShot: start.Add(spawnSilence), input: controls{Fire: true, Throw: true}}
	victim := &player{ID: 2, Alive: true, Active: true, HP: maxHealth, Z: -1.7}
	m.players["a"], m.players["b"] = attacker, victim
	step := func(at time.Time) {
		attacker.lastSeen, victim.lastSeen = at, at
		m.tick(at)
	}
	step(start.Add(spawnSilence - time.Millisecond))
	if victim.HP != maxHealth || len(m.shots) != 0 || len(m.knives) != 0 {
		t.Fatal("knife attacks bypassed spawn lockout")
	}
	step(start.Add(spawnSilence))
	if victim.HP != maxHealth-60 || len(m.knives) != 0 || m.shots[0].Kind != "swing" {
		t.Fatalf("expected 60 melee damage after spawn lockout, got %d health", victim.HP)
	}
	victim.Z = -(knifeMeleeReach + 1)
	step(start.Add(spawnSilence + knifeSwingDelay))
	if victim.HP != maxHealth-60 {
		t.Fatal("melee hit past its maximum distance")
	}
}

func TestThrownKnifeFlightAndBounty(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		z                      float64
		wall, shield, friendly bool
		wantDamage             int
	}{
		{name: "hit", z: -10, wantDamage: 30},
		{name: "wall", z: -10, wall: true},
		{name: "past maximum range", z: -(knifeThrowReach + 2)},
		{name: "spawn shield", z: -10, shield: true},
		{name: "friendly fire", z: -10, friendly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Unix(200, 0)
			world := arena{Bounds: bounds{60, 60}}
			if tc.wall {
				world.Boxes = []obstacle{{Z: -5, W: 2, D: .2, H: 2, Solid: true}}
			}
			m := newMatch(world)
			m.stage = "play"
			attacker := &player{ID: 1, Alive: true, Active: true, Weapon: knifeWeapon, HP: maxHealth, Bounty: 2, input: controls{Throw: true}}
			victim := &player{ID: 2, Alive: true, Active: true, HP: 30, Bounty: 3, Z: tc.z, regenAt: start.Add(regenDelay)}
			if tc.shield {
				victim.Spawned = start.UnixMilli()
			}
			if tc.friendly {
				attacker.Team, victim.Team = 1, 1
			}
			m.players["a"], m.players["b"] = attacker, victim
			step := func(elapsed time.Duration) {
				at := start.Add(elapsed)
				attacker.lastSeen, victim.lastSeen = at, at
				m.tick(at)
			}

			step(0)
			if len(m.knives) != 1 || victim.HP != 30 || m.knives[0].Position[2] != 0 || attacker.input.Throw {
				t.Fatal("throw did not begin as a single traveling projectile")
			}
			step(125 * time.Millisecond)
			if len(m.knives) != 1 || math.Abs(m.knives[0].Position[2]+3) > 1e-9 || victim.HP != 30 {
				t.Fatal("knife hit too early or traveled at the wrong speed")
			}
			attacker.equip("rail", start.Add(125*time.Millisecond))
			step(500 * time.Millisecond)
			if victim.HP != 30-tc.wantDamage {
				t.Fatalf("knife dealt %d damage, want %d", 30-victim.HP, tc.wantDamage)
			}
			if tc.wantDamage > 0 && (victim.Alive || victim.Bounty != 1 || attacker.Bounty != 5 || attacker.Kills != 1) {
				t.Fatal("ranged knife kill did not award bounty after the attacker switched")
			}
			step(time.Second)
			if len(m.knives) != 0 {
				t.Fatal("knife survived beyond its maximum range")
			}
		})
	}
}

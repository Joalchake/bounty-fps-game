package main

import (
	"math"
	"testing"
	"time"
)

func TestSpawnSafetyAndBounty(t *testing.T) {
	start := time.Unix(100, 0)
	game := newMatch(arena{Bounds: bounds{20, 20}, Spawns: [][2]float64{{-10, 0}}})
	game.stage = "play"
	attacker := &player{
		ID: 1, Name: "Amber", Active: true, Alive: true, HP: maxHealth, Bounty: 2, Ammo: 8, Weapon: "rail",
		Spawned: start.UnixMilli(), nextShot: start.Add(spawnSilence), input: controls{Fire: true, Pitch: -.08},
	}
	victim := &player{
		ID: 2, Name: "Teal", Active: true, Alive: true, HP: maxHealth, Bounty: 3,
		Spawned: start.UnixMilli(), Z: -8,
	}
	game.players["a"], game.players["b"] = attacker, victim
	step := func(at time.Time) {
		attacker.lastSeen, victim.lastSeen = at, at
		game.tick(at)
	}

	step(start.Add(spawnSilence - time.Millisecond))
	if attacker.Ammo != 8 || victim.HP != maxHealth {
		t.Fatal("a newly spawned player fired early")
	}
	step(start.Add(spawnSilence))
	if attacker.Ammo != 7 || victim.HP != maxHealth {
		t.Fatal("the attacker should fire while both players remain shielded")
	}
	step(start.Add(spawnShield - time.Millisecond))
	if attacker.Ammo != 6 || victim.HP != maxHealth {
		t.Fatal("the victim took damage inside the five-second window")
	}
	step(start.Add(spawnShield + time.Second))
	if victim.HP != 65 {
		t.Fatalf("damage after the shield expired: got %d health", victim.HP)
	}
	killedAt := start.Add(spawnShield + 2*time.Second)
	step(killedAt)
	if attacker.Bounty != 5 || victim.Bounty != 1 || victim.Alive || attacker.Kills != 1 || victim.Deaths != 1 {
		t.Fatalf("bounty transfer failed: attacker=%+v victim=%+v", attacker, victim)
	}
	players := game.snapshot(killedAt).Players
	if players[1].KilledBy != attacker.ID || players[0].Pitch != attacker.input.Pitch {
		t.Fatalf("spectator snapshot had killer %d and pitch %f", players[1].KilledBy, players[0].Pitch)
	}
	if err := game.command(victim, action{Type: "deploy", Weapon: "pulse"}, killedAt.Add(respawnDelay)); err != nil || !victim.Alive || victim.KilledBy != 0 {
		t.Fatalf("redeploy did not clear the spectator target: %v, player %+v", err, victim)
	}
}

func TestHealthRegenResetsOnDamageAndFiring(t *testing.T) {
	game := newMatch(arena{Bounds: bounds{20, 20}, Spawns: [][2]float64{{0, -8}}})
	game.stage = "play"
	spawn := time.Unix(100, 0)
	attacker := &player{Active: true, Alive: true, HP: 150, Weapon: "pulse", Ammo: 24}
	victim := &player{Active: true}
	game.players["a"], game.players["b"] = attacker, victim
	if !game.deploy(victim, "pulse", spawn) || victim.HP != 150 {
		t.Fatalf("expected to deploy with 150 HP, got %d", victim.HP)
	}
	step := func(at time.Time, want int) {
		t.Helper()
		attacker.lastSeen, victim.lastSeen = at, at
		game.tick(at)
		if victim.HP != want {
			t.Fatalf("at %v, got %d HP, want %d", at.Sub(spawn), victim.HP, want)
		}
	}
	damageAt := spawn.Add(6 * time.Second)
	attacker.input = controls{Fire: true, Pitch: -.08}
	step(damageAt, 130)
	attacker.input.Fire = false
	step(damageAt.Add(2499*time.Millisecond), 130)
	step(damageAt.Add(2500*time.Millisecond), 131)
	step(damageAt.Add(2699*time.Millisecond), 131)
	step(damageAt.Add(2700*time.Millisecond), 132)

	// Firing a miss just as the next point is due postpones that point.
	fireAt := damageAt.Add(2900 * time.Millisecond)
	victim.input = controls{Fire: true}
	step(fireAt, 132)
	victim.input.Fire = false
	if victim.Ammo != 23 {
		t.Fatal("the victim did not fire")
	}
	step(fireAt.Add(2499*time.Millisecond), 132)
	step(fireAt.Add(2500*time.Millisecond), 133)
	step(fireAt.Add(10*time.Second), 150)
}

func TestCrouchAndSprintMovement(t *testing.T) {
	game := newMatch(arena{Bounds: bounds{20, 20}})
	game.stage = "play"
	p := &player{Active: true, Alive: true, HP: 150}
	game.players["a"], game.players["b"] = p, &player{Active: true}
	for _, tc := range []struct {
		name  string
		input controls
		speed float64
	}{
		{"walk", controls{Forward: 1}, 7.0},
		{"crouch overrides sprint", controls{Forward: 1, Crouch: true, Sprint: true}, 5.25},
		{"forward sprint", controls{Forward: 1, Sprint: true}, 9.1},
		{"diagonal sprint", controls{Forward: 1, Strafe: 1, Sprint: true}, 9.1},
		{"backward walk", controls{Forward: -1, Sprint: true}, 7.0},
		{"strafe walk", controls{Strafe: 1, Sprint: true}, 7.0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.X, p.Z = 0, 0
			p.input = tc.input
			p.lastSeen = time.Unix(100, 0)
			game.players["b"].lastSeen = p.lastSeen
			game.tick(p.lastSeen)
			if speed := math.Hypot(p.X, p.Z) * 60; math.Abs(speed-tc.speed) > 1e-9 {
				t.Errorf("got %.2f speed, want %.2f", speed, tc.speed)
			}
			if p.Crouched != tc.input.Crouch {
				t.Errorf("crouched stance = %v, want %v", p.Crouched, tc.input.Crouch)
			}
		})
	}
}

func TestSlideMovement(t *testing.T) {
	now := time.Unix(100, 0)
	game := newMatch(arena{Bounds: bounds{20, 20}})
	game.stage = "play"
	p := &player{Active: true, Alive: true, HP: maxHealth}
	other := &player{Active: true}
	game.players["a"], game.players["b"] = p, other
	checkStep := func(at time.Time, wantX, wantZ float64, crouched bool) {
		t.Helper()
		x, z := p.X, p.Z
		p.lastSeen, other.lastSeen = at, at
		game.tick(at)
		if dx, dz := (p.X-x)*60, (p.Z-z)*60; math.Abs(dx-wantX) > 1e-9 || math.Abs(dz-wantZ) > 1e-9 || p.Crouched != crouched {
			t.Errorf("at %v: velocity (%.2f, %.2f), crouched %v, want (%.2f, %.2f), crouched %v",
				at.Sub(now), dx, dz, p.Crouched, wantX, wantZ, crouched)
		}
	}

	p.input = controls{Forward: 1}
	p.startSlide(now.UnixMilli())
	if p.Slide != nil {
		t.Fatal("walking started a slide")
	}
	p.input.Sprint = true
	p.startSlide(now.UnixMilli())
	if p.Slide == nil || p.Slide.Boosted {
		t.Fatalf("ground sprint should start a regular slide, got %+v", p.Slide)
	}
	checkStep(now, 0, -9.1, true)
	p.input = controls{Yaw: math.Pi / 2}
	checkStep(now.Add(slideDuration/2), 0, -(9.1+5.25)/2, true)
	checkStep(now.Add(slideDuration), 0, 0, false)
	if p.Slide != nil {
		t.Fatal("elapsed slide was not cleared")
	}

	jump := now.Add(time.Second)
	p.Jumped = jump.UnixMilli()
	p.input = controls{Forward: 1, Sprint: true, Crouch: true}
	p.startSlide(jump.Add(jumpDuration/2 - time.Millisecond).UnixMilli())
	if p.Slide != nil {
		t.Fatal("a crouch press while rising queued a slide")
	}
	landing := jump.Add(jumpDuration)
	p.startSlide(landing.Add(-100 * time.Millisecond).UnixMilli())
	if p.Slide == nil || !p.Slide.Boosted || p.Slide.Start != landing.UnixMilli() {
		t.Fatalf("descending sprint should queue a boosted slide at landing, got %+v", p.Slide)
	}
	checkStep(landing.Add(-time.Millisecond), 0, -9.1, false)
	p.input = controls{Forward: 1, Yaw: math.Pi / 2}
	checkStep(landing, 0, -10.5, true)
	checkStep(landing.Add(slideDuration), 7, 0, false)
}

func TestCrouchLowersShotOriginAndTarget(t *testing.T) {
	game := newMatch(arena{Bounds: bounds{20, 20}})
	game.stage = "play"
	now := time.Unix(100, 0)
	attacker := &player{Active: true, Alive: true, HP: 150, Weapon: "rail", Ammo: 8, lastSeen: now, input: controls{Fire: true}}
	victim := &player{Active: true, Alive: true, HP: 150, Z: -8, lastSeen: now, input: controls{Crouch: true}}
	game.players["a"], game.players["b"] = attacker, victim
	game.tick(now)
	if victim.HP != 150 {
		t.Fatal("a standing shot hit above the crouched player")
	}
	attacker.input.Crouch = true
	attacker.input.Pitch = -.05
	attacker.lastSeen, victim.lastSeen = attacker.nextShot, attacker.nextShot
	game.tick(attacker.nextShot)
	if shot := game.shots[len(game.shots)-1]; !shot.Hit || math.Abs(shot.From[1]-1.10) > 1e-9 || victim.HP != 65 {
		t.Fatalf("expected a hit from crouched eye height, got %+v and %d HP", shot, victim.HP)
	}
}

func TestWeaponDamage(t *testing.T) {
	for _, tc := range []struct {
		name, weapon string
		pitch        float64
		crouched     bool
		wantDamage   int
	}{
		{"pulse body", "pulse", -.35, false, 20},
		{"pulse head", "pulse", 0, false, 30},
		{"scatter body", "scatter", -.35, false, 45},
		{"scatter head", "scatter", 0, false, 100},
		{"rail body", "rail", -.35, false, 85},
		{"rail head", "rail", 0, false, 150},
		{"crouched head", "pulse", -.26, true, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := newMatch(arena{})
			game.stage = "play"
			attacker := &player{Weapon: tc.weapon, Ammo: 1, input: controls{Pitch: tc.pitch}}
			victim := &player{Alive: true, Active: true, Crouched: tc.crouched, HP: maxHealth, Z: -2}
			game.players["victim"] = victim
			game.fire(attacker, time.Unix(100, 0))
			if damage := maxHealth - victim.HP; damage != tc.wantDamage {
				t.Errorf("dealt %d damage, want %d", damage, tc.wantDamage)
			}
			if victim.Alive != (tc.wantDamage < maxHealth) {
				t.Errorf("victim alive = %v after %d damage", victim.Alive, tc.wantDamage)
			}
		})
	}
}

func TestJumpMovesShotOriginAndTarget(t *testing.T) {
	game := newMatch(arena{})
	game.stage = "play"
	start := time.Unix(100, 0)
	atPeak := start.Add(jumpDuration / 2)
	attacker := &player{Weapon: "rail", Ammo: 2}
	victim := &player{Alive: true, Active: true, HP: maxHealth, Z: -2, Jumped: start.UnixMilli()}
	game.players["victim"] = victim
	game.fire(attacker, atPeak)
	if victim.HP != 65 {
		t.Fatalf("expected a standing shot to hit the airborne player's body, got %d HP", victim.HP)
	}
	attacker.Jumped = start.UnixMilli()
	game.fire(attacker, atPeak)
	if shot := game.shots[1]; victim.Alive || math.Abs(shot.From[1]-(eyeHeight+jumpPeak)) > 1e-9 {
		t.Fatalf("expected a lethal headshot from the raised eye height, got %+v and %d HP", shot, victim.HP)
	}
	if height := attacker.jumpHeight(start.Add(jumpDuration).UnixMilli()); height != 0 {
		t.Errorf("player height after landing = %v", height)
	}
}

func TestSphereTraceRespectsBulletRadiusAndCover(t *testing.T) {
	game := newMatch(arena{Boxes: []obstacle{{X: 0, Z: -4, W: 1, D: .2, H: 2, Solid: true}}})
	target := &player{Alive: true}
	targets := []bulletCollider{{low: point{.2, 0, -9}, high: point{.8, 2, -8}, player: target}}
	dir := point{z: -1}
	blocked, hit, _ := sphereTrace(point{.52, 1, 0}, dir, 20, game.walls, targets)
	if hit != nil || blocked.z < -4 || blocked.z > -3.8 {
		t.Fatalf("expected the edge of cover to stop the bullet, got %v, %v", blocked, hit)
	}
	end, hit, _ := sphereTrace(point{.55, 1, 0}, dir, 20, game.walls, targets)
	if hit != target || end.z > -7.9 || end.z < -8 {
		t.Fatalf("expected a hit just beyond the edge of cover, got %v, %v", end, hit)
	}
	end, hit, _ = sphereTrace(point{.55, 1, 0}, dir, 6, game.walls, targets)
	if hit != nil || end.z != -6 {
		t.Fatalf("expected the bullet to stop at maximum range, got %v, %v", end, hit)
	}
	end, hit, _ = sphereTrace(point{y: 1}, point{y: -1}, 20, game.walls, targets)
	if hit != nil || end.y <= 0 || end.y > .04 {
		t.Fatalf("expected the ground to stop the bullet, got %v, %v", end, hit)
	}
}

func TestPulseBloomBuildsCapsAndRecovers(t *testing.T) {
	game := newMatch(arena{Bounds: bounds{20, 20}})
	game.stage = "play"
	pulse := weapons["pulse"]
	p := &player{Active: true, Alive: true, HP: 150, Weapon: "pulse", Ammo: pulse.capacity, input: controls{Fire: true}}
	other := &player{Active: true}
	game.players["a"], game.players["b"] = p, other
	now := time.Unix(100, 0)
	step := func(at time.Time) {
		p.lastSeen, other.lastSeen = at, at
		game.tick(at)
	}
	step(now)
	if math.Abs(p.Spread-(pulse.spread+bloomPerShot)) > 1e-9 {
		t.Fatalf("first pulse shot gives spread %v", p.Spread)
	}
	for i := 1; i < 10; i++ {
		now = now.Add(pulse.cooldown)
		step(now)
	}
	peak := pulse.spread + bloomLimit
	if p.Spread != peak {
		t.Fatalf("expected spread to cap at %v, got %v", peak, p.Spread)
	}
	p.input.Fire = false
	step(now.Add(bloomDelay + 200*time.Millisecond))
	if p.Spread <= pulse.spread || p.Spread >= peak {
		t.Fatalf("expected partial bloom recovery, got %v", p.Spread)
	}
	step(now.Add(time.Second))
	if p.Spread != pulse.spread {
		t.Fatalf("expected full bloom recovery, got %v", p.Spread)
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

func TestArenaSpawnCoverage(t *testing.T) {
	arenas, err := loadArenas()
	if err != nil {
		t.Fatal(err)
	}
	regular := 0
	for _, world := range arenas {
		if world.Extraction {
			continue
		}
		regular++
		t.Run(world.ID, func(t *testing.T) {
			if len(world.Zones) != 3 || world.Zones[2].bounds != world.Bounds {
				t.Fatalf("expected three zones ending at the arena bounds, got %+v", world.Zones)
			}
			for _, zone := range world.Zones {
				var counts [2]int
				for _, position := range world.Spawns {
					x, z := position[0], position[1]
					if world.clear(x, z, zone.bounds) {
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
		})
	}
	if regular != 3 {
		t.Fatalf("expected three bounty arenas, got %d", regular)
	}
}

func TestHostArenaSelection(t *testing.T) {
	worlds, err := loadArenas()
	if err != nil {
		t.Fatal(err)
	}
	m := newMatch(worlds[0], worlds[1:]...)
	host := &player{ID: 1, Host: true}
	m.players["host"], m.players["guest"] = host, &player{ID: 2}
	now := time.Unix(100, 0)
	update := m.config
	update.Map = "unknown"
	if err := m.command(host, action{Type: "settings", Settings: update}, now); err == nil {
		t.Fatal("accepted an unknown arena")
	}
	update.Map = "drydock"
	if err := m.command(host, action{Type: "settings", Settings: update}, now); err != nil {
		t.Fatal(err)
	}
	if err := m.command(host, action{Type: "start"}, now); err != nil {
		t.Fatal(err)
	}
	state := m.snapshot(now)
	if state.Map != "drydock" || state.Zone != worlds[1].Zones[0].bounds || len(m.walls) != len(worlds[1].bulletColliders()) {
		t.Fatalf("round did not switch map, zone, and colliders together: %s %+v", state.Map, state.Zone)
	}
	if err := m.command(host, action{Type: "deploy", Weapon: "pulse"}, now); err != nil || !worlds[1].clear(host.X, host.Z, state.Zone) {
		t.Fatalf("selected map did not supply a valid spawn: %v", err)
	}
	m.finish("Round ended")
	if err := m.command(host, action{Type: "lobby"}, now); err != nil {
		t.Fatal(err)
	}
	update.Map = "random"
	if err := m.command(host, action{Type: "settings", Settings: update}, now); err != nil {
		t.Fatal(err)
	}
	if err := m.command(host, action{Type: "start"}, now); err != nil || m.mapIndex(m.snapshot(now).Map) < 0 {
		t.Fatalf("random round did not select a known arena: %v", err)
	}
}

func TestSuddenDeathAtTimeLimit(t *testing.T) {
	for _, tc := range []struct {
		mode, winner string
		teams        [4]int
	}{
		{mode: "ffa", winner: "Charlie wins"},
		{mode: "teams", winner: "Amber wins", teams: [4]int{1, 2, 1, 2}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			now := time.Unix(100, 0)
			m := newMatch(arena{})
			m.config.Mode, m.stage, m.ends = tc.mode, "play", now
			for i, name := range []string{"Alpha", "Bravo", "Charlie", "Delta"} {
				bounty := 1
				if i < 2 {
					bounty = 9
				}
				m.players[name] = &player{ID: i + 1, Name: name, Team: tc.teams[i], Bounty: bounty, Active: true, lastSeen: now}
			}
			m.tick(now)
			state := m.snapshot(now)
			if state.Stage != "play" || !state.SuddenDeath || state.Winner != "" {
				t.Fatalf("a tied clock did not enter sudden death: %+v", state)
			}
			m.eliminate(m.players["Charlie"], m.players["Delta"], now)
			state = m.snapshot(now)
			if state.Stage != "end" || state.Winner != tc.winner || !state.SuddenDeath || state.Highlights == nil || state.Highlights.Steal.Player != "Charlie" {
				t.Fatalf("the first overtime elimination did not decide the round: %+v", state)
			}
		})
	}
}

func TestRoundHighlightsAndMostWanted(t *testing.T) {
	now := time.Unix(100, 0)
	m := newMatch(arena{})
	for i, name := range []string{"Alpha", "Bravo", "Charlie", "Delta"} {
		m.players[name] = &player{ID: i + 1, Name: name, lastSeen: now}
	}
	if err := m.start(now); err != nil {
		t.Fatal(err)
	}
	if state := m.snapshot(now); state.MostWanted != 0 || state.Highlights != nil {
		t.Fatal("the round started with a wanted bounty or highlights")
	}
	a, b := m.players["Alpha"], m.players["Bravo"]
	m.eliminate(a, b, now)
	m.eliminate(a, m.players["Charlie"], now)
	if state := m.snapshot(now); state.MostWanted != 3 {
		t.Fatalf("wanted bounty = %d, want 3", state.MostWanted)
	}
	m.eliminate(b, m.players["Delta"], now.Add(respawnDelay))
	m.eliminate(b, a, now.Add(respawnDelay))
	if state := m.snapshot(now); state.MostWanted != 5 {
		t.Fatalf("wanted bounty = %d after the comeback, want 5", state.MostWanted)
	}
	for _, p := range m.players {
		p.lastSeen = m.ends
	}
	m.tick(m.ends)
	want := roundHighlights{Steal: highlight{"Bravo", 3}, Streak: highlight{"Alpha", 2}, Comeback: highlight{"Bravo", 2}}
	state := m.snapshot(m.ends)
	if state.Stage != "end" || state.Winner != "Bravo wins" || state.SuddenDeath || state.Highlights == nil || *state.Highlights != want {
		t.Fatalf("unexpected result or highlights: %+v, awards %+v", state, state.Highlights)
	}
	if err := m.start(m.ends); err != nil {
		t.Fatal(err)
	}
	if m.highlights != (roundHighlights{}) || m.suddenDeath || a.streak != 0 || b.deficit != 0 {
		t.Fatal("the next round carried earlier results")
	}
}

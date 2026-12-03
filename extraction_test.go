package main

import (
	"errors"
	"math"
	"testing"
	"time"
)

func testModeMatch(t *testing.T) *match {
	t.Helper()
	arenas, err := loadArenas()
	if err != nil {
		t.Fatal(err)
	}
	return newMatch(arenas[0], arenas[1:]...)
}

func joinModePlayer(t *testing.T, game *match, name string, host bool, now time.Time) *player {
	t.Helper()
	const secret = "test-host"
	var admin string
	if host {
		admin = secret
	}
	p, err := game.join(name, admin, secret, now)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func runModeAction(t *testing.T, game *match, p *player, a action, now time.Time) {
	t.Helper()
	if err := game.command(p, a, now); err != nil {
		t.Fatalf("%s failed for %s: %v", a.Type, p.Name, err)
	}
}

func rejectModeAction(t *testing.T, game *match, p *player, a action, now time.Time) {
	t.Helper()
	if err := game.command(p, a, now); err == nil {
		t.Fatalf("%s unexpectedly succeeded for %s: %+v", a.Type, p.Name, a)
	}
}

func TestDuelRequiresTwoPlayersAndEndsAtFiveKills(t *testing.T) {
	now := time.Unix(100, 0)
	game := testModeMatch(t)
	host := joinModePlayer(t, game, "Host", true, now)
	configure := action{Type: "settings", Settings: settings{Mode: "duel", Map: "switchyard", Goal: "bounty", Target: 22}}
	rejectModeAction(t, game, host, configure, now)

	opponent := joinModePlayer(t, game, "Opponent", false, now)
	rejectModeAction(t, game, opponent, configure, now)
	runModeAction(t, game, host, configure, now)
	if game.config.Goal != "kills" || game.config.Target != 5 {
		t.Fatalf("unexpected duel settings: %+v", game.config)
	}

	third := joinModePlayer(t, game, "Third", false, now)
	rejectModeAction(t, game, host, configure, now)
	rejectModeAction(t, game, host, action{Type: "start"}, now)
	for token, p := range game.players {
		if p == third {
			game.disconnect(token)
		}
	}
	runModeAction(t, game, host, action{Type: "start"}, now)
	if !game.ends.IsZero() {
		t.Fatal("duel started with a timer")
	}

	deploy := action{Type: "deploy", Weapon: "pulse"}
	runModeAction(t, game, host, deploy, now)
	for kill := 1; kill <= 5; kill++ {
		runModeAction(t, game, opponent, deploy, now)
		now = now.Add(spawnShield)
		game.damage(host, opponent, maxHealth, now)
		state := game.snapshot(now)
		if host.Kills != kill || opponent.Deaths != kill || opponent.Alive {
			t.Fatalf("elimination %d did not update duel stats", kill)
		}
		if host.Bounty != 0 || opponent.Bounty != 0 || state.MostWanted != 0 || state.Highlights != nil ||
			len(state.Feed) == 0 || state.Feed[len(state.Feed)-1].Amount != 0 {
			t.Fatalf("duel elimination %d awarded bounty", kill)
		}
		if kill < 5 && state.Stage != "play" {
			t.Fatalf("duel ended after %d kills", kill)
		}
		now = now.Add(respawnDelay)
	}
	if game.stage != "end" || game.winner != "Host wins" {
		t.Fatalf("fifth kill left duel in %q with winner %q", game.stage, game.winner)
	}
}

func TestExtractionSoloLoadoutLootAndExpiry(t *testing.T) {
	now := time.Unix(100, 0)
	game := testModeMatch(t)
	host := joinModePlayer(t, game, "Host", true, now)
	runModeAction(t, game, host, action{Type: "settings", Settings: settings{Mode: "extraction", Minutes: 3}}, now)
	rejectModeAction(t, game, host, action{Type: "loadout", Items: itemCounts{Pulse: 2}}, now)
	rejectModeAction(t, game, host, action{Type: "loadout", Items: itemCounts{Heal: -1}}, now)
	rejectModeAction(t, game, host, action{Type: "loadout", Items: itemCounts{Heal: 4}}, now)
	loadout := itemCounts{Pulse: 1, Heal: 3}
	runModeAction(t, game, host, action{Type: "loadout", Items: loadout}, now)
	runModeAction(t, game, host, action{Type: "start"}, now)
	ends := now.Add(3 * time.Minute)
	state := game.snapshotFor(now, host)
	if state.Map != "frontier" || state.Zone != game.arena.Bounds || state.Ends != ends.UnixMilli() ||
		len(state.Loot) != len(game.arena.Chests) || len(state.Exits) != len(game.arena.Extractions) {
		t.Fatal("solo raid did not start with the full extraction map, loot, exits, and timer")
	}

	rejectModeAction(t, game, host, action{Type: "deploy", Weapon: "rail"}, now)
	if funds := host.profile.read(); funds != startingFunds() {
		t.Fatalf("rejected deploy changed the stash: %+v", funds)
	}
	runModeAction(t, game, host, action{Type: "deploy", Weapon: "pulse"}, now)
	if host.carried.Items != loadout || host.profile.read().Stash != (itemCounts{Scatter: 1, Rail: 1}) {
		t.Fatal("deployment did not move the loadout from the stash to the raid")
	}
	game.equip(host, "rail", now)
	if host.Weapon != "pulse" {
		t.Fatal("equipped a gun left in the stash")
	}
	game.equip(host, knifeWeapon, now)
	if host.Weapon != knifeWeapon {
		t.Fatal("could not equip the knife")
	}
	rejectModeAction(t, game, host, action{Type: "buy", Item: "heal"}, now)
	rejectModeAction(t, game, host, action{Type: "heal"}, now)
	host.HP = maxHealth - healAmount - 1
	runModeAction(t, game, host, action{Type: "heal"}, now)
	if host.carried.Items.Heal != 2 || host.HP != maxHealth-1 {
		t.Fatal("heal did not consume one carried item and restore health")
	}

	chest := game.loot[0]
	host.X, host.Z = chest.X+lootReach+1, chest.Z
	loot := action{Type: "interact", Target: chest.ID}
	rejectModeAction(t, game, host, loot, now)
	host.X, host.Z = chest.X, chest.Z
	runModeAction(t, game, host, loot, now)
	rejectModeAction(t, game, host, loot, now)
	expectedCarried := itemCounts{Pulse: 1, Heal: 2}
	expectedCarried.add(chest.pack.Items, 1)
	wantFunds := raidFunds{Stash: itemCounts{Scatter: 1, Rail: 1}, Coins: 100}
	if host.carried != (raidPack{Items: expectedCarried, Coins: chest.pack.Coins}) || host.profile.read() != wantFunds {
		t.Fatal("looting did not add items and coins to the carried pack only")
	}

	host.lastSeen = ends
	game.tick(ends)
	state = game.snapshotFor(ends, host)
	if state.Stage != "end" || state.Extraction == nil || state.Extraction.Status != "dead" || host.Alive ||
		host.carried != (raidPack{}) || host.profile.read() != wantFunds {
		t.Fatal("raid expiry banked gear or left its player deployed")
	}
}

func TestExtractionBodyLootAndBanking(t *testing.T) {
	now := time.Unix(100, 0)
	game := testModeMatch(t)
	host := joinModePlayer(t, game, "Host", true, now)
	guest := joinModePlayer(t, game, "Guest", false, now)
	runModeAction(t, game, host, action{Type: "settings", Settings: settings{Mode: "extraction", Minutes: 3}}, now)
	runModeAction(t, game, guest, action{Type: "loadout", Items: itemCounts{Scatter: 1, Heal: 1}}, now)
	runModeAction(t, game, host, action{Type: "start"}, now)
	runModeAction(t, game, host, action{Type: "deploy", Weapon: "pulse"}, now)
	runModeAction(t, game, guest, action{Type: "deploy", Weapon: "scatter"}, now)

	chest := game.loot[0]
	guest.X, guest.Z = chest.X, chest.Z
	runModeAction(t, game, guest, action{Type: "interact", Target: chest.ID}, now)
	guestPack := guest.carried
	guestFunds := guest.profile.read()
	now = now.Add(spawnShield)
	game.damage(host, guest, maxHealth, now)
	if guest.Alive || guest.raidOutcome != "dead" || guest.carried != (raidPack{}) || guest.profile.read() != guestFunds {
		t.Fatal("defeated player's carried gear was retained or banked")
	}
	now = now.Add(respawnDelay)
	rejectModeAction(t, game, guest, action{Type: "deploy", Weapon: "scatter"}, now)

	body := game.loot[len(game.loot)-1]
	if body.Kind != "body" || body.bounds != chest.bounds || body.pack != guestPack {
		t.Fatalf("expected the defeated player's gear at their body, got %+v", body)
	}
	hostFunds := host.profile.read()
	want := host.carried
	want.Items.add(guestPack.Items, 1)
	want.Coins += guestPack.Coins
	host.X, host.Z = body.X, body.Z
	runModeAction(t, game, host, action{Type: "interact", Target: body.ID}, now)
	if host.carried != want || host.profile.read() != hostFunds {
		t.Fatal("looting the body did not transfer its pack to the surviving player")
	}

	exit := game.arena.Extractions[0]
	extract := action{Type: "interact", Target: exit.ID}
	host.X, host.Z = exit.X+exit.Radius+1, exit.Z
	rejectModeAction(t, game, host, extract, now)
	host.X, host.Z = exit.X, exit.Z
	runModeAction(t, game, host, extract, now)
	rejectModeAction(t, game, host, extract, now)
	hostFunds.Stash.add(want.Items, 1)
	hostFunds.Coins += want.Coins
	state := game.snapshotFor(now, host)
	if host.profile.read() != hostFunds || host.carried != (raidPack{}) || host.Alive ||
		state.Stage != "end" || state.Extraction == nil || state.Extraction.Status != "extracted" {
		t.Fatal("extraction did not bank the carried pack exactly once and finish the raid")
	}
}

func TestExtractionMarketAndFailedSaves(t *testing.T) {
	now := time.Unix(100, 0)
	game := testModeMatch(t)
	host := joinModePlayer(t, game, "Host", true, now)
	saveFails := false
	persisted := startingFunds()
	host.useProfile(newRaidProfile(persisted, func(next raidFunds) error {
		if saveFails {
			return errors.New("test disk failure")
		}
		persisted = next
		return nil
	}))
	runModeAction(t, game, host, action{Type: "settings", Settings: settings{Mode: "extraction", Minutes: 3}}, now)
	runModeAction(t, game, host, action{Type: "buy", Item: "heal"}, now)
	runModeAction(t, game, host, action{Type: "sell", Item: "pulse"}, now)
	rejectModeAction(t, game, host, action{Type: "sell", Item: "pulse"}, now)
	want := raidFunds{Stash: itemCounts{Scatter: 1, Rail: 1, Heal: 4}, Coins: 120}
	if persisted != want || host.profile.read() != want {
		t.Fatalf("market balances differ: persisted %+v, want %+v", persisted, want)
	}
	saveFails = true
	rejectModeAction(t, game, host, action{Type: "buy", Item: "heal"}, now)
	if persisted != want || host.profile.read() != want {
		t.Fatal("failed market save changed the stash or coins")
	}
	saveFails = false

	runModeAction(t, game, host, action{Type: "start"}, now)
	rejectModeAction(t, game, host, action{Type: "deploy", Weapon: "pulse"}, now)
	deploy := action{Type: "deploy", Weapon: knifeWeapon}
	runModeAction(t, game, host, action{Type: "loadout", Items: itemCounts{Heal: 2}}, now)
	saveFails = true
	rejectModeAction(t, game, host, deploy, now)
	if host.Alive || host.carried != (raidPack{}) || host.profile.read() != want || persisted != want {
		t.Fatal("failed deploy save changed the stash or started deployment")
	}

	saveFails = false
	runModeAction(t, game, host, deploy, now)
	wantInRaid := want
	wantInRaid.Stash.Heal -= 2
	exit := game.arena.Extractions[0]
	host.X, host.Z = exit.X, exit.Z
	extract := action{Type: "interact", Target: exit.ID}
	saveFails = true
	rejectModeAction(t, game, host, extract, now)
	if !host.Alive || host.carried.Items.Heal != 2 || host.profile.read() != wantInRaid || persisted != wantInRaid {
		t.Fatal("failed extraction save changed gear or ended deployment")
	}
	saveFails = false
	runModeAction(t, game, host, extract, now)
	if host.profile.read() != want || persisted != want {
		t.Fatal("retrying extraction did not bank the gear exactly once")
	}
	runModeAction(t, game, host, action{Type: "buy", Item: "rail"}, now)
	rejectModeAction(t, game, host, action{Type: "buy", Item: "rail"}, now)
	want.Coins -= 90
	want.Stash.Rail++
	if host.profile.read() != want || persisted != want {
		t.Fatal("unaffordable purchase changed the stash or coins")
	}
}

func TestExtractionArenaGeometry(t *testing.T) {
	now := time.Unix(100, 0)
	game := testModeMatch(t)
	host := joinModePlayer(t, game, "Host", true, now)
	index := game.extractionMap()
	if index < 0 {
		t.Fatal("extraction arena is missing")
	}
	frontier := game.arenas[index]
	if !frontier.Extraction || frontier.ID != "frontier" {
		t.Fatal("Frontier Crossing is missing as the extraction arena")
	}
	config := game.config
	config.Map = frontier.ID
	rejectModeAction(t, game, host, action{Type: "settings", Settings: config}, now)
	for _, world := range game.arenas {
		if !world.Extraction && (world.Bounds.X >= frontier.Bounds.X || world.Bounds.Z >= frontier.Bounds.Z) {
			t.Errorf("%s is wider or longer than the extraction arena", world.ID)
		}
	}
	if len(frontier.Spawns) < maxPlayers || len(frontier.Chests) == 0 || len(frontier.Extractions) < 2 {
		t.Fatal("the extraction map lacks spawns, chests, or alternative exits")
	}
	for _, spawn := range frontier.Spawns {
		if !frontier.clear(spawn[0], spawn[1], frontier.Bounds) {
			t.Errorf("blocked spawn %v", spawn)
		}
	}
	for _, chest := range frontier.Chests {
		if !frontier.clear(chest.X, chest.Z, frontier.Bounds) {
			t.Errorf("blocked chest %+v", chest)
		}
	}
	seen := make(map[string]bool)
	for _, exit := range frontier.Extractions {
		if exit.ID == "" || seen[exit.ID] || exit.Label == "" || exit.Radius <= 0 {
			t.Errorf("invalid exit: %+v", exit)
		}
		seen[exit.ID] = true
		for x := exit.X - exit.Radius; x <= exit.X+exit.Radius; x++ {
			for z := exit.Z - exit.Radius; z <= exit.Z+exit.Radius; z++ {
				if math.Hypot(exit.X-x, exit.Z-z) <= exit.Radius && !frontier.clear(x, z, frontier.Bounds) {
					t.Errorf("%s contains a blocked space at (%g, %g)", exit.Label, x, z)
				}
			}
		}
	}
}

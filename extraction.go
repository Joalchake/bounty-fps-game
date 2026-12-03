package main

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"time"
)

const (
	lootReach  = 2.5
	healAmount = 45
	maxHeals   = 5
)

type itemCounts struct {
	Pulse   int `json:"pulse"`
	Scatter int `json:"scatter"`
	Rail    int `json:"rail"`
	Heal    int `json:"heal"`
}

func (i *itemCounts) slot(name string) *int {
	switch name {
	case "pulse":
		return &i.Pulse
	case "scatter":
		return &i.Scatter
	case "rail":
		return &i.Rail
	case "heal":
		return &i.Heal
	default:
		return nil
	}
}

func (i itemCounts) count(name string) int {
	if slot := i.slot(name); slot != nil {
		return *slot
	}
	return 0
}

func (i itemCounts) asLoadout(stash itemCounts) itemCounts {
	return itemCounts{
		Pulse:   max(0, min(i.Pulse, stash.Pulse, 1)),
		Scatter: max(0, min(i.Scatter, stash.Scatter, 1)),
		Rail:    max(0, min(i.Rail, stash.Rail, 1)),
		Heal:    max(0, min(i.Heal, stash.Heal, maxHeals)),
	}
}

func (i *itemCounts) add(other itemCounts, sign int) {
	i.Pulse += sign * other.Pulse
	i.Scatter += sign * other.Scatter
	i.Rail += sign * other.Rail
	i.Heal += sign * other.Heal
}

type raidFunds struct {
	Stash itemCounts `json:"stash"`
	Coins int        `json:"coins"`
}

func startingFunds() raidFunds {
	return raidFunds{Stash: itemCounts{Pulse: 1, Scatter: 1, Rail: 1, Heal: 3}, Coins: 100}
}

// A profile can be in several lobbies. Inventory mutations are serialized and
// become visible only after persistence succeeds.
type raidProfile struct {
	mu    sync.Mutex
	funds raidFunds
	save  func(raidFunds) error
}

func newRaidProfile(funds raidFunds, save func(raidFunds) error) *raidProfile {
	return &raidProfile{funds: funds, save: save}
}

func (p *raidProfile) read() raidFunds {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.funds
}

func (p *raidProfile) update(edit func(*raidFunds) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.funds
	if err := edit(&next); err != nil {
		return err
	}
	if next != p.funds && p.save != nil {
		if err := p.save(next); err != nil {
			return errors.New("The stash could not be saved. Try again.")
		}
	}
	p.funds = next
	return nil
}

func (p *player) useProfile(profile *raidProfile) {
	p.profile = profile
	p.loadout = (itemCounts{Pulse: 1, Heal: 2}).asLoadout(profile.read().Stash)
}

type raidPack struct {
	Items itemCounts
	Coins int
}

type raidLoot struct {
	bounds
	ID   string `json:"id"`
	Kind string `json:"kind"`
	pack raidPack
}

type marketListing struct {
	Item string `json:"item"`
	Buy  int    `json:"buy"`
	Sell int    `json:"sell"`
}

var raidMarket = []marketListing{
	{Item: "pulse", Buy: 60, Sell: 35},
	{Item: "scatter", Buy: 75, Sell: 45},
	{Item: "rail", Buy: 90, Sell: 55},
	{Item: "heal", Buy: 15, Sell: 8},
}

type extractionStatus struct {
	Stash     itemCounts      `json:"stash"`
	Coins     int             `json:"coins"`
	Loadout   itemCounts      `json:"loadout"`
	Carried   itemCounts      `json:"carried"`
	RaidCoins int             `json:"raidCoins"`
	Status    string          `json:"status"`
	Market    []marketListing `json:"market"`
}

func (m *match) extractionStatus(p *player) extractionStatus {
	funds := p.profile.read()
	status := "ready"
	if m.stage != "lobby" {
		switch {
		case p.raidOutcome != "":
			status = p.raidOutcome
		case p.Alive:
			status = "deployed"
		case !p.Active:
			status = "spectating"
		}
	}
	if status != "deployed" {
		p.loadout = p.loadout.asLoadout(funds.Stash)
	}
	return extractionStatus{
		Stash: funds.Stash, Coins: funds.Coins, Loadout: p.loadout, Carried: p.carried.Items,
		RaidCoins: p.carried.Coins, Status: status, Market: raidMarket,
	}
}

func (m *match) seedLoot() {
	m.loot = make([]raidLoot, 0, len(m.arena.Chests))
	for index, location := range m.arena.Chests {
		pack := raidPack{Coins: 20 + rand.IntN(31), Items: itemCounts{Heal: 1}}
		switch rand.IntN(5) {
		case 0:
			pack.Items.Pulse = 1
		case 1:
			pack.Items.Scatter = 1
		case 2:
			pack.Items.Rail = 1
		default:
			pack.Items.Heal++
		}
		m.loot = append(m.loot, raidLoot{bounds: location, ID: fmt.Sprintf("chest-%d", index+1), Kind: "chest", pack: pack})
	}
}

func (m *match) deployExtraction(p *player, name string, now time.Time) error {
	if p.raidOutcome != "" {
		return errors.New("Your raid has ended.")
	}
	if name == "" {
		name = knifeWeapon
		for _, gun := range []string{"pulse", "scatter", "rail"} {
			if p.loadout.count(gun) > 0 {
				name = gun
				break
			}
		}
	}
	if name != knifeWeapon && (name == "heal" || p.loadout.count(name) == 0) {
		return errors.New("Choose a gun in your loadout or your knife.")
	}
	spawn := m.spawnPoint(p)
	if spawn < 0 {
		return errors.New("All spawn points are occupied. Try again in a moment.")
	}
	if err := p.profile.update(func(funds *raidFunds) error {
		if p.loadout != p.loadout.asLoadout(funds.Stash) {
			return errors.New("Your stash changed. Update your loadout before deploying.")
		}
		funds.Stash.add(p.loadout, -1)
		return nil
	}); err != nil {
		p.loadout = p.loadout.asLoadout(p.profile.read().Stash)
		return err
	}
	p.carried = raidPack{Items: p.loadout}
	p.spawn(name, m.arena.Spawns[spawn], now)
	return nil
}

func (m *match) extractionCommand(p *player, a action) error {
	if m.config.Mode != "extraction" {
		return errors.New("This action is available in Extraction.")
	}
	deployed := m.stage == "play" && p.Alive && p.Active
	switch a.Type {
	case "loadout", "buy", "sell":
		if deployed {
			return errors.New("Use the stash between deployments.")
		}
		if a.Type == "loadout" {
			if a.Items != a.Items.asLoadout(p.profile.read().Stash) {
				return errors.New("Choose guns from your stash and bring up to five heals.")
			}
			p.loadout = a.Items
			return nil
		}
		return p.trade(a.Item, a.Type == "buy")
	case "interact":
		if deployed {
			return m.interact(p, a.Target)
		}
	case "heal":
		if deployed {
			return p.heal()
		}
	}
	return errors.New("Deploy to use that action.")
}

func (p *player) trade(name string, buy bool) error {
	for _, listing := range raidMarket {
		if listing.Item != name {
			continue
		}
		err := p.profile.update(func(funds *raidFunds) error {
			quantity := funds.Stash.slot(name)
			if buy {
				if funds.Coins < listing.Buy {
					return errors.New("You need more coins for this item.")
				}
				funds.Coins -= listing.Buy
				*quantity += 1
			} else {
				if *quantity == 0 {
					return errors.New("You do not have this item in your stash.")
				}
				funds.Coins += listing.Sell
				*quantity -= 1
			}
			return nil
		})
		if err == nil && !buy {
			p.loadout = p.loadout.asLoadout(p.profile.read().Stash)
		}
		return err
	}
	return errors.New("This item is unavailable at the market.")
}

func (p *player) heal() error {
	if p.carried.Items.Heal == 0 {
		return errors.New("You have no heals.")
	}
	if p.HP >= maxHealth {
		return errors.New("Your health is full.")
	}
	p.carried.Items.Heal--
	p.HP = min(maxHealth, p.HP+healAmount)
	return nil
}

func (m *match) interact(p *player, target string) error {
	closest := -1
	reach := lootReach
	origin := point{p.X, .5, p.Z}
	for index, loot := range m.loot {
		if target != "" && loot.ID != target {
			continue
		}
		dx, dz := loot.X-p.X, loot.Z-p.Z
		distance := math.Hypot(dx, dz)
		if distance > reach {
			continue
		}
		if distance > 0 {
			dir := point{x: dx / distance, z: dz / distance}
			end, _, _ := sphereTrace(origin, dir, distance, m.walls, nil)
			if end != origin.along(dir, distance) {
				continue
			}
		}
		closest, reach = index, distance
	}
	if closest >= 0 {
		pack := m.loot[closest].pack
		p.carried.Items.add(pack.Items, 1)
		p.carried.Coins += pack.Coins
		m.loot = slices.Delete(m.loot, closest, closest+1)
		return nil
	}
	for _, exit := range m.arena.Extractions {
		if (target == "" || target == exit.ID) && math.Hypot(p.X-exit.X, p.Z-exit.Z) <= exit.Radius {
			return m.extract(p)
		}
	}
	return errors.New("Move closer to available loot or into an extraction zone.")
}

func (m *match) extract(p *player) error {
	if err := p.profile.update(func(funds *raidFunds) error {
		funds.Stash.add(p.carried.Items, 1)
		funds.Coins += p.carried.Coins
		return nil
	}); err != nil {
		return err
	}
	p.carried, p.raidOutcome = raidPack{}, "extracted"
	p.loadout = p.loadout.asLoadout(p.profile.read().Stash)
	p.Alive, p.Crouched, p.Slide = false, false, nil
	p.input = controls{}
	m.knives = slices.DeleteFunc(m.knives, func(knife flyingKnife) bool { return knife.owner == p })
	m.checkRaid()
	return nil
}

func (m *match) dropRaidGear(p *player) {
	if p.carried != (raidPack{}) {
		m.nextBody++
		m.loot = append(m.loot, raidLoot{
			bounds: bounds{X: p.X, Z: p.Z}, ID: fmt.Sprintf("body-%d", m.nextBody), Kind: "body", pack: p.carried,
		})
	}
	p.carried, p.raidOutcome = raidPack{}, "dead"
	p.loadout = p.loadout.asLoadout(p.profile.read().Stash)
}

func (m *match) checkRaid() {
	for _, p := range m.players {
		if p.Active && p.raidOutcome == "" {
			return
		}
	}
	m.finish("Raid complete")
}

func (m *match) endRaid() {
	for _, p := range m.players {
		if p.Active && p.raidOutcome == "" {
			p.Alive, p.Crouched, p.Slide = false, false, nil
			p.carried, p.raidOutcome = raidPack{}, "dead"
			p.loadout = p.loadout.asLoadout(p.profile.read().Stash)
			p.input = controls{}
		}
	}
	m.finish("Raid time expired")
}

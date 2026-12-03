package main

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxPlayers    = 16
	maxHealth     = 150
	duelTarget    = 5
	eyeHeight     = 1.64
	bodyHeight    = 1.78
	headBase      = 1.28
	crouchDrop    = .54
	jumpDuration  = 550 * time.Millisecond
	jumpPeak      = .9
	moveSpeed     = 7.0
	crouchSpeed   = .75
	sprintSpeed   = 1.30
	slideDuration = 550 * time.Millisecond
	slideBoost    = .20
	regenDelay    = 2500 * time.Millisecond
	regenPeriod   = 200 * time.Millisecond
	bloomPerShot  = .006
	bloomLimit    = .040
	bloomDelay    = 160 * time.Millisecond
	bloomDecay    = .075
	spawnShield   = 5 * time.Second
	spawnSilence  = 3 * time.Second
	respawnDelay  = 2 * time.Second
)

type weapon struct {
	bodyDamage, headDamage, capacity, pellets int
	reach, spread                             float64
	cooldown, reload                          time.Duration
}

var weapons = map[string]weapon{
	"pulse":   {bodyDamage: 20, headDamage: 30, capacity: 24, pellets: 1, reach: 64, spread: .008, cooldown: 135 * time.Millisecond, reload: 1250 * time.Millisecond},
	"scatter": {bodyDamage: 45, headDamage: 100, capacity: 6, pellets: 8, reach: 25, spread: .10, cooldown: 620 * time.Millisecond, reload: 1450 * time.Millisecond},
	"rail":    {bodyDamage: 85, headDamage: 150, capacity: 8, pellets: 1, reach: 100, spread: .002, cooldown: 460 * time.Millisecond, reload: 1600 * time.Millisecond},
}

type settings struct {
	Mode    string `json:"mode"`
	Teams   string `json:"teams"`
	Map     string `json:"map"`
	Goal    string `json:"goal"`
	Minutes int    `json:"minutes"`
	Target  int    `json:"target"`
}
type controls struct {
	Forward float64 `json:"forward"`
	Strafe  float64 `json:"strafe"`
	Yaw     float64 `json:"yaw"`
	Pitch   float64 `json:"pitch"`
	Fire    bool    `json:"fire"`
	Throw   bool    `json:"throw"`
	Weapon  string  `json:"weapon"`
	Crouch  bool    `json:"crouch"`
	Sprint  bool    `json:"sprint"`
	Jump    bool    `json:"jump"`
	Slide   bool    `json:"slide"`
}

func (c controls) moveVector() (x, z float64) {
	length := max(1, math.Hypot(c.Forward, c.Strafe))
	sin, cos := math.Sincos(c.Yaw)
	return (sin*c.Forward + cos*c.Strafe) / length, (-cos*c.Forward + sin*c.Strafe) / length
}

type slide struct {
	Start   int64   `json:"start"`
	X       float64 `json:"x"`
	Z       float64 `json:"z"`
	Boosted bool    `json:"boosted,omitempty"`
}

type action struct {
	Type     string     `json:"type"`
	Weapon   string     `json:"weapon"`
	Player   int        `json:"player"`
	Team     int        `json:"team"`
	Settings settings   `json:"settings"`
	Items    itemCounts `json:"items"`
	Item     string     `json:"item"`
	Target   string     `json:"target"`
}
type magazine struct {
	ammo     int
	reloadAt int64
}

type player struct {
	ID       int     `json:"id"`
	Name     string  `json:"name"`
	Host     bool    `json:"host"`
	Team     int     `json:"team"`
	Active   bool    `json:"active"`
	Alive    bool    `json:"alive"`
	Crouched bool    `json:"crouched"`
	Life     int     `json:"life"`
	X        float64 `json:"x"`
	Z        float64 `json:"z"`
	Yaw      float64 `json:"yaw"`
	Pitch    float64 `json:"pitch"`
	HP       int     `json:"hp"`
	Bounty   int     `json:"bounty"`
	Kills    int     `json:"kills"`
	Deaths   int     `json:"deaths"`
	Weapon   string  `json:"weapon"`
	Ammo     int     `json:"ammo"`
	Spawned  int64   `json:"spawned"`
	Jumped   int64   `json:"jumped,omitempty"`
	Slide    *slide  `json:"slide,omitempty"`
	DeployAt int64   `json:"deployAt"`
	KilledBy int     `json:"killedBy,omitempty"`
	ReloadAt int64   `json:"reloadAt"`
	Spread   float64 `json:"spread,omitempty"`

	stowed   map[string]magazine
	input    controls
	lastSeen time.Time
	nextShot time.Time
	regenAt  time.Time
	bloom    float64
	bloomAt  time.Time
	streak   int
	deficit  int

	profile     *raidProfile
	loadout     itemCounts
	carried     raidPack
	raidOutcome string
}
type shot struct {
	ID     int        `json:"id"`
	By     int        `json:"by"`
	From   [3]float64 `json:"from"`
	To     [3]float64 `json:"to"`
	At     int64      `json:"at"`
	Hit    bool       `json:"hit"`
	Weapon string     `json:"weapon"`
	Kind   string     `json:"kind,omitempty"`
}
type elimination struct {
	By     string `json:"by"`
	Victim string `json:"victim"`
	Amount int    `json:"amount"`
}
type highlight struct {
	Player string `json:"player"`
	Value  int    `json:"value"`
}
type roundHighlights struct {
	Steal    highlight `json:"steal"`
	Streak   highlight `json:"streak"`
	Comeback highlight `json:"comeback"`
}
type snapshot struct {
	Stage       string            `json:"stage"`
	Settings    settings          `json:"settings"`
	Map         string            `json:"map"`
	Zone        bounds            `json:"zone"`
	Players     []*player         `json:"players"`
	Now         int64             `json:"now"`
	Ends        int64             `json:"ends"`
	Winner      string            `json:"winner"`
	Scores      [2]int            `json:"scores"`
	MostWanted  int               `json:"mostWanted,omitempty"`
	SuddenDeath bool              `json:"suddenDeath,omitempty"`
	Highlights  *roundHighlights  `json:"highlights,omitempty"`
	Shots       []shot            `json:"shots"`
	Feed        []elimination     `json:"feed"`
	Knives      []flyingKnife     `json:"knives,omitempty"`
	Extraction  *extractionStatus `json:"extraction,omitempty"`
	Loot        []raidLoot        `json:"loot,omitempty"`
	Exits       []extractionZone  `json:"exits,omitempty"`
}
type match struct {
	sync.Mutex
	arena       arena
	arenas      []arena
	walls       []bulletCollider
	zone        bounds
	stage       string
	config      settings
	players     map[string]*player
	nextID      int
	nextShot    int
	ends        time.Time
	winner      string
	suddenDeath bool
	highlights  roundHighlights
	knives      []flyingKnife
	nextKnife   int
	shots       []shot
	feed        []elimination
	loot        []raidLoot
	nextBody    int
}

func newMatch(a arena, others ...arena) *match {
	return &match{
		arena: a, arenas: append([]arena{a}, others...), walls: a.bulletColliders(), zone: a.Bounds,
		stage: "lobby", players: make(map[string]*player),
		config: settings{Mode: "ffa", Teams: "random", Map: "random", Goal: "time", Minutes: 10, Target: 15},
	}
}

func (m *match) mapIndex(id string) int {
	return slices.IndexFunc(m.arenas, func(a arena) bool { return a.ID == id })
}

func (m *match) orderedPlayers() []*player {
	players := make([]*player, 0, len(m.players))
	for _, p := range m.players {
		players = append(players, p)
	}
	sort.Slice(players, func(i, j int) bool { return players[i].ID < players[j].ID })
	return players
}

func (m *match) join(name, admin, secret string, now time.Time) (*player, error) {
	if len(m.players) >= maxPlayers {
		return nil, errors.New("This lobby is full (16 players).")
	}
	var clean strings.Builder
	for _, ch := range strings.TrimSpace(name) {
		if unicode.IsLetter(ch) || unicode.IsNumber(ch) || strings.ContainsRune(" -_.", ch) {
			clean.WriteRune(ch)
		}
	}
	chars := []rune(clean.String())
	if len(chars) < 1 || len(chars) > 18 {
		return nil, errors.New("Enter a name with 1–18 letters, numbers, spaces, or -_.")
	}
	name = string(chars)
	for _, p := range m.players {
		if strings.EqualFold(p.Name, name) {
			return nil, errors.New("That name is already in the lobby.")
		}
	}
	m.nextID++
	host := secret != "" && admin == secret
	p := &player{ID: m.nextID, Name: name, Host: host, Bounty: 1, Weapon: "pulse", lastSeen: now}
	p.useProfile(newRaidProfile(startingFunds(), nil))
	if !m.usesBounty() {
		p.Bounty = 0
	}
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	m.players[token] = p
	return p, nil
}

func (m *match) start(now time.Time) error {
	players := m.orderedPlayers()
	if m.config.Mode == "duel" && len(players) != 2 {
		return errors.New("Duel requires exactly two players.")
	}
	if len(players) == 0 || len(players) < 2 && m.config.Mode != "extraction" {
		return errors.New("At least two players are needed to start.")
	}
	mapIndex := m.roundMap()
	if mapIndex < 0 {
		return errors.New("That arena is unavailable.")
	}
	if m.config.Mode == "teams" {
		if m.config.Teams == "random" {
			rand.Shuffle(len(players), func(i, j int) { players[i], players[j] = players[j], players[i] })
			for i, p := range players {
				p.Team = i%2 + 1
			}
		} else {
			var teams [3]int
			for _, p := range players {
				teams[p.Team]++
			}
			if teams[0] > 0 || teams[1] == 0 || teams[2] == 0 {
				return errors.New("Assign every player and put at least one on each team.")
			}
		}
	}
	for _, p := range players {
		if m.config.Mode != "teams" {
			p.Team = 0
		}
		p.Active, p.Alive, p.Crouched = true, false, false
		p.Bounty, p.Kills, p.Deaths, p.HP, p.Ammo = 1, 0, 0, 0, 0
		if !m.usesBounty() {
			p.Bounty = 0
		}
		p.DeployAt, p.Spawned, p.ReloadAt, p.Jumped = 0, 0, 0, 0
		p.Slide = nil
		p.KilledBy = 0
		p.Spread = 0
		p.streak, p.deficit = 0, 0
		p.input = controls{}
		p.carried, p.raidOutcome = raidPack{}, ""
	}
	m.arena = m.arenas[mapIndex]
	m.walls, m.zone = m.arena.bulletColliders(), m.arena.Bounds
	for _, zone := range m.arena.Zones {
		if len(players) <= zone.Max {
			m.zone = zone.bounds
			break
		}
	}
	m.stage, m.winner = "play", ""
	m.suddenDeath, m.highlights = false, roundHighlights{}
	m.feed, m.shots, m.knives = nil, nil, nil
	m.ends = time.Time{}
	m.loot, m.nextBody = nil, 0
	if m.config.Mode == "extraction" {
		m.seedLoot()
	}
	if m.config.Mode == "extraction" || m.usesBounty() && m.config.Goal == "time" {
		m.ends = now.Add(time.Duration(m.config.Minutes) * time.Minute)
	}
	return nil
}

func valid(s settings) bool {
	if s.Mode == "duel" {
		return true
	}
	if s.Mode == "extraction" {
		return s.Minutes >= 3 && s.Minutes <= 15
	}
	return (s.Mode == "ffa" || s.Mode == "teams") && (s.Teams == "random" || s.Teams == "manual") &&
		(s.Goal == "time" || s.Goal == "bounty") && s.Minutes >= 3 && s.Minutes <= 15 && s.Target >= 5 && s.Target <= 30
}

func (m *match) usesBounty() bool {
	return m.config.Mode != "duel" && m.config.Mode != "extraction"
}

func (m *match) extractionMap() int {
	return slices.IndexFunc(m.arenas, func(a arena) bool { return a.Extraction })
}

func (m *match) roundMap() int {
	if m.config.Mode == "extraction" {
		return m.extractionMap()
	}
	if m.config.Map != "random" && m.config.Map != "" {
		index := m.mapIndex(m.config.Map)
		if index >= 0 && !m.arenas[index].Extraction {
			return index
		}
		return -1
	}
	var available []int
	for index, world := range m.arenas {
		if !world.Extraction {
			available = append(available, index)
		}
	}
	if len(available) == 0 {
		return -1
	}
	return available[rand.IntN(len(available))]
}

func (m *match) command(p *player, a action, now time.Time) error {
	if m.config.Mode == "extraction" && m.stage == "play" && !now.Before(m.ends) {
		m.endRaid()
	}
	switch a.Type {
	case "":
		return nil
	case "deploy":
		if m.stage != "play" || !p.Active || p.Alive || now.UnixMilli() < p.DeployAt {
			return errors.New("You cannot deploy yet.")
		}
		if m.config.Mode == "extraction" {
			return m.deployExtraction(p, a.Weapon, now)
		}
		if !validWeapon(a.Weapon) {
			return errors.New("Choose a weapon first.")
		}
		if !m.deploy(p, a.Weapon, now) {
			return errors.New("All spawn points are occupied. Try again in a moment.")
		}
	case "reload":
		m.reload(p, now)
	case "loadout", "buy", "sell", "interact", "heal":
		return m.extractionCommand(p, a)
	case "settings", "team", "start", "lobby":
		if !p.Host {
			return errors.New("Only the host can do that.")
		}
		switch a.Type {
		case "settings":
			next := a.Settings
			if m.stage != "lobby" || !valid(next) {
				return errors.New("Those match settings are unavailable.")
			}
			if next.Map == "" {
				next.Map = "random"
			}
			switch next.Mode {
			case "duel":
				if len(m.players) != 2 {
					return errors.New("Duel requires exactly two players.")
				}
				next.Teams, next.Goal, next.Target = "random", "kills", duelTarget
			case "extraction":
				index := m.extractionMap()
				if index < 0 {
					return errors.New("The extraction map is unavailable.")
				}
				next.Teams, next.Map, next.Goal, next.Target = "random", m.arenas[index].ID, "extract", 0
			}
			if next.Mode != "extraction" && next.Map != "random" {
				index := m.mapIndex(next.Map)
				if index < 0 || m.arenas[index].Extraction {
					return errors.New("That arena is unavailable.")
				}
			}
			m.config = next
			if !m.usesBounty() {
				for _, player := range m.players {
					player.Bounty = 0
				}
			}
		case "team":
			if m.stage != "lobby" || m.config.Mode != "teams" || m.config.Teams != "manual" || a.Team < 0 || a.Team > 2 {
				return errors.New("Manual team assignment is unavailable.")
			}
			for _, target := range m.players {
				if target.ID == a.Player {
					target.Team = a.Team
					return nil
				}
			}
			return errors.New("That player has left.")
		case "start":
			if m.stage != "lobby" {
				return errors.New("Return to the lobby before starting a round.")
			}
			return m.start(now)
		case "lobby":
			if m.stage != "end" {
				return errors.New("The round is still in progress.")
			}
			m.stage, m.winner = "lobby", ""
		}
	default:
		return errors.New("Unknown game action.")
	}
	return nil
}

func (m *match) spawnPoint(p *player) int {
	best, bestScore := -1, math.Inf(-1)
	for i, spawn := range m.arena.Spawns {
		x, z := spawn[0], spawn[1]
		if !m.arena.clear(x, z, m.zone) {
			continue
		}
		if p.Team == 1 && x > 0 || p.Team == 2 && x < 0 {
			continue
		}
		distance := 38.0
		for _, other := range m.players {
			if other == p || !other.Alive || !other.Active {
				continue
			}
			distance = min(distance, math.Hypot(x-other.X, z-other.Z))
		}
		if distance < 1.5 {
			continue
		}
		score := distance + rand.Float64()*6
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	return best
}

func (m *match) deploy(p *player, name string, now time.Time) bool {
	spawn := m.spawnPoint(p)
	if spawn < 0 {
		return false
	}
	p.spawn(name, m.arena.Spawns[spawn], now)
	return true
}

func (p *player) spawn(name string, location [2]float64, now time.Time) {
	p.X, p.Z = location[0], location[1]
	p.Yaw = math.Atan2(-p.X, p.Z)
	p.Pitch = 0
	p.input = controls{Yaw: p.Yaw}
	spec := weapons[name]
	p.Weapon, p.HP, p.Ammo, p.Alive = name, maxHealth, spec.capacity, true
	p.stowed = make(map[string]magazine, len(weapons))
	p.Crouched = false
	p.Spawned, p.ReloadAt, p.Jumped = now.UnixMilli(), 0, 0
	p.Slide = nil
	p.KilledBy = 0
	p.nextShot = now.Add(spawnSilence)
	p.regenAt = now.Add(regenDelay)
	p.Spread, p.bloom = spec.spread, 0
	p.bloomAt = time.Time{}
	p.Life++
}

func (m *match) equip(p *player, name string, now time.Time) {
	if m.config.Mode != "extraction" || name == knifeWeapon || p.carried.Items.count(name) > 0 {
		p.equip(name, now)
	}
}

func (m *match) reload(p *player, now time.Time) {
	if !p.Alive || m.stage != "play" {
		return
	}
	spec, ok := weapons[p.Weapon]
	if ok && p.Ammo < spec.capacity && p.ReloadAt == 0 {
		p.ReloadAt = now.Add(spec.reload).UnixMilli()
	}
}

func (m *match) tick(now time.Time) {
	m.Lock()
	defer m.Unlock()
	for token, p := range m.players {
		if now.Sub(p.lastSeen) > 25*time.Second {
			m.disconnect(token)
		}
	}
	if m.stage != "play" {
		return
	}
	active := 0
	var teams [3]int
	for _, p := range m.players {
		if p.Active {
			active++
			teams[p.Team]++
		}
	}
	if m.config.Mode == "extraction" {
		if !now.Before(m.ends) {
			m.endRaid()
			return
		}
		m.checkRaid()
		if m.stage != "play" {
			return
		}
	} else if active < 2 || m.config.Mode == "teams" && (teams[1] == 0 || teams[2] == 0) {
		m.finish("Round ended · players left")
		return
	}
	for len(m.shots) > 0 && now.UnixMilli()-m.shots[0].At > 380 {
		m.shots = m.shots[1:]
	}
	if m.usesBounty() && !m.suddenDeath && !m.ends.IsZero() && !now.Before(m.ends) {
		if winner := m.leader(); winner != "" {
			m.finish(winner)
			return
		}
		m.suddenDeath = true
	}
	for _, p := range m.players {
		if !p.Alive || !p.Active {
			continue
		}
		if p.ReloadAt > 0 && now.UnixMilli() >= p.ReloadAt {
			p.Ammo, p.ReloadAt = weapons[p.Weapon].capacity, 0
		}
		if now.Sub(p.lastSeen) > 220*time.Millisecond {
			p.Crouched = false
			p.Slide = nil
			continue
		}
		input := p.input
		p.Yaw, p.Pitch = input.Yaw, input.Pitch
		dx, dz := p.moveStep(now.UnixMilli())
		if m.arena.clear(p.X+dx, p.Z, m.zone) {
			p.X += dx
		}
		if m.arena.clear(p.X, p.Z+dz, m.zone) {
			p.Z += dz
		}
	}
	m.advanceKnives(now)
	if m.stage != "play" {
		return
	}
	for _, p := range m.players {
		throw := p.input.Throw
		p.input.Throw = false
		if !p.Alive || !p.Active || now.Sub(p.lastSeen) > 220*time.Millisecond ||
			p.ReloadAt != 0 || now.Before(p.nextShot) {
			continue
		}
		if p.Weapon == knifeWeapon {
			if throw || p.input.Fire {
				m.useKnife(p, now, throw)
			}
		} else if p.input.Fire {
			if p.Ammo == 0 {
				m.reload(p, now)
			} else {
				m.fire(p, now)
			}
		}
		if m.stage != "play" {
			return
		}
	}
	for _, p := range m.players {
		if !p.Alive || !p.Active {
			continue
		}
		if p.Weapon == "pulse" {
			p.Spread = weapons["pulse"].spread + p.pulseBloom(now)
		}
		if m.config.Mode != "extraction" && p.HP < maxHealth && !now.Before(p.regenAt) {
			heal := min(maxHealth-p.HP, 1+int(now.Sub(p.regenAt)/regenPeriod))
			p.HP += heal
			p.regenAt = p.regenAt.Add(time.Duration(heal) * regenPeriod)
		}
	}
}

func (p *player) pulseBloom(now time.Time) float64 {
	return max(0, p.bloom-max(0, now.Sub(p.bloomAt).Seconds())*bloomDecay)
}

func (p *player) jumpHeight(now int64) float64 {
	if p.Jumped == 0 {
		return 0
	}
	progress := float64(now-p.Jumped) / float64(jumpDuration.Milliseconds())
	return max(0, 4*jumpPeak*progress*(1-progress))
}

func (p *player) startSlide(now int64) {
	if !p.input.Sprint || p.input.Forward <= 0 || p.Slide != nil && now-p.Slide.Start < slideDuration.Milliseconds() {
		return
	}
	start := now
	if p.Jumped != 0 && now-p.Jumped < jumpDuration.Milliseconds() {
		if now-p.Jumped <= jumpDuration.Milliseconds()/2 {
			return
		}
		start = p.Jumped + jumpDuration.Milliseconds()
	}
	x, z := p.input.moveVector()
	p.Slide = &slide{Start: start, X: x, Z: z, Boosted: start > now}
}

func (p *player) moveStep(now int64) (dx, dz float64) {
	const step = moveSpeed / 60
	p.Crouched = p.input.Crouch
	if s := p.Slide; s != nil {
		elapsed := now - s.Start
		switch {
		case elapsed < 0:
			p.Crouched = false
		case elapsed < slideDuration.Milliseconds():
			p.Crouched = true
			startSpeed := sprintSpeed
			if s.Boosted {
				startSpeed += slideBoost
			}
			progress := float64(elapsed) / float64(slideDuration.Milliseconds())
			scale := startSpeed + (crouchSpeed-startSpeed)*progress
			return s.X * step * scale, s.Z * step * scale
		default:
			p.Slide = nil
		}
	}
	scale := 1.0
	if p.Crouched {
		scale = crouchSpeed
	} else if p.input.Sprint && p.input.Forward > 0 {
		scale = sprintSpeed
	}
	x, z := p.input.moveVector()
	return x * step * scale, z * step * scale
}

func (m *match) fire(p *player, now time.Time) {
	spec := weapons[p.Weapon]
	p.Ammo--
	p.nextShot = now.Add(spec.cooldown)
	p.regenAt = now.Add(regenDelay)
	spread := spec.spread
	if p.Weapon == "pulse" {
		bloom := p.pulseBloom(now)
		spread += bloom
		p.bloom = min(bloomLimit, bloom+bloomPerShot)
		p.bloomAt = now.Add(bloomDelay)
	}
	shotTime := now.UnixMilli()
	origin := p.eyes(shotTime)
	targets := m.targets(p, shotTime)
	first := point{}
	damage := make(map[*player]int)
	var victims []*player
	for i := 0; i < spec.pellets; i++ {
		yaw := p.Yaw + (rand.Float64()-.5)*spread
		pitch := p.input.Pitch + (rand.Float64()-.5)*spread
		end, victim, head := sphereTrace(origin, aim(yaw, pitch), spec.reach, m.walls, targets)
		if i == 0 {
			first = end
		}
		if !canDamage(p, victim, now) {
			continue
		}
		if damage[victim] == 0 {
			victims = append(victims, victim)
		}
		pelletDamage := spec.bodyDamage
		if head {
			pelletDamage = spec.headDamage
		}
		damage[victim] += pelletDamage
	}
	for _, victim := range victims {
		// Each pellet contributes a fraction of the shot's damage. Round once per victim.
		dealt := (damage[victim] + spec.pellets/2) / spec.pellets
		m.damage(p, victim, dealt, now)
		if m.stage != "play" {
			break
		}
	}
	m.recordAttack(p, origin, first, now, len(victims) > 0, p.Weapon, "")
}

func (p *player) eyes(at int64) point {
	y := p.jumpHeight(at) + eyeHeight
	if p.Crouched {
		y -= crouchDrop
	}
	return point{p.X, y, p.Z}
}

func (m *match) targets(attacker *player, at int64) []bulletCollider {
	targets := make([]bulletCollider, 0, 2*len(m.players))
	for _, other := range m.players {
		if attacker == other || !other.Alive || !other.Active {
			continue
		}
		height := bodyHeight
		if other.Crouched {
			height -= crouchDrop
		}
		feet := other.jumpHeight(at)
		neck := feet + headBase*(height/bodyHeight)
		targets = append(targets,
			bulletCollider{
				low:    point{other.X - .34, feet, other.Z - .34},
				high:   point{other.X + .34, neck, other.Z + .34},
				player: other,
			},
			bulletCollider{
				low:    point{other.X - .21, neck, other.Z - .21},
				high:   point{other.X + .21, feet + height, other.Z + .21},
				player: other,
				head:   true,
			},
		)
	}
	return targets
}

func canDamage(attacker, victim *player, now time.Time) bool {
	return victim != nil && (attacker.Team == 0 || attacker.Team != victim.Team) &&
		now.UnixMilli() >= victim.Spawned+spawnShield.Milliseconds()
}

func (m *match) damage(attacker, victim *player, amount int, now time.Time) {
	victim.HP = max(0, victim.HP-amount)
	victim.regenAt = now.Add(regenDelay)
	if victim.HP == 0 {
		m.eliminate(attacker, victim, now)
	}
}

func (m *match) recordAttack(p *player, from, to point, now time.Time, hit bool, weapon, kind string) {
	m.nextShot++
	m.shots = append(m.shots, shot{
		ID: m.nextShot, By: p.ID, From: from.array(), To: to.array(),
		At: now.UnixMilli(), Hit: hit, Weapon: weapon, Kind: kind,
	})
}

func (m *match) scores() [2]int {
	var scores [2]int
	for _, p := range m.players {
		if p.Active && p.Team > 0 {
			scores[p.Team-1] += p.Bounty - 1
		}
	}
	return scores
}

func (m *match) topBounty() int {
	best := 1
	for _, p := range m.players {
		if p.Active {
			best = max(best, p.Bounty)
		}
	}
	return best
}

func (h *highlight) record(p *player, value int) {
	if value > h.Value {
		*h = highlight{Player: p.Name, Value: value}
	}
}

func (m *match) trackComebacks(killer *player) {
	best := m.topBounty()
	for _, p := range m.players {
		if !p.Active {
			continue
		}
		if p.Bounty < best {
			p.deficit = max(p.deficit, best-p.Bounty)
		} else {
			if p == killer {
				m.highlights.Comeback.record(p, p.deficit)
			}
			p.deficit = 0
		}
	}
}

func (m *match) eliminate(killer, killed *player, now time.Time) {
	amount := 0
	killer.Kills++
	killed.Deaths++
	if m.usesBounty() {
		amount = killed.Bounty
		killer.Bounty += amount
		killed.Bounty = 1
		killer.streak++
		killed.streak = 0
		m.highlights.Steal.record(killer, amount)
		m.highlights.Streak.record(killer, killer.streak)
		m.trackComebacks(killer)
	}
	killed.HP = 0
	killed.Alive, killed.Crouched = false, false
	killed.Jumped = 0
	killed.Slide = nil
	killed.KilledBy = killer.ID
	killed.DeployAt = now.Add(respawnDelay).UnixMilli()
	m.feed = append(m.feed, elimination{killer.Name, killed.Name, amount})
	if len(m.feed) > 6 {
		m.feed = m.feed[1:]
	}
	switch m.config.Mode {
	case "extraction":
		m.dropRaidGear(killed)
		m.checkRaid()
		return
	case "duel":
		if killer.Kills >= duelTarget {
			m.finish(winnerFor(killer))
		}
		return
	}
	if m.suddenDeath {
		m.finish(winnerFor(killer))
		return
	}
	if m.config.Goal != "bounty" {
		return
	}
	score := killer.Bounty
	if killer.Team > 0 {
		score = m.scores()[killer.Team-1]
	}
	if score >= m.config.Target {
		m.finish(winnerFor(killer))
	}
}

var teamNames = [3]string{"", "Amber", "Teal"}

func winnerFor(p *player) string {
	if p.Team > 0 {
		return teamNames[p.Team] + " wins"
	}
	return p.Name + " wins"
}

func (m *match) leader() string {
	if m.config.Mode == "teams" {
		scores := m.scores()
		switch {
		case scores[0] > scores[1]:
			return teamNames[1] + " wins"
		case scores[1] > scores[0]:
			return teamNames[2] + " wins"
		default:
			return ""
		}
	}
	var best *player
	tied := false
	for _, p := range m.players {
		if !p.Active {
			continue
		}
		switch {
		case best == nil || p.Bounty > best.Bounty:
			best, tied = p, false
		case p.Bounty == best.Bounty:
			tied = true
		}
	}
	if best == nil || tied {
		return ""
	}
	return winnerFor(best)
}

func (m *match) finish(winner string) {
	m.stage, m.winner, m.knives = "end", winner, nil
}

func (m *match) snapshot(now time.Time) snapshot {
	var wanted int
	var highlights *roundHighlights
	if m.usesBounty() && m.stage == "play" {
		if best := m.topBounty(); best > 1 {
			wanted = best
		}
	} else if m.usesBounty() && m.stage == "end" {
		highlights = &m.highlights
	}
	state := snapshot{
		Stage: m.stage, Settings: m.config, Map: m.arena.ID, Zone: m.zone, Players: m.orderedPlayers(),
		Now: now.UnixMilli(), Ends: m.ends.UnixMilli(), Winner: m.winner,
		Scores: m.scores(), MostWanted: wanted, SuddenDeath: m.suddenDeath && m.stage != "lobby", Highlights: highlights,
		Shots: m.shots, Feed: m.feed, Knives: m.knives,
	}
	if m.config.Mode == "extraction" && m.stage == "play" {
		state.Loot, state.Exits = m.loot, m.arena.Extractions
	}
	return state
}

func (m *match) snapshotFor(now time.Time, p *player) snapshot {
	state := m.snapshot(now)
	if m.config.Mode == "extraction" && p != nil {
		status := m.extractionStatus(p)
		state.Extraction = &status
	}
	return state
}

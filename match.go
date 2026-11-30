package main

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxPlayers   = 16
	eyeHeight    = 1.64
	moveSpeed    = 7.0
	spawnShield  = 5 * time.Second
	spawnSilence = 3 * time.Second
	respawnDelay = 2 * time.Second
)

type weapon struct {
	damage, capacity, pellets int
	reach, spread             float64
	cooldown, reload          time.Duration
}

var weapons = map[string]weapon{
	"pulse":   {24, 24, 1, 64, .008, 135 * time.Millisecond, 1250 * time.Millisecond},
	"scatter": {17, 6, 8, 25, .10, 620 * time.Millisecond, 1450 * time.Millisecond},
	"rail":    {72, 8, 1, 100, .002, 460 * time.Millisecond, 1600 * time.Millisecond},
}

type settings struct {
	Mode    string `json:"mode"`
	Teams   string `json:"teams"`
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
}
type action struct {
	Type     string   `json:"type"`
	Weapon   string   `json:"weapon"`
	Player   int      `json:"player"`
	Team     int      `json:"team"`
	Settings settings `json:"settings"`
}
type player struct {
	ID       int     `json:"id"`
	Name     string  `json:"name"`
	Host     bool    `json:"host"`
	Team     int     `json:"team"`
	Active   bool    `json:"active"`
	Alive    bool    `json:"alive"`
	Life     int     `json:"life"`
	X        float64 `json:"x"`
	Z        float64 `json:"z"`
	Yaw      float64 `json:"yaw"`
	HP       int     `json:"hp"`
	Bounty   int     `json:"bounty"`
	Kills    int     `json:"kills"`
	Deaths   int     `json:"deaths"`
	Weapon   string  `json:"weapon"`
	Ammo     int     `json:"ammo"`
	Spawned  int64   `json:"spawned"`
	DeployAt int64   `json:"deployAt"`
	ReloadAt int64   `json:"reloadAt"`

	input    controls
	lastSeen time.Time
	nextShot time.Time
}
type shot struct {
	ID   int        `json:"id"`
	By   int        `json:"by"`
	From [3]float64 `json:"from"`
	To   [3]float64 `json:"to"`
	At   int64      `json:"at"`
	Hit  bool       `json:"hit"`
}
type elimination struct {
	By     string `json:"by"`
	Victim string `json:"victim"`
	Amount int    `json:"amount"`
}
type snapshot struct {
	Stage    string        `json:"stage"`
	Settings settings      `json:"settings"`
	Zone     bounds        `json:"zone"`
	Players  []*player     `json:"players"`
	Now      int64         `json:"now"`
	Ends     int64         `json:"ends"`
	Winner   string        `json:"winner"`
	Scores   [2]int        `json:"scores"`
	Shots    []shot        `json:"shots"`
	Feed     []elimination `json:"feed"`
}
type match struct {
	sync.Mutex
	arena    arena
	zone     bounds
	stage    string
	config   settings
	players  map[string]*player
	nextID   int
	nextShot int
	ends     time.Time
	winner   string
	shots    []shot
	feed     []elimination
}

func newMatch(a arena) *match {
	return &match{
		arena: a, zone: a.Bounds, stage: "lobby", players: make(map[string]*player),
		config: settings{Mode: "ffa", Teams: "random", Goal: "time", Minutes: 10, Target: 15},
	}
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
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	m.players[token] = p
	return p, nil
}

func (m *match) start(now time.Time) error {
	players := m.orderedPlayers()
	if len(players) < 2 {
		return errors.New("At least two players are needed to start.")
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
		if m.config.Mode == "ffa" {
			p.Team = 0
		}
		p.Active, p.Alive = true, false
		p.Bounty, p.Kills, p.Deaths, p.HP, p.Ammo = 1, 0, 0, 0, 0
		p.DeployAt, p.Spawned, p.ReloadAt = 0, 0, 0
		p.input = controls{}
	}
	for _, zone := range m.arena.Zones {
		if len(players) <= zone.Max {
			m.zone = zone.bounds
			break
		}
	}
	m.stage, m.winner = "play", ""
	m.feed, m.shots = nil, nil
	m.ends = time.Time{}
	if m.config.Goal == "time" {
		m.ends = now.Add(time.Duration(m.config.Minutes) * time.Minute)
	}
	return nil
}

func valid(s settings) bool {
	return (s.Mode == "ffa" || s.Mode == "teams") && (s.Teams == "random" || s.Teams == "manual") &&
		(s.Goal == "time" || s.Goal == "bounty") && s.Minutes >= 3 && s.Minutes <= 15 && s.Target >= 5 && s.Target <= 30
}

func (m *match) command(p *player, a action, now time.Time) error {
	switch a.Type {
	case "":
		return nil
	case "deploy":
		if m.stage != "play" || !p.Active || p.Alive || now.UnixMilli() < p.DeployAt {
			return errors.New("You cannot deploy yet.")
		}
		spec, ok := weapons[a.Weapon]
		if !ok {
			return errors.New("Choose a weapon first.")
		}
		if !m.deploy(p, spec, a.Weapon, now) {
			return errors.New("All spawn points are occupied. Try again in a moment.")
		}
	case "reload":
		m.reload(p, now)
	case "settings", "team", "start", "lobby":
		if !p.Host {
			return errors.New("Only the host can do that.")
		}
		switch a.Type {
		case "settings":
			if m.stage != "lobby" || !valid(a.Settings) {
				return errors.New("Those match settings are unavailable.")
			}
			m.config = a.Settings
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

func (m *match) deploy(p *player, spec weapon, name string, now time.Time) bool {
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
	if best < 0 {
		return false
	}
	p.X, p.Z = m.arena.Spawns[best][0], m.arena.Spawns[best][1]
	p.Yaw = math.Atan2(-p.X, p.Z)
	p.input = controls{Yaw: p.Yaw}
	p.Weapon, p.HP, p.Ammo, p.Alive = name, 100, spec.capacity, true
	p.Spawned, p.ReloadAt = now.UnixMilli(), 0
	p.nextShot = now.Add(spawnSilence)
	p.Life++
	return true
}

func (m *match) reload(p *player, now time.Time) {
	if !p.Alive || m.stage != "play" {
		return
	}
	spec := weapons[p.Weapon]
	if p.Ammo < spec.capacity && p.ReloadAt == 0 {
		p.ReloadAt = now.Add(spec.reload).UnixMilli()
	}
}

func (m *match) tick(now time.Time) {
	m.Lock()
	defer m.Unlock()
	for token, p := range m.players {
		if now.Sub(p.lastSeen) > 25*time.Second {
			delete(m.players, token)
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
	if active < 2 || m.config.Mode == "teams" && (teams[1] == 0 || teams[2] == 0) {
		m.stage, m.winner = "end", "Round ended · players left"
		return
	}
	for len(m.shots) > 0 && now.UnixMilli()-m.shots[0].At > 380 {
		m.shots = m.shots[1:]
	}
	if !m.ends.IsZero() && !now.Before(m.ends) {
		m.finish()
		return
	}
	for _, p := range m.players {
		if !p.Alive || !p.Active {
			continue
		}
		if p.ReloadAt > 0 && now.UnixMilli() >= p.ReloadAt {
			p.Ammo, p.ReloadAt = weapons[p.Weapon].capacity, 0
		}
		if now.Sub(p.lastSeen) > 220*time.Millisecond {
			continue
		}
		input := p.input
		p.Yaw = input.Yaw
		length := max(1, math.Hypot(input.Forward, input.Strafe))
		forward, strafe := input.Forward/length, input.Strafe/length
		sin, cos := math.Sincos(p.Yaw)
		step := moveSpeed / 60
		dx, dz := (sin*forward+cos*strafe)*step, (-cos*forward+sin*strafe)*step
		if m.arena.clear(p.X+dx, p.Z, m.zone) {
			p.X += dx
		}
		if m.arena.clear(p.X, p.Z+dz, m.zone) {
			p.Z += dz
		}
		if input.Fire && p.ReloadAt == 0 && !now.Before(p.nextShot) {
			if p.Ammo == 0 {
				m.reload(p, now)
			} else {
				m.fire(p, now)
			}
		}
		if m.stage != "play" {
			break
		}
	}
}

func (m *match) fire(p *player, now time.Time) {
	spec := weapons[p.Weapon]
	p.Ammo--
	p.nextShot = now.Add(spec.cooldown)
	origin := point{p.X, eyeHeight, p.Z}
	first := point{}
	hit := false
	for i := 0; i < spec.pellets; i++ {
		yaw := p.Yaw + (rand.Float64()-.5)*spec.spread
		pitch := p.input.Pitch + (rand.Float64()-.5)*spec.spread
		dir := aim(yaw, pitch)
		reach := m.arena.ray(origin, dir, spec.reach)
		var victim *player
		for _, other := range m.players {
			if p == other || !other.Alive || !other.Active {
				continue
			}
			d := rayBox(origin, dir, point{other.X - .34, 0, other.Z - .34}, point{other.X + .34, 1.78, other.Z + .34}, reach)
			if d < reach {
				victim, reach = other, d
			}
		}
		if i == 0 {
			first = point{origin.x + dir.x*reach, origin.y + dir.y*reach, origin.z + dir.z*reach}
		}
		if victim == nil || p.Team != 0 && p.Team == victim.Team || now.UnixMilli() < victim.Spawned+spawnShield.Milliseconds() {
			continue
		}
		hit = true
		victim.HP = max(0, victim.HP-spec.damage)
		if victim.HP == 0 {
			m.eliminate(p, victim, now)
			if m.stage != "play" {
				break
			}
		}
	}
	m.nextShot++
	m.shots = append(m.shots, shot{m.nextShot, p.ID, [3]float64{origin.x, origin.y, origin.z}, [3]float64{first.x, first.y, first.z}, now.UnixMilli(), hit})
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

func (m *match) eliminate(killer, killed *player, now time.Time) {
	amount := killed.Bounty
	killer.Bounty += amount
	killed.Bounty, killed.HP = 1, 0
	killer.Kills++
	killed.Deaths++
	killed.Alive = false
	killed.DeployAt = now.Add(respawnDelay).UnixMilli()
	m.feed = append(m.feed, elimination{killer.Name, killed.Name, amount})
	if len(m.feed) > 6 {
		m.feed = m.feed[1:]
	}
	if m.config.Goal != "bounty" {
		return
	}
	score := killer.Bounty
	if killer.Team > 0 {
		score = m.scores()[killer.Team-1]
	}
	if score >= m.config.Target {
		m.finish()
	}
}

func (m *match) finish() {
	m.stage = "end"
	if m.config.Mode == "teams" {
		scores := m.scores()
		switch {
		case scores[0] > scores[1]:
			m.winner = "Amber wins"
		case scores[1] > scores[0]:
			m.winner = "Teal wins"
		default:
			m.winner = "Draw"
		}
		return
	}
	best, n := 0, 0
	for _, p := range m.players {
		if !p.Active {
			continue
		}
		switch {
		case p.Bounty > best:
			best, n, m.winner = p.Bounty, 1, p.Name
		case p.Bounty == best:
			n++
		}
	}
	if n == 1 {
		m.winner = fmt.Sprintf("%s wins", m.winner)
	} else {
		m.winner = "Draw"
	}
}

func (m *match) snapshot(now time.Time) snapshot {
	return snapshot{m.stage, m.config, m.zone, m.orderedPlayers(), now.UnixMilli(), m.ends.UnixMilli(), m.winner, m.scores(), m.shots, m.feed}
}

package main

import (
	"slices"
	"time"
)

const (
	knifeWeapon      = "knife"
	knifeMeleeDamage = 60
	knifeThrowDamage = 30
	knifeMeleeReach  = 2.2
	knifeThrowReach  = 24.0
	knifeThrowSpeed  = 24.0
	knifeSwingDelay  = 450 * time.Millisecond
	knifeThrowDelay  = time.Second
)

type flyingKnife struct {
	ID        int        `json:"id"`
	Position  [3]float64 `json:"position"`
	Direction [3]float64 `json:"direction"`

	owner               *player
	location, direction point
	remaining           float64
	advancedAt          time.Time
}

func validWeapon(name string) bool {
	_, ok := weapons[name]
	return ok || name == knifeWeapon
}

func (p *player) equip(name string, now time.Time) {
	if name == p.Weapon || !validWeapon(name) {
		return
	}
	if p.stowed == nil {
		p.stowed = make(map[string]magazine, len(weapons))
	}
	if _, ok := weapons[p.Weapon]; ok {
		p.stowed[p.Weapon] = magazine{ammo: p.Ammo, reloadAt: p.ReloadAt}
	}
	p.Weapon = name
	p.input.Throw = false
	spec := weapons[name]
	loaded, found := p.stowed[name]
	if !found || loaded.reloadAt > 0 && now.UnixMilli() >= loaded.reloadAt {
		loaded = magazine{ammo: spec.capacity}
	}
	p.Ammo, p.ReloadAt = loaded.ammo, loaded.reloadAt
	p.Spread = spec.spread
	if name == "pulse" {
		p.Spread += p.pulseBloom(now)
	}
}

func (m *match) useKnife(p *player, now time.Time, throw bool) {
	origin := p.eyes(now.UnixMilli())
	dir := aim(p.Yaw, p.input.Pitch)
	p.regenAt = now.Add(regenDelay)
	if throw {
		p.nextShot = now.Add(knifeThrowDelay)
		m.nextKnife++
		m.knives = append(m.knives, flyingKnife{
			ID: m.nextKnife, Position: origin.array(), Direction: dir.array(),
			owner: p, location: origin, direction: dir, remaining: knifeThrowReach, advancedAt: now,
		})
		m.recordAttack(p, origin, origin, now, false, knifeWeapon, "throw")
		return
	}
	p.nextShot = now.Add(knifeSwingDelay)
	end, victim, _ := sphereTrace(origin, dir, knifeMeleeReach, m.walls, m.targets(p, now.UnixMilli()))
	hit := canDamage(p, victim, now)
	if hit {
		m.damage(p, victim, knifeMeleeDamage, now)
	}
	m.recordAttack(p, origin, end, now, hit, knifeWeapon, "swing")
}

func (m *match) advanceKnives(now time.Time) {
	remaining := m.knives[:0]
	for _, knife := range m.knives {
		travel := min(knife.remaining, max(0, now.Sub(knife.advancedAt).Seconds())*knifeThrowSpeed)
		next := knife.location.along(knife.direction, travel)
		end, victim, _ := sphereTrace(knife.location, knife.direction, travel, m.walls, m.targets(knife.owner, now.UnixMilli()))
		if victim != nil || end != next {
			hit := canDamage(knife.owner, victim, now)
			if hit {
				m.damage(knife.owner, victim, knifeThrowDamage, now)
			}
			m.recordAttack(knife.owner, end, end, now, hit, knifeWeapon, "impact")
			if m.stage != "play" {
				return
			}
			continue
		}
		if travel == knife.remaining {
			continue
		}
		knife.remaining -= travel
		knife.advancedAt = now
		knife.location, knife.Position = end, end.array()
		remaining = append(remaining, knife)
	}
	m.knives = remaining
}

func (m *match) disconnect(token string) {
	p := m.players[token]
	delete(m.players, token)
	m.knives = slices.DeleteFunc(m.knives, func(knife flyingKnife) bool { return knife.owner == p })
	if m.stage == "play" && p != nil && p.Active {
		if m.config.Mode == "extraction" {
			if p.Alive {
				m.dropRaidGear(p)
			}
			m.checkRaid()
		} else if m.usesBounty() {
			m.trackComebacks(nil)
		}
	}
}

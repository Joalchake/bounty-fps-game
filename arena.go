package main

import (
	"encoding/json"
	"fmt"
	"math"
)

type bounds struct {
	X float64 `json:"x"`
	Z float64 `json:"z"`
}

type zone struct {
	bounds
	Max int `json:"max"`
}

type obstacle struct {
	X, Z, W, D, H, Y float64
	Solid            bool
	Kind             string
}

type extractionZone struct {
	bounds
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Radius float64 `json:"radius"`
}

type arena struct {
	ID          string `json:"-"`
	Name        string
	Bounds      bounds
	Zones       []zone
	Boxes       []obstacle
	Spawns      [][2]float64
	Extraction  bool
	Chests      []bounds
	Extractions []extractionZone
}

func loadArenas() ([]arena, error) {
	data, err := content.ReadFile("web/maps.json")
	if err != nil {
		return nil, err
	}
	var files []struct{ ID, File string }
	if err := json.Unmarshal(data, &files); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no arenas configured")
	}
	arenas := make([]arena, 0, len(files))
	for _, entry := range files {
		data, err := content.ReadFile("web/" + entry.File)
		if err != nil {
			return nil, err
		}
		var world arena
		if err := json.Unmarshal(data, &world); err != nil {
			return nil, fmt.Errorf("load %s: %w", entry.File, err)
		}
		world.ID = entry.ID
		arenas = append(arenas, world)
	}
	return arenas, nil
}

func (a arena) clear(x, z float64, limits bounds) bool {
	const radius = .31
	if math.Abs(x) > limits.X-radius || math.Abs(z) > limits.Z-radius {
		return false
	}
	for _, b := range a.Boxes {
		if b.Solid && math.Abs(x-b.X) < b.W/2+radius && math.Abs(z-b.Z) < b.D/2+radius {
			return false
		}
	}
	return true
}

type point struct{ x, y, z float64 }

func (p point) along(dir point, distance float64) point {
	return point{p.x + dir.x*distance, p.y + dir.y*distance, p.z + dir.z*distance}
}

func (p point) array() [3]float64 { return [3]float64{p.x, p.y, p.z} }

func aim(yaw, pitch float64) point {
	return point{math.Sin(yaw) * math.Cos(pitch), math.Sin(pitch), -math.Cos(yaw) * math.Cos(pitch)}
}

type bulletCollider struct {
	low, high point
	player    *player
	head      bool
}

func (a arena) bulletColliders() []bulletCollider {
	colliders := make([]bulletCollider, 0, len(a.Boxes))
	for _, b := range a.Boxes {
		if !b.Solid && b.Kind != "roof" && b.Kind != "shed" && b.Kind != "cargo" {
			continue
		}
		colliders = append(colliders, bulletCollider{
			low:  point{b.X - b.W/2, b.Y, b.Z - b.D/2},
			high: point{b.X + b.W/2, b.Y + b.H, b.Z + b.D/2},
		})
	}
	return colliders
}

func sphereTrace(origin, dir point, reach float64, walls, targets []bulletCollider) (point, *player, bool) {
	const radius = .035
	const contact = radius + .002
	end := origin.along(dir, reach)
	low := point{min(origin.x, end.x) - contact, min(origin.y, end.y) - contact, min(origin.z, end.z) - contact}
	high := point{max(origin.x, end.x) + contact, max(origin.y, end.y) + contact, max(origin.z, end.z) + contact}
	var nearby []bulletCollider
	for _, colliders := range [2][]bulletCollider{walls, targets} {
		for _, box := range colliders {
			if box.player != nil && !box.player.Alive {
				continue
			}
			if box.low.x > high.x || box.high.x < low.x || box.low.y > high.y || box.high.y < low.y || box.low.z > high.z || box.high.z < low.z {
				continue
			}
			nearby = append(nearby, box)
		}
	}
	for travel := 0.0; travel <= reach; {
		probe := origin.along(dir, travel)
		nearest := math.Inf(1)
		if low.y <= 0 {
			ground := max(0, probe.y)
			nearest = ground * ground
		}
		var hit *player
		head := false
		for _, box := range nearby {
			dx := probe.x - max(box.low.x, min(probe.x, box.high.x))
			dy := probe.y - max(box.low.y, min(probe.y, box.high.y))
			dz := probe.z - max(box.low.z, min(probe.z, box.high.z))
			distance := dx*dx + dy*dy + dz*dz
			if distance < nearest {
				nearest, hit, head = distance, box.player, box.head
			}
		}
		if nearest <= contact*contact {
			return probe, hit, head
		}
		// The nearest surface bounds how far the bullet sphere can safely advance.
		travel += math.Sqrt(nearest) - radius
	}
	return end, nil, false
}

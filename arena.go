package main

import "math"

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

type arena struct {
	Name   string
	Bounds bounds
	Zones  []zone
	Boxes  []obstacle
	Spawns [][2]float64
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

func aim(yaw, pitch float64) point {
	return point{math.Sin(yaw) * math.Cos(pitch), math.Sin(pitch), -math.Cos(yaw) * math.Cos(pitch)}
}

func rayBox(origin, direction, low, high point, limit float64) float64 {
	entry, exit := 0.0, limit
	origins := [3]float64{origin.x, origin.y, origin.z}
	directions := [3]float64{direction.x, direction.y, direction.z}
	lower := [3]float64{low.x, low.y, low.z}
	upper := [3]float64{high.x, high.y, high.z}
	for i, d := range directions {
		o := origins[i]
		if math.Abs(d) < 1e-7 {
			if o < lower[i] || o > upper[i] {
				return math.Inf(1)
			}
			continue
		}
		t1, t2 := (lower[i]-o)/d, (upper[i]-o)/d
		entry = max(entry, min(t1, t2))
		exit = min(exit, max(t1, t2))
		if entry > exit {
			return math.Inf(1)
		}
	}
	return entry
}

func (a arena) ray(origin, dir point, reach float64) float64 {
	if dir.y < 0 {
		reach = min(reach, -origin.y/dir.y)
	}
	for _, b := range a.Boxes {
		if !b.Solid && b.Kind != "roof" && b.Kind != "shed" && b.Kind != "cargo" {
			continue
		}
		d := rayBox(origin, dir, point{b.X - b.W/2, b.Y, b.Z - b.D/2}, point{b.X + b.W/2, b.Y + b.H, b.Z + b.D/2}, reach)
		reach = min(reach, d)
	}
	return reach
}

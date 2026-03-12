package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// inputEventSize is the size of Linux's struct input_event on 64-bit systems:
// timeval (8+8) + type (2) + code (2) + value (4) = 24 bytes.
const inputEventSize = 24

// Linux evdev event type and code constants.
const (
	evSyn     = 0
	evKey     = 1
	evRel     = 2
	relX      = 0
	relY      = 1
	synReport = 0
)

// Fake-detection tuning constants.
const (
	evdevWindowMs   int64   = 30_000 // 30-second sliding window
	minKeyEvCount           = 10
	minMouseEvCount         = 10
	fakeThreshold   float64 = 0.75
)

type keyEv struct {
	timeMs int64
	code   uint16
}

type mouseEv struct {
	timeMs int64
	dx     int32
	dy     int32
}

// inputBuffer is a thread-safe sliding window of recent input events.
type inputBuffer struct {
	mu          sync.Mutex
	keyEvents   []keyEv
	mouseEvents []mouseEv
}

func (b *inputBuffer) addKey(ev keyEv) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneKeysLocked(ev.timeMs)
	b.keyEvents = append(b.keyEvents, ev)
}

func (b *inputBuffer) addMouse(ev mouseEv) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneMouseLocked(ev.timeMs)
	b.mouseEvents = append(b.mouseEvents, ev)
}

func (b *inputBuffer) pruneKeysLocked(nowMs int64) {
	cutoff := nowMs - evdevWindowMs
	i := 0
	for i < len(b.keyEvents) && b.keyEvents[i].timeMs < cutoff {
		i++
	}
	if i > 0 {
		b.keyEvents = b.keyEvents[i:]
	}
}

func (b *inputBuffer) pruneMouseLocked(nowMs int64) {
	cutoff := nowMs - evdevWindowMs
	i := 0
	for i < len(b.mouseEvents) && b.mouseEvents[i].timeMs < cutoff {
		i++
	}
	if i > 0 {
		b.mouseEvents = b.mouseEvents[i:]
	}
}

// snapshot returns a copy of the current event buffers (safe to use without lock).
func (b *inputBuffer) snapshot() ([]keyEv, []mouseEv) {
	b.mu.Lock()
	defer b.mu.Unlock()
	keys := make([]keyEv, len(b.keyEvents))
	copy(keys, b.keyEvents)
	mice := make([]mouseEv, len(b.mouseEvents))
	copy(mice, b.mouseEvents)
	return keys, mice
}

// readDevice reads raw input_event structs from a single /dev/input/eventN file.
// Runs in its own goroutine; exits silently on read error (e.g. device removed).
func readDevice(path string, buf *inputBuffer) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return // permission denied or device gone — skip silently
	}
	defer f.Close()

	raw := make([]byte, inputEventSize)
	var pendingDX, pendingDY int32
	var lastMouseMs int64

	for {
		if _, err := io.ReadFull(f, raw); err != nil {
			return // EOF or device removed
		}

		// Parse: bytes 16-17 = type, 18-19 = code, 20-23 = value
		evType := binary.LittleEndian.Uint16(raw[16:18])
		evCode := binary.LittleEndian.Uint16(raw[18:20])
		evValue := int32(binary.LittleEndian.Uint32(raw[20:24]))
		nowMs := time.Now().UnixMilli()

		switch evType {
		case evSyn:
			// SYN_REPORT marks end of an event frame. Flush accumulated mouse delta.
			if evCode == synReport && (pendingDX != 0 || pendingDY != 0) {
				if nowMs-lastMouseMs >= 100 { // throttle to 10 samples/sec max
					buf.addMouse(mouseEv{timeMs: nowMs, dx: pendingDX, dy: pendingDY})
					lastMouseMs = nowMs
				}
				pendingDX, pendingDY = 0, 0
			}
		case evKey:
			if evValue == 1 || evValue == 2 { // key-down and key-repeat (not key-up=0)
				buf.addKey(keyEv{timeMs: nowMs, code: evCode})
			}
		case evRel:
			if evCode == relX {
				pendingDX += evValue
			}
			if evCode == relY {
				pendingDY += evValue
			}
		}
	}
}

// startEvdevMonitor opens all readable /dev/input/event* devices, starts a
// goroutine per device, and runs a 1-second scoring loop that updates c.isFake.
// It also re-scans every 5 seconds to pick up devices created after startup
// (e.g. uinput virtual devices).
func (c *Coordinator) startEvdevMonitor() {
	buf := &inputBuffer{}
	seen := make(map[string]bool)

	startNew := func() int {
		devices, err := filepath.Glob("/dev/input/event*")
		if err != nil {
			return 0
		}
		n, denied := 0, 0
		for _, dev := range devices {
			if seen[dev] {
				continue
			}
			f, err := os.OpenFile(dev, os.O_RDONLY, 0)
			if err != nil {
				denied++
				continue
			}
			f.Close()
			seen[dev] = true
			n++
			go readDevice(dev, buf)
		}
		if denied > 0 {
			fmt.Printf("[EVDEV] %d device(s) skipped (permission denied) — check 'input' group membership\n", denied)
		}
		return n
	}

	started := startNew()
	if started == 0 {
		fmt.Println("[EVDEV] No readable input devices (add user to 'input' group); re-scanning every 5s")
	} else {
		fmt.Printf("[EVDEV] Monitoring %d input device(s) for fake-input patterns\n", started)
	}

	go func() {
		scoreTicker := time.NewTicker(1 * time.Second)
		scanTicker := time.NewTicker(5 * time.Second)
		defer scoreTicker.Stop()
		defer scanTicker.Stop()

		for {
			select {
			case <-scanTicker.C:
				if n := startNew(); n > 0 {
					fmt.Printf("[EVDEV] Picked up %d new input device(s)\n", n)
				}
			case <-scoreTicker.C:
				keys, mice := buf.snapshot()
				score := computeFakeScore(keys, mice)
				if debugMode {
					ks := computeKeyboardScore(keys)
					ms := computeMouseScore(mice)
					fmt.Printf("[EVDEV] keys=%d mice=%d kbd=%.2f mouse=%.2f score=%.2f\n",
						len(keys), len(mice), ks, ms, score)
				}

				c.mu.Lock()
				wasFake := c.isFake
				c.isFake = score > fakeThreshold
				if c.isFake != wasFake {
					if c.isFake {
						fmt.Printf("[EVDEV] ⚠️  Fake input detected (score=%.2f)\n", score)
					} else {
						fmt.Println("[EVDEV] ✅ Input pattern returned to normal")
					}
				}
				c.mu.Unlock()
			}
		}
	}()
}

// ---------- Scoring ----------

func computeFakeScore(keys []keyEv, mice []mouseEv) float64 {
	ks := computeKeyboardScore(keys)
	ms := computeMouseScore(mice)
	if ks > ms {
		return ks
	}
	return ms
}

// computeKeyboardScore returns a [0,1] suspicion score based on:
//   - Timing regularity (low CV = mechanical repetition)
//   - Keycode diversity (low entropy = same key held down)
func computeKeyboardScore(keys []keyEv) float64 {
	if len(keys) < minKeyEvCount {
		return 0
	}

	// A. Timing regularity — coefficient of variation of inter-key intervals.
	intervals := make([]float64, len(keys)-1)
	for i := 1; i < len(keys); i++ {
		intervals[i-1] = float64(keys[i].timeMs - keys[i-1].timeMs)
	}
	mean, sd := meanStddev(intervals)
	var regularityScore float64
	if mean > 0 {
		cv := sd / mean
		regularityScore = clamp01(1.0 - cv/0.4)
	}

	// B. Keycode diversity — normalized Shannon entropy.
	counts := make(map[uint16]int)
	for _, k := range keys {
		counts[k.code]++
	}
	total := float64(len(keys))
	entropy := 0.0
	for _, cnt := range counts {
		p := float64(cnt) / total
		if p > 0 {
			entropy -= p * math.Log2(p)
		}
	}
	var diversityScore float64
	unique := float64(len(counts))
	if unique <= 1 {
		diversityScore = 1.0 // only one key = maximally suspicious
	} else {
		diversityScore = clamp01(1.0 - entropy/math.Log2(unique))
	}

	return 0.6*regularityScore + 0.4*diversityScore
}

type vec2 struct{ x, y float64 }

// computeMouseScore returns a [0,1] suspicion score based on:
//   - Spatial confinement (stays in a tiny area)
//   - Velocity uniformity (speed too constant — not human-like)
//   - Repeating pattern (Roomba-style circular path)
func computeMouseScore(mice []mouseEv) float64 {
	if len(mice) < minMouseEvCount {
		return 0
	}

	// Build cumulative positions from relative deltas.
	positions := make([]vec2, len(mice))
	cx, cy := 0.0, 0.0
	for i, m := range mice {
		cx += float64(m.dx)
		cy += float64(m.dy)
		positions[i] = vec2{cx, cy}
	}

	// A. Spatial confinement — bounding box area of all positions.
	minX, maxX := positions[0].x, positions[0].x
	minY, maxY := positions[0].y, positions[0].y
	for _, p := range positions[1:] {
		if p.x < minX {
			minX = p.x
		}
		if p.x > maxX {
			maxX = p.x
		}
		if p.y < minY {
			minY = p.y
		}
		if p.y > maxY {
			maxY = p.y
		}
	}
	area := (maxX - minX) * (maxY - minY)
	confinementScore := clamp01(1.0 - area/2500.0) // 50×50 px threshold

	// B. Velocity uniformity — CV of per-sample speeds.
	speeds := make([]float64, 0, len(mice)-1)
	for i := 1; i < len(mice); i++ {
		dt := float64(mice[i].timeMs - mice[i-1].timeMs)
		if dt <= 0 {
			continue
		}
		ddx := float64(mice[i].dx)
		ddy := float64(mice[i].dy)
		speeds = append(speeds, math.Sqrt(ddx*ddx+ddy*ddy)/dt)
	}
	var velocityScore float64
	if len(speeds) >= 2 {
		mean, sd := meanStddev(speeds)
		if mean > 0 {
			velocityScore = clamp01(1.0 - (sd/mean)/0.5)
		}
	}

	// C. Repeating pattern — compare spatial centers of first vs second half.
	half := len(positions) / 2
	c1 := centerVec(positions[:half])
	c2 := centerVec(positions[half:])
	drift := math.Sqrt((c1.x-c2.x)*(c1.x-c2.x) + (c1.y-c2.y)*(c1.y-c2.y))
	repeatScore := clamp01(1.0 - drift/100.0) // 100px drift threshold

	return 0.4*confinementScore + 0.4*velocityScore + 0.2*repeatScore
}

// ---------- Math helpers ----------

func meanStddev(vals []float64) (float64, float64) {
	if len(vals) == 0 {
		return 0, 0
	}
	sum := 0.0
	for _, v := range vals {
		sum += v
	}
	mean := sum / float64(len(vals))
	variance := 0.0
	for _, v := range vals {
		d := v - mean
		variance += d * d
	}
	return mean, math.Sqrt(variance / float64(len(vals)))
}

func centerVec(ps []vec2) vec2 {
	if len(ps) == 0 {
		return vec2{}
	}
	sx, sy := 0.0, 0.0
	for _, p := range ps {
		sx += p.x
		sy += p.y
	}
	n := float64(len(ps))
	return vec2{sx / n, sy / n}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

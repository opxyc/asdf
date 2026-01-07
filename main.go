package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// --- Storage Layer ---

type IdleInterval struct {
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	Duration  string    `json:"duration"`
}

type IntervalStore interface {
	SaveInterval(interval IdleInterval) error
}

type LogStore struct {
	mu sync.Mutex
}

func (s *LogStore) SaveInterval(interval IdleInterval) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// In production, this would be: db.Exec("INSERT INTO idle_gaps...")
	file, _ := os.OpenFile("idle_intervals.json", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	defer file.Close()

	fmt.Printf("⏸️  Timer Paused for %s\n", interval.Duration)
	return json.NewEncoder(file).Encode(interval)
}

// --- Monitoring Engine ---

func main() {
	store := &LogStore{}

	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	obj := conn.Object("org.gnome.Mutter.IdleMonitor", "/org/gnome/Mutter/IdleMonitor/Core")

	const thresholdMS uint64 = 10000 // 10 seconds to trigger "Idle"
	var idleStartTime time.Time
	isCurrentlyIdle := false

	ticker := time.NewTicker(1 * time.Second) // Fast check for responsive pausing
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	fmt.Println("🚀 Tracker Active. Monitoring for idle intervals...")

	for {
		select {
		case <-ticker.C:
			var idleTimeMS uint64
			err := obj.Call("org.gnome.Mutter.IdleMonitor.GetIdletime", 0).Store(&idleTimeMS)
			if err != nil {
				continue
			}

			// Transition to IDLE
			if !isCurrentlyIdle && idleTimeMS >= thresholdMS {
				isCurrentlyIdle = true
				// The user actually went idle 'idleTimeMS' ago
				idleStartTime = time.Now().Add(-time.Duration(idleTimeMS) * time.Millisecond)
				fmt.Printf("[%s] ⏸️ Idle threshold reached. Timer Paused.\n", idleStartTime.Format("15:04:05"))
			}

			// Transition to ACTIVE
			if isCurrentlyIdle && idleTimeMS < thresholdMS {
				isCurrentlyIdle = false
				endTime := time.Now()
				duration := endTime.Sub(idleStartTime)

				interval := IdleInterval{
					StartedAt: idleStartTime,
					EndedAt:   endTime,
					Duration:  duration.Round(time.Second).String(),
				}

				store.SaveInterval(interval)
				fmt.Printf("[%s] ▶️ User returned. Gap recorded.\n", endTime.Format("15:04:05"))
			}

		case <-sigChan:
			fmt.Println("Shutting down...")
			return
		}
	}
}

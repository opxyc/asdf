package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// --- Domain Models ---

type ActivityType string

const (
	StateActive ActivityType = "active"
	StateIdle   ActivityType = "idle"
)

type IdleLog struct {
	Timestamp time.Time    `json:"timestamp"`
	State     ActivityType `json:"state"`
	IdleMS    uint64       `json:"idle_ms"`
}

// --- Storage Interface (Clean Pattern) ---

type LogStore interface {
	Save(entry IdleLog) error
}

type JSONFileStore struct {
	FilePath string
}

func (s *JSONFileStore) Save(entry IdleLog) error {
	f, err := os.OpenFile(s.FilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()

	return json.NewEncoder(f).Encode(entry)
}

// --- Idle Monitor Logic ---

func main() {
	// 1. Setup Storage (Swap this for a DB store later)
	store := &JSONFileStore{FilePath: "idle_logs.json"}

	// 2. Connect to Session Bus
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Fatalf("Failed to connect to Session Bus: %v", err)
	}
	defer conn.Close()

	// GNOME/Mutter Idle Monitor Path
	obj := conn.Object("org.gnome.Mutter.IdleMonitor", "/org/gnome/Mutter/IdleMonitor/Core")

	// 3. Configuration
	const idleThresholdMS uint64 = 10000 // 1 minute threshold
	var lastState ActivityType = StateActive

	fmt.Printf("Monitoring idle time (Threshold: %dms). Press Ctrl+C to stop.\n", idleThresholdMS)

	// 4. Polling Loop
	// (Note: While DBus signals exist, polling Mutter's GetIdletime is more robust
	// across different Ubuntu versions for a simple background service).
	ticker := time.NewTicker(5 * time.Second)
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	for {
		select {
		case <-ticker.C:
			var idleTimeMS uint64
			err := obj.Call("org.gnome.Mutter.IdleMonitor.GetIdletime", 0).Store(&idleTimeMS)
			if err != nil {
				log.Printf("Error querying idle time: %v", err)
				continue
			}

			// Determine State Change
			currentState := StateActive
			if idleTimeMS >= idleThresholdMS {
				currentState = StateIdle
			}

			// Only log on state transition
			if currentState != lastState {
				entry := IdleLog{
					Timestamp: time.Now(),
					State:     currentState,
					IdleMS:    idleTimeMS,
				}

				if err := store.Save(entry); err != nil {
					log.Printf("Failed to save log: %v", err)
				} else {
					fmt.Printf("[%s] User became %s (Idle: %dms)\n", entry.Timestamp.Format("15:04:05"), currentState, idleTimeMS)
				}
				lastState = currentState
			}

		case <-sigChan:
			fmt.Println("\nShutting down monitor...")
			return
		}
	}
}

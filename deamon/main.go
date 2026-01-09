package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

type WSRequest struct {
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload"`
}

type WSResponse struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func monitorScreenLock(conn *dbus.Conn, coord *Coordinator) {
	// Match rule for GNOME ScreenSaver
	rule := "type='signal',interface='org.gnome.ScreenSaver',member='ActiveChanged'"
	conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, rule)

	c := make(chan *dbus.Signal, 10)
	conn.Signal(c)

	fmt.Println("[SYS] 🛡️  Screen lock monitor active")

	for sig := range c {
		if sig.Name == "org.gnome.ScreenSaver.ActiveChanged" {
			// The first argument of ActiveChanged is a boolean (Locked = true)
			if locked, ok := sig.Body[0].(bool); ok {
				coord.HandleScreenLock(locked)
			}
		}
	}
}

func main() {
	coord, err := NewCoordinator("tracker.db")
	if err != nil {
		log.Fatal(err)
	}

	conn, _ := dbus.ConnectSessionBus()

	go monitorScreenLock(conn, coord)

	// DBus / Sensor Loop
	go func() {
		rule := "type='signal',interface='com.yourdomain.WindowTracker',member='WindowChanged'"
		coord.conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, rule)
		signals := make(chan *dbus.Signal, 10)
		coord.conn.Signal(signals)
		ticker := time.NewTicker(1 * time.Second)

		for {
			select {
			case sig := <-signals:
				if len(sig.Body) >= 2 {
					coord.mu.Lock()
					coord.activeApp = sig.Body[0].(string)
					coord.activeTitle = sig.Body[1].(string)
					coord.EvaluateState()
					coord.mu.Unlock()
				}
			case <-ticker.C:
				coord.mu.Lock()
				coord.EvaluateState()
				coord.mu.Unlock()
			}
		}
	}()

	// WebSocket Server
	http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, _ := upgrader.Upgrade(w, r, nil)
		defer conn.Close()
		for {
			var req WSRequest
			if err := conn.ReadJSON(&req); err != nil {
				break
			}
			switch req.Action {
			case "START":
				var ctx WorkContext
				json.Unmarshal(req.Payload, &ctx)
				coord.StartTracking(ctx)
				conn.WriteJSON(WSResponse{Type: "SUCCESS", Message: "Started"})
			case "STOP":
				coord.StopTracking()
				conn.WriteJSON(WSResponse{Type: "SUCCESS", Message: "Stopped"})
			case "STATUS":
				msg := "Idle"
				if coord.isTracking {
					msg = "Tracking: " + coord.currentSession.Label
				}
				conn.WriteJSON(WSResponse{Type: "STATUS", Message: msg})
			}
		}
	})

	fmt.Println("🚀 Daemon live on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}

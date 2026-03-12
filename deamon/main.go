package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
	_ "time/tzdata"

	"github.com/godbus/dbus/v5"
	"github.com/gorilla/websocket"
)

var serverPort int
var debugMode bool

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type WSRequest struct {
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload"`
}

type WSResponse struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func monitorScreenLock(conn *dbus.Conn, coord *Coordinator) {
	rule := "type='signal',interface='org.gnome.ScreenSaver',member='ActiveChanged'"
	conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, rule)

	c := make(chan *dbus.Signal, 10)
	conn.Signal(c)

	fmt.Println("[SYS] 🛡️ Screen lock monitor active")

	for sig := range c {
		if sig.Name == "org.gnome.ScreenSaver.ActiveChanged" && len(sig.Body) >= 1 {
			if locked, ok := sig.Body[0].(bool); ok {
				coord.HandleScreenLock(locked)
			}
		}
	}
}

func dataDir() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		base = filepath.Join(os.Getenv("HOME"), ".local", "share")
	}

	dir := filepath.Join(base, "asdf")
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Fatalf("cannot create data dir %s: %v", dir, err)
	}

	return dir
}

func main() {

	// ----------------------------
	// Global flags
	// ----------------------------

	port := flag.Int("port", 8080, "WebSocket server port")
	debug := flag.Bool("debug", false, "Enable debug mode")

	flag.Parse()

	if port == nil {
		serverPort = 8080
	}

	if debug != nil && *debug {
		debugMode = true
	}

	fmt.Println(*port, *debug, serverPort, debugMode)

	args := flag.Args()

	// ----------------------------
	// Handle subcommands
	// ----------------------------

	if len(args) > 0 {
		switch args[0] {

		case "report":
			RunReport(args[1:])
			return

		default:
			fmt.Println("Unknown command:", args[0])
			fmt.Println("Available commands: report")
			os.Exit(1)
		}
	}

	if debugMode {
		fmt.Println("[SYS] Debug mode enabled")
	}

	// ----------------------------
	// Coordinator
	// ----------------------------

	coord, err := NewCoordinator(filepath.Join(dataDir(), "tracker.db"))
	if err != nil {
		log.Fatal(err)
	}

	// Screen lock monitor
	go monitorScreenLock(coord.conn, coord)

	// ActivityChanged monitor
	go func() {

		rule := "type='signal',interface='com.opxyc.asdf',member='ActivityChanged'"
		coord.conn.BusObject().Call("org.freedesktop.DBus.AddMatch", 0, rule)

		signals := make(chan *dbus.Signal, 20)
		coord.conn.Signal(signals)

		fmt.Println("[SYS] 📡 Listening for ActivityChanged signals from GNOME extension")

		for sig := range signals {

			if sig.Name != "com.opxyc.asdf.ActivityChanged" || len(sig.Body) < 3 {
				continue
			}

			app, ok1 := sig.Body[0].(string)
			title, ok2 := sig.Body[1].(string)
			idleMs, ok3 := sig.Body[2].(uint32)

			if !ok1 || !ok2 || !ok3 {
				continue
			}

			coord.mu.Lock()
			coord.EvaluateState(app, title, idleMs)
			coord.mu.Unlock()
		}
	}()

	// Heartbeat
	go func() {

		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()

		for range ticker.C {

			coord.mu.Lock()

			if coord.isTracking && coord.currentSession != nil {
				coord.db.Model(coord.currentSession).
					Update("last_heartbeat", time.Now())
			}

			coord.mu.Unlock()
		}
	}()

	// Fake input detector
	coord.startEvdevMonitor()

	fmt.Printf("[SYS] 🚀 WebSocket server starting on port %d\n", serverPort)

	StartWSServer(coord, serverPort)
}

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

func StartWSServer(coord *Coordinator, port int) {
	http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			fmt.Printf("[WS] Upgrade error: %v\n", err)
			return
		}
		defer conn.Close()

		for {
			var req WSRequest
			if err := conn.ReadJSON(&req); err != nil {
				break
			}

			fmt.Printf("[WS] Received Action: %s\n", req.Action)

			switch req.Action {
			case "START":
				var ctx WorkContext
				if err := json.Unmarshal(req.Payload, &ctx); err != nil {
					conn.WriteJSON(WSResponse{Type: "ERROR", Message: "Invalid Payload"})
					continue
				}
				coord.StartTracking(ctx)
				conn.WriteJSON(WSResponse{Type: "SUCCESS", Message: "Started: " + ctx.Label})

			case "STOP":
				coord.StopTracking()
				conn.WriteJSON(WSResponse{Type: "SUCCESS", Message: "Tracking Stopped"})

			case "STATUS":
				msg := "Daemon Idle"
				if coord.isTracking {
					msg = fmt.Sprintf("Tracking: %s", coord.currentSession.Label)
				}
				conn.WriteJSON(WSResponse{Type: "STATUS", Message: msg})
			}
		}
	})

	fmt.Printf("🌐 WebSocket Server listening on :%d\n", serverPort)
	if err := http.ListenAndServe(fmt.Sprintf(":%d", serverPort), nil); err != nil {
		fmt.Printf("❌ Server failed: %v\n", err)
	}
}

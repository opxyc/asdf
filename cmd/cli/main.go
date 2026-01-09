package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"

	"github.com/gorilla/websocket"
	"github.com/urfave/cli/v2"
)

type WSRequest struct {
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload"`
}

type WSResponse struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func main() {
	app := &cli.App{
		Name:  "tracker-cli",
		Usage: "Remote client for the Hubstaff-Lite Daemon",
		Commands: []*cli.Command{
			{
				Name: "start",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "task", Required: true},
					&cli.StringFlag{Name: "project", Value: "GENERAL"},
				},
				Action: func(c *cli.Context) error {
					payload, _ := json.Marshal(map[string]string{
						"type": "TASK", "project_id": c.String("project"), "label": c.String("task"),
					})
					return send("START", payload)
				},
			},
			{
				Name:   "stop",
				Action: func(c *cli.Context) error { return send("STOP", nil) },
			},
			{
				Name:   "status",
				Action: func(c *cli.Context) error { return send("STATUS", nil) },
			},
		},
	}

	if err := app.Run(os.Args); err != nil {
		log.Fatal(err)
	}
}

func send(action string, payload []byte) error {
	conn, _, err := websocket.DefaultDialer.Dial("ws://localhost:8080/ws", nil)
	if err != nil {
		return fmt.Errorf("daemon connection failed: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteJSON(WSRequest{Action: action, Payload: payload}); err != nil {
		return err
	}

	var resp WSResponse
	if err := conn.ReadJSON(&resp); err != nil {
		return err
	}

	fmt.Printf("[%s] %s\n", resp.Type, resp.Message)
	return nil
}

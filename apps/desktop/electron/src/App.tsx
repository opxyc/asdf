import React, { useEffect, useRef, useState } from "react";

// --- Interfaces for Type Safety ---

interface WSRequest {
  action: "START" | "STOP" | "STATUS";
  payload?: {
    label?: string;
    type?: "GLOBAL" | "PROJECT" | "TASK";
    project_id?: string;
    task_id?: string;
  };
}

interface WSResponse {
  type: "STATUS" | "SUCCESS" | "ERROR";
  message: string;
}

const App: React.FC = () => {
  // --- State ---
  const [activeTask, setActiveTask] = useState<string | null>(null);
  const [elapsedTime, setElapsedTime] = useState<number>(0);
  const [isOnline, setIsOnline] = useState<boolean>(false);

  // --- Refs ---
  const socketRef = useRef<WebSocket | null>(null);
  const timerRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const reconnectRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  // --- WebSocket Logic ---

  const connect = () => {
    // Clear any existing reconnect timers
    if (reconnectRef.current) clearTimeout(reconnectRef.current);

    const ws = new WebSocket("ws://localhost:8080/ws");

    ws.onopen = () => {
      console.log("Connected to Daemon ✅");
      setIsOnline(true);
      socketRef.current = ws;

      // Request initial status immediately upon connection
      const statusReq: WSRequest = { action: "STATUS" };
      ws.send(JSON.stringify(statusReq));
    };

    ws.onmessage = (event: MessageEvent) => {
      try {
        const resp: WSResponse = JSON.parse(event.data);

        if (resp.type === "STATUS") {
          if (resp.message.startsWith("Tracking: ")) {
            const label = resp.message.replace("Tracking: ", "");
            setActiveTask(label);
          } else {
            setActiveTask(null);
            setElapsedTime(0);
          }
        }
      } catch (err) {
        console.error("Failed to parse WebSocket message:", err);
      }
    };

    ws.onclose = () => {
      console.log("Disconnected from Daemon ❌");
      setIsOnline(false);
      setActiveTask(null);
      socketRef.current = null;

      // Attempt to reconnect every 3 seconds
      reconnectRef.current = setTimeout(connect, 3000);
    };

    ws.onerror = (err) => {
      console.error("WebSocket Error:", err);
      ws.close(); // Force trigger onclose for reconnection
    };
  };

  useEffect(() => {
    connect();
    return () => {
      if (socketRef.current) socketRef.current.close();
      if (reconnectRef.current) clearTimeout(reconnectRef.current);
    };
  }, []);

  // --- Timer Logic ---

  useEffect(() => {
    // Clear old interval
    if (timerRef.current) clearInterval(timerRef.current);

    // Only run if the daemon is online AND we are tracking a task
    if (isOnline && activeTask) {
      timerRef.current = setInterval(() => {
        setElapsedTime((prev) => prev + 1);
      }, 1000);
    } else {
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setElapsedTime(0);
    }

    return () => {
      if (timerRef.current) clearInterval(timerRef.current);
    };
  }, [activeTask, isOnline]);

  // --- Actions ---

  const handleToggle = () => {
    if (!socketRef.current || !isOnline) return;

    if (activeTask) {
      const stopMsg: WSRequest = { action: "STOP" };
      socketRef.current.send(JSON.stringify(stopMsg));
    } else {
      const startMsg: WSRequest = {
        action: "START",
        payload: { label: "Main Task", type: "TASK" },
      };
      socketRef.current.send(JSON.stringify(startMsg));
    }
  };

  const formatTime = (seconds: number): string => {
    const hrs = Math.floor(seconds / 3600)
      .toString()
      .padStart(2, "0");
    const mins = Math.floor((seconds % 3600) / 60)
      .toString()
      .padStart(2, "0");
    const secs = (seconds % 60).toString().padStart(2, "0");
    return `${hrs}:${mins}:${secs}`;
  };

  // --- UI ---

  const containerStyle: React.CSSProperties = {
    height: "100vh",
    display: "flex",
    flexDirection: "column",
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: isOnline ? "#121212" : "#2d0a0a",
    color: "white",
    fontFamily: "Inter, system-ui, sans-serif",
    transition: "background-color 0.5s ease",
  };

  return (
    <div style={containerStyle}>
      {/* Status Indicator */}
      <div
        style={{ position: "absolute", top: 20, right: 20, fontSize: "12px" }}
      >
        <span style={{ color: isOnline ? "#4caf50" : "#f44336" }}>
          ● {isOnline ? "DAEMON ONLINE" : "DAEMON OFFLINE"}
        </span>
      </div>

      <h1 style={{ marginBottom: 10, fontSize: "2rem" }}>
        {activeTask ? activeTask : "Ready to Work"}
      </h1>

      <div
        style={{
          fontSize: "5rem",
          fontWeight: "bold",
          fontFamily: "monospace",
          margin: "20px 0",
        }}
      >
        {formatTime(elapsedTime)}
      </div>

      <button
        onClick={handleToggle}
        disabled={!isOnline}
        style={{
          padding: "12px 48px",
          fontSize: "1.2rem",
          fontWeight: "bold",
          cursor: isOnline ? "pointer" : "not-allowed",
          backgroundColor: !isOnline
            ? "#444"
            : activeTask
            ? "#ff9800"
            : "#4caf50",
          border: "none",
          borderRadius: "30px",
          color: "white",
          boxShadow: "0 4px 14px rgba(0,0,0,0.3)",
          transition: "transform 0.1s active",
        }}
      >
        {activeTask ? "STOP" : "START"}
      </button>

      {!isOnline && (
        <p style={{ marginTop: 20, color: "#f44336", fontSize: "0.9rem" }}>
          Searching for background daemon...
        </p>
      )}
    </div>
  );
};

export default App;

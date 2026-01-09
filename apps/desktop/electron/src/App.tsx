import React, { useEffect, useRef, useState } from "react";

interface WSResponse {
  type: "STATUS" | "ERROR";
  message: string;
}

const App: React.FC = () => {
  const [activeTask, setActiveTask] = useState<string | null>(null);
  const [elapsedTime, setElapsedTime] = useState<number>(0);
  const [isOnline, setIsOnline] = useState<boolean>(false);

  const socketRef = useRef<WebSocket | null>(null);
  const timerRef = useRef<ReturnType<typeof setInterval> | null>(null);

  // 1. Establish Connection & Handle Messages
  useEffect(() => {
    const connect = () => {
      const ws = new WebSocket("ws://localhost:8080/ws");

      ws.onopen = () => {
        setIsOnline(true);
        socketRef.current = ws;
      };

      ws.onmessage = (event) => {
        const data: WSResponse = JSON.parse(event.data);
        if (data.type === "STATUS") {
          if (data.message.startsWith("Tracking: ")) {
            const taskName = data.message.replace("Tracking: ", "");
            setActiveTask(taskName);
          } else {
            setActiveTask(null);
            setElapsedTime(0);
          }
        }
      };

      ws.onclose = () => {
        setIsOnline(false);
        setActiveTask(null);
        setTimeout(connect, 2000);
      };
    };

    connect();
  }, []);

  // 2. THE HEART: The Timer Effect
  useEffect(() => {
    // Clear any existing timer
    if (timerRef.current) clearInterval(timerRef.current);

    // If a task is active, start the heartbeat
    if (activeTask) {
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
  }, [activeTask]); // Runs every time activeTask changes from the WS

  const toggleTracking = () => {
    if (!socketRef.current) return;

    if (activeTask) {
      socketRef.current.send(JSON.stringify({ action: "STOP" }));
      setActiveTask(null);
    } else {
      socketRef.current.send(
        JSON.stringify({
          action: "START",
          payload: { label: "Main Task" },
        })
      );
      setActiveTask("Main Task");
    }
  };

  const formatTime = (seconds: number) => {
    return new Date(seconds * 1000).toISOString().substr(11, 8);
  };

  return (
    <div
      style={{
        height: "100vh",
        display: "flex",
        flexDirection: "column",
        alignItems: "center",
        justifyContent: "center",
        background: isOnline ? "#111" : "#300",
        color: "#fff",
        fontFamily: "monospace",
      }}
    >
      <div style={{ color: isOnline ? "#0f0" : "#f00", marginBottom: "20px" }}>
        {isOnline ? "● DAEMON CONNECTED" : "● DAEMON DISCONNECTED"}
      </div>

      <h1>{activeTask || "IDLE"}</h1>

      <div style={{ fontSize: "5rem", margin: "20px 0" }}>
        {formatTime(elapsedTime)}
      </div>

      <button
        onClick={toggleTracking}
        disabled={!isOnline}
        style={{
          padding: "10px 40px",
          fontSize: "1.5rem",
          cursor: "pointer",
          background: activeTask ? "#f44" : "#4f4",
          border: "none",
          borderRadius: "5px",
        }}
      >
        {activeTask ? "STOP" : "START"}
      </button>
    </div>
  );
};

export default App;

package main

import (
	"time"
)

// TimerType defines the scope of tracking
type TimerType string

const (
	TypeGlobal  TimerType = "GLOBAL"
	TypeProject TimerType = "PROJECT"
	TypeTask    TimerType = "TASK"
)

// Activity bucket status values
const (
	StatusActive     = "ACTIVE"
	StatusIdle       = "IDLE"
	StatusFakeActive = "FAKE_ACTIVE"
)

// WorkContext is used for communication between CLI/UI and Daemon
type WorkContext struct {
	Type      TimerType `json:"type"`
	ProjectID string    `json:"project_id"`
	TaskID    string    `json:"task_id"`
	Label     string    `json:"label"`
}

// Project represents a named project that sessions can be tracked against
type Project struct {
	ID    string `gorm:"primaryKey" json:"id"`
	Label string `json:"label"`
}

// Session represents a started "Start/Stop" period
type Session struct {
	ID            string           `gorm:"primaryKey" json:"id"`
	Type          TimerType        `json:"type"`
	ProjectID     string           `json:"project_id"`
	TaskID        string           `json:"task_id"`
	Label         string           `json:"label"`
	StartTime     time.Time        `json:"start_time"`
	EndTime       *time.Time       `gorm:"index" json:"end_time"`
	LastHeartbeat time.Time        `json:"last_heartbeat"`
	Buckets       []ActivityBucket `gorm:"foreignKey:SessionID" json:"buckets"`
}

// ActivityBucket represents a specific window/idle segment within a session
type ActivityBucket struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	SessionID string    `gorm:"index" json:"session_id"`
	App       string    `json:"app"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	Duration  float64   `json:"duration_seconds"`
}

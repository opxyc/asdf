package main

import (
	"fmt"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type Coordinator struct {
	db             *gorm.DB
	currentSession *Session
	currentBucket  *ActivityBucket
	isTracking     bool
	isFake         bool
	mu             sync.Mutex

	conn *dbus.Conn
}

func NewCoordinator(dbPath string) (*Coordinator, error) {
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		return nil, err
	}

	db.AutoMigrate(&Project{}, &Session{}, &ActivityBucket{})

	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}

	c := &Coordinator{
		db:   db,
		conn: conn,
	}

	c.ensureDefaultProject()
	c.recoverSession()
	return c, nil
}

const defaultProjectID = "default"

func (c *Coordinator) ensureDefaultProject() {
	var p Project
	if c.db.First(&p, "id = ?", defaultProjectID).Error != nil {
		c.db.Create(&Project{ID: defaultProjectID, Label: "Default project"})
	}
}

func (c *Coordinator) recoverSession() {
	var session Session
	result := c.db.Where("end_time IS NULL").First(&session)

	if result.Error == nil {
		if time.Since(session.LastHeartbeat) > 5*time.Minute {
			fmt.Printf("[RECOVERY] Closing stale session: %s\n", session.Label)
			c.db.Model(&session).Update("end_time", session.LastHeartbeat)
		} else {
			fmt.Printf("[RECOVERY] Resuming session: %s\n", session.Label)
			c.currentSession = &session
			c.isTracking = true
			return
		}
	}

	// No active session — auto-start against the default project.
	c.StartTracking(WorkContext{
		Type:      TypeProject,
		ProjectID: defaultProjectID,
		Label:     "Default project",
	})
}

func (c *Coordinator) StartTracking(ctx WorkContext) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.isTracking {
		c.stopLocked()
	}

	now := time.Now()
	newSession := &Session{
		ID:            fmt.Sprintf("sess_%d", now.Unix()),
		Type:          ctx.Type,
		ProjectID:     ctx.ProjectID,
		TaskID:        ctx.TaskID,
		Label:         ctx.Label,
		StartTime:     now,
		LastHeartbeat: now,
	}

	c.db.Create(newSession)
	c.currentSession = newSession
	c.isTracking = true
	fmt.Printf("\n[DAEMON] ▶️ TRACKING STARTED: %s\n", ctx.Label)
}

// EvaluateState is called on every ActivityChanged signal from the GNOME extension.
// It is always called with c.mu held by the caller.
func (c *Coordinator) EvaluateState(app, title string, idleMs uint32) {
	if !c.isTracking {
		return
	}

	now := time.Now()

	status := StatusActive
	if c.isFake {
		status = StatusFakeActive
	} else if idleMs >= 10000 {
		status = StatusIdle
	}

	cleanedTitle := getCleanTitle(title)
	titleChanged := !c.isTitleSimilar(cleanedTitle)

	if c.currentBucket == nil || c.currentBucket.App != app || titleChanged || c.currentBucket.Status != status {
		c.closeBucket(now)
		c.currentBucket = &ActivityBucket{
			SessionID: c.currentSession.ID,
			App:       app,
			Title:     cleanedTitle,
			Status:    status,
			Start:     now,
		}
		fmt.Printf("[LOG] %-12s | %-20s | %s\n", status, app, cleanedTitle)
	}
}

func (c *Coordinator) closeBucket(endTime time.Time) {
	if c.currentBucket == nil {
		return
	}
	duration := endTime.Sub(c.currentBucket.Start).Seconds()
	if duration >= 1.0 {
		c.currentBucket.End = endTime
		c.currentBucket.Duration = duration
		c.db.Create(c.currentBucket)
	}
	c.currentBucket = nil
}

func (c *Coordinator) StopTracking() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopLocked()
}

func (c *Coordinator) stopLocked() {
	if !c.isTracking {
		return
	}
	now := time.Now()
	c.closeBucket(now)
	c.db.Model(c.currentSession).Update("end_time", now)
	fmt.Printf("[DAEMON] 🛑 STOPPED: %s\n", c.currentSession.Label)
	c.currentSession = nil
	c.isTracking = false
}

func (c *Coordinator) HandleScreenLock(isLocked bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if isLocked && c.isTracking {
		fmt.Println("[SYS] 🔒 Screen locked — closing bucket.")
		c.closeBucket(time.Now())
	}
}

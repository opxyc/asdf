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
	mu             sync.Mutex

	conn        *dbus.Conn
	idleObj     dbus.BusObject
	activeApp   string
	activeTitle string
	lastTick    time.Time
}

func NewCoordinator(dbPath string) (*Coordinator, error) {
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		return nil, err
	}

	// Auto-create/update tables
	db.AutoMigrate(&Session{}, &ActivityBucket{})

	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}

	c := &Coordinator{
		db:      db,
		conn:    conn,
		idleObj: conn.Object("org.gnome.Mutter.IdleMonitor", "/org/gnome/Mutter/IdleMonitor/Core"),
	}

	c.recoverSession()
	return c, nil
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
			c.lastTick = time.Now()
		}
	}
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
		Type:          ctx.Type,      // Mapping directly
		ProjectID:     ctx.ProjectID, // Mapping directly
		TaskID:        ctx.TaskID,    // Mapping directly
		Label:         ctx.Label,     // Mapping directly
		StartTime:     now,
		LastHeartbeat: now,
	}

	c.db.Create(newSession)
	c.currentSession = newSession
	c.isTracking = true
	c.lastTick = now
	fmt.Printf("\n[DAEMON] ▶️ TRACKING STARTED: %s\n", ctx.Label)
}

func (c *Coordinator) EvaluateState() {
	if !c.isTracking {
		return
	}
	now := time.Now()
	c.db.Model(c.currentSession).Update("last_heartbeat", now)

	if now.Sub(c.lastTick) > 30*time.Second {
		c.closeBucket(c.lastTick)
	}
	c.lastTick = now

	var idleMS uint64
	c.idleObj.Call("org.gnome.Mutter.IdleMonitor.GetIdletime", 0).Store(&idleMS)

	status := "ACTIVE"
	if idleMS >= 10000 {
		status = "IDLE"
	}

	title := getCleanTitle(c.activeTitle)

	titleChanged := !c.isTitleSimilar(title)

	if c.currentBucket == nil || c.currentBucket.App != c.activeApp || titleChanged || c.currentBucket.Status != status {
		c.closeBucket(now)

		c.closeBucket(now)
		c.currentBucket = &ActivityBucket{
			SessionID: c.currentSession.ID,
			App:       c.activeApp,
			Title:     title,
			Status:    status,
			Start:     now,
		}
		fmt.Printf("[LOG] %-8s | %-15s | %s\n", status, c.activeApp, title)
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

// HandleScreenLock is called when the DBus listener detects a lock/unlock event
func (c *Coordinator) HandleScreenLock(isLocked bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if isLocked && c.isTracking {
		fmt.Println("[SYS] 🔒 Screen Locked detected. Closing bucket...")
		c.closeBucket(time.Now())
	}
}

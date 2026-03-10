package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const reportUsage = `Usage: asdfd report <dd-mm-yyyy> -o <output.csv>

Generates a CSV report of all activity for the given day.

Arguments:
  <dd-mm-yyyy>   Date to report on (local time)
  -o <path>      Output file path (directories are created if needed)

Example:
  asdfd report 10-03-2026 -o ~/reports/2026-03-10.csv
`

func RunReport(args []string) {
	if len(args) < 3 {
		fmt.Print(reportUsage)
		os.Exit(1)
	}

	dateStr := args[0]
	if args[1] != "-o" || args[2] == "" {
		fmt.Print(reportUsage)
		os.Exit(1)
	}
	outPath := args[2]

	day, err := time.ParseInLocation("02-01-2006", dateStr, time.Local)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: invalid date %q — expected dd-mm-yyyy\n", dateStr)
		os.Exit(1)
	}
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local)
	dayEnd := dayStart.Add(24 * time.Hour)

	// Open DB read-only (no DBus, no coordinator).
	dbPath := filepath.Join(dataDir(), "tracker.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: cannot open database at %s: %v\n", dbPath, err)
		os.Exit(1)
	}

	// Load all sessions that overlap with the target day.
	var sessions []Session
	db.Where(
		"start_time < ? AND (end_time IS NULL OR end_time > ?)",
		dayEnd, dayStart,
	).Find(&sessions)

	if len(sessions) == 0 {
		fmt.Fprintf(os.Stderr, "no sessions found for %s\n", dateStr)
		os.Exit(0)
	}

	// Collect session IDs.
	ids := make([]string, len(sessions))
	sessionByID := make(map[string]Session, len(sessions))
	for i, s := range sessions {
		ids[i] = s.ID
		sessionByID[s.ID] = s
	}

	// Load buckets for those sessions that start within the day.
	var buckets []ActivityBucket
	db.Where("session_id IN ? AND start >= ? AND start < ?", ids, dayStart, dayEnd).
		Order("start asc").
		Find(&buckets)

	if len(buckets) == 0 {
		fmt.Fprintf(os.Stderr, "no activity buckets found for %s\n", dateStr)
		os.Exit(0)
	}

	// Create output file (and any parent dirs).
	expanded := expandHome(outPath)
	if err := os.MkdirAll(filepath.Dir(expanded), 0755); err != nil {
		fmt.Fprintf(os.Stderr, "error: cannot create output directory: %v\n", err)
		os.Exit(1)
	}
	f, err := os.Create(expanded)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: cannot create output file: %v\n", err)
		os.Exit(1)
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	// Header.
	w.Write([]string{
		"session_id", "session_label", "project_id", "task_id",
		"app", "title", "status",
		"start", "end", "duration_seconds",
	})

	const ts = "2006-01-02 15:04:05"
	for _, b := range buckets {
		sess := sessionByID[b.SessionID]
		w.Write([]string{
			b.SessionID,
			sess.Label,
			sess.ProjectID,
			sess.TaskID,
			b.App,
			b.Title,
			b.Status,
			b.Start.Local().Format(ts),
			b.End.Local().Format(ts),
			fmt.Sprintf("%.0f", b.Duration),
		})
	}

	if err := w.Error(); err != nil {
		fmt.Fprintf(os.Stderr, "error writing CSV: %v\n", err)
		os.Exit(1)
	}

	// Print a quick summary to stdout.
	type appStat struct {
		active float64
		idle   float64
		fake   float64
	}
	stats := make(map[string]*appStat)
	for _, b := range buckets {
		if stats[b.App] == nil {
			stats[b.App] = &appStat{}
		}
		switch b.Status {
		case StatusActive:
			stats[b.App].active += b.Duration
		case StatusIdle:
			stats[b.App].idle += b.Duration
		case StatusFakeActive:
			stats[b.App].fake += b.Duration
		}
	}

	fmt.Printf("Report for %s → %s\n\n", dateStr, expanded)
	fmt.Printf("%-30s  %8s  %8s  %8s\n", "App", "Active", "Idle", "Fake")
	fmt.Printf("%s\n", "--------------------------------------------------------------------------------")
	for app, s := range stats {
		fmt.Printf("%-30s  %8s  %8s  %8s\n",
			truncate(app, 30),
			fmtDur(s.active),
			fmtDur(s.idle),
			fmtDur(s.fake),
		)
	}
	fmt.Printf("\n%d buckets written.\n", len(buckets))
}

func fmtDur(secs float64) string {
	if secs == 0 {
		return "-"
	}
	m := int(secs) / 60
	s := int(secs) % 60
	if m >= 60 {
		return fmt.Sprintf("%dh%02dm", m/60, m%60)
	}
	return fmt.Sprintf("%dm%02ds", m, s)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func expandHome(path string) string {
	if len(path) >= 2 && path[:2] == "~/" {
		return filepath.Join(os.Getenv("HOME"), path[2:])
	}
	return path
}

package main

import (
	"regexp"
	"strings"

	"github.com/lithammer/fuzzysearch/fuzzy"
)

// Global regex to avoid recompiling every second
var reNonStandard = regexp.MustCompile(`[^a-zA-Z0-9\s\.\-\_\(\)\[\]]`)

func getCleanTitle(title string) string {
	t := reNonStandard.ReplaceAllString(title, "")
	t = strings.Join(strings.Fields(t), " ")
	return strings.TrimSpace(t)
}

func (c *Coordinator) isTitleSimilar(newTitle string) bool {
	if c.currentBucket == nil {
		return false
	}

	// 1. Exact match (fast path)
	if c.currentBucket.Title == newTitle {
		return true
	}

	// 2. Sanitize: Window titles often add "*" for unsaved or " (2)" for notifications.
	// We can strip these for a cleaner comparison.
	cleanCurrent := strings.TrimSuffix(c.currentBucket.Title, "●")
	cleanNew := strings.TrimSuffix(newTitle, "●")

	if cleanCurrent == cleanNew {
		return true
	}

	// 3. Fuzzy Match
	// Match returns true if 'cleanNew' is a fuzzy version of 'cleanCurrent'
	return fuzzy.MatchNormalizedFold(cleanCurrent, cleanNew)
}

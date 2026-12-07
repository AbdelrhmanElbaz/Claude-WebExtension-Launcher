package utils

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Conversation is one of an account's recent chats.
type Conversation struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt int64  `json:"updatedAt"` // Unix milliseconds
}

// Recent is an instance's latest conversations (newest first), as written by the
// launcher's wrapper.js when the Launcher Usage Bridge reports them.
type Recent struct {
	UpdatedAt     int64          `json:"updatedAt"`
	Conversations []Conversation `json:"conversations"`
}

// ReadRecent returns the last snapshot of an instance's recent conversations; ok is
// false if there isn't a readable one.
func ReadRecent(instance string) (r Recent, ok bool) {
	data, err := os.ReadFile(filepath.Join(logDir(), "recent", instance+".json"))
	if err != nil || json.Unmarshal(data, &r) != nil {
		return Recent{}, false
	}
	return r, true
}

// DeleteRecent forgets an instance's recent conversations.
func DeleteRecent(instance string) {
	os.Remove(filepath.Join(logDir(), "recent", instance+".json"))
}

// RequestRefresh asks a running instance to read its usage and recent conversations
// again now: its wrapper.js watches refresh\<instance>.req and has the Usage Bridge
// run. Nothing happens if the instance isn't running (the file is cleared at its start).
func RequestRefresh(instance string) error {
	dir := filepath.Join(logDir(), "refresh")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, instance+".req"), []byte(strconv.FormatInt(time.Now().UnixMilli(), 10)), 0644)
}

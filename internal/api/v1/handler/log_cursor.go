package handler

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

type logCursor struct {
	TS time.Time `json:"ts"`
	ID string    `json:"id"`
}

func encodeLogCursor(cursor logCursor) string {
	data, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeLogCursor(raw string) (logCursor, error) {
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return logCursor{}, errors.New("invalid cursor")
	}
	var cursor logCursor
	if err := json.Unmarshal(data, &cursor); err != nil || cursor.TS.IsZero() {
		return logCursor{}, errors.New("invalid cursor")
	}
	if _, err := uuid.Parse(cursor.ID); err != nil {
		return logCursor{}, errors.New("invalid cursor")
	}
	return cursor, nil
}

func buildLogCursorPredicate(cursor logCursor) (string, []interface{}) {
	return " AND (ts < ? OR (ts = ? AND event_id < ?))", []interface{}{cursor.TS, cursor.TS, cursor.ID}
}

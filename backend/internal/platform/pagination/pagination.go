// Package pagination encodes the opaque cursors of lists ordered by creation time and ID.
package pagination

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"
)

// ErrInvalidCursor reports a cursor that Encode did not produce.
var ErrInvalidCursor = errors.New("invalid cursor")

const maxDecodedBytes = 256

// Cursor is the position of a page's last row; the next page starts after it.
type Cursor struct {
	CreatedAt time.Time `json:"createdAt"`
	ID        string    `json:"id"`
}

// Encode returns the cursor as URL-safe text for a response.
func (c Cursor) Encode() string {
	data, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(data)
}

// Decode reads a client's cursor. The ID is unchecked: callers know their ID format.
func Decode(encoded string) (Cursor, error) {
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(data) > maxDecodedBytes {
		return Cursor{}, ErrInvalidCursor
	}
	var cursor Cursor
	if json.Unmarshal(data, &cursor) != nil || cursor.CreatedAt.IsZero() {
		return Cursor{}, ErrInvalidCursor
	}
	return cursor, nil
}

// Checks that cursors survive a round trip and that altered ones are rejected.

package pagination

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCursorRoundTrip(t *testing.T) {
	want := Cursor{CreatedAt: time.Date(2026, 12, 23, 4, 25, 53, 246001000, time.UTC), ID: "7f22e693-bacd-46bb-b942-64fa613cd388"}
	got, err := Decode(want.Encode())
	if err != nil || !got.CreatedAt.Equal(want.CreatedAt) || got.ID != want.ID {
		t.Fatalf("Decode=%+v,%v want %+v", got, err, want)
	}
}

func TestDecodeRejects(t *testing.T) {
	encode := base64.RawURLEncoding.EncodeToString
	for name, cursor := range map[string]string{
		"empty":        "",
		"not base64":   "!",
		"not JSON":     encode([]byte("cursor")),
		"no timestamp": encode([]byte(`{"id":"7f22e693-bacd-46bb-b942-64fa613cd388"}`)),
		"bad time":     encode([]byte(`{"createdAt":"yesterday","id":"1"}`)),
		"too long":     Cursor{CreatedAt: time.Unix(1, 0), ID: strings.Repeat("a", maxDecodedBytes)}.Encode(),
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := Decode(cursor); !errors.Is(err, ErrInvalidCursor) || got != (Cursor{}) {
				t.Fatalf("Decode=%+v,%v", got, err)
			}
		})
	}
}

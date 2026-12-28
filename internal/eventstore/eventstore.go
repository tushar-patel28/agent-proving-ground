// Package eventstore persists controlled and observed agent events as durable
// JSON lines. Each append is locked across processes so independent hook
// invocations can write to the same session journal.
package eventstore

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"syscall"
	"time"
)

const SchemaVersion = 2

type Event struct {
	SchemaVersion int             `json:"schema_version"`
	ID            string          `json:"id"`
	ParentID      string          `json:"parent_id,omitempty"`
	StreamID      string          `json:"stream_id"`
	Source        string          `json:"source"`
	Seq           int             `json:"seq,omitempty"`
	Time          time.Time       `json:"time"`
	Type          string          `json:"type"`
	Data          json.RawMessage `json:"data"`
}

func New(streamID, source, kind string, data any) (Event, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return Event{}, err
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return Event{}, err
	}
	return Event{SchemaVersion: SchemaVersion, ID: hex.EncodeToString(b), StreamID: streamID, Source: source, Time: time.Now().UTC(), Type: kind, Data: payload}, nil
}

// Append writes a single record and syncs it before returning. The caller
// owns f. Files shared by hook processes must be opened with O_APPEND.
func Append(f *os.File, event Event) error {
	if event.ID == "" || event.StreamID == "" || event.Type == "" {
		return errors.New("incomplete event")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	if err := recoverTail(f); err != nil {
		return err
	}
	b, err := json.Marshal(event)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if _, err := f.Write(b); err != nil {
		return err
	}
	return f.Sync()
}

// A process can die during a write. Remove only its incomplete trailing line
// before the next append, leaving every complete record intact.
func recoverTail(f *os.File) error {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return err
	}
	r, err := os.Open(f.Name())
	if err != nil {
		return err
	}
	defer r.Close()
	var b [1]byte
	if _, err := r.ReadAt(b[:], info.Size()-1); err != nil {
		return err
	}
	if b[0] == '\n' {
		return nil
	}
	for pos := info.Size() - 1; pos >= 0; pos-- {
		if _, err := r.ReadAt(b[:], pos); err != nil {
			return err
		}
		if b[0] == '\n' {
			return f.Truncate(pos + 1)
		}
	}
	return f.Truncate(0)
}

// Read retains complete records after a crash, ignoring a partial last line.
func Read(path string) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	var events []Event
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			break
		}
		if err != nil {
			return events, err
		}
		var event Event
		if json.Unmarshal(line, &event) == nil && event.ID != "" {
			events = append(events, event)
		}
	}
	return events, nil
}

package eventstore

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestConcurrentAppendsAndPartialTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	const count = 24
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				errs <- err
				return
			}
			defer f.Close()
			event, err := New("session", "observed:test", "tool_result", n)
			if err == nil {
				err = Append(f, event)
			}
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"id":"interrupted"`); err != nil {
		t.Fatal(err)
	}
	f.Close()
	events, err := Read(path)
	if err != nil || len(events) != count {
		t.Fatalf("retained %d complete events: %v", len(events), err)
	}
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	next, err := New("session", "observed:test", "session_end", nil)
	if err == nil {
		err = Append(f, next)
	}
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	events, err = Read(path)
	if err != nil || len(events) != count+1 || events[len(events)-1].ID != next.ID {
		t.Fatalf("append after interrupted tail lost events: %d, %v", len(events), err)
	}
	ids := map[string]bool{}
	for _, event := range events {
		if ids[event.ID] || event.StreamID != "session" || event.SchemaVersion != SchemaVersion {
			t.Fatalf("invalid event: %+v", event)
		}
		ids[event.ID] = true
	}
}

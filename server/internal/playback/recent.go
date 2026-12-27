package playback

import (
	"sync"
	"time"

	"github.com/rabbitears-media/server/server/internal/uid"
)

// Decision is one plan chosen for a session, with what the client said it
// plays; the database keeps the plan but not the capabilities.
type Decision struct {
	At                             time.Time
	SessionID, DeviceID, AccountID uid.ID
	What, Verdict, Reason          string
	Snapshot                       Snapshot
}

// recentMax bounds the decisions Recent keeps.
const recentMax = 100

// Recent keeps the newest decisions in memory for a diagnostic report. The
// zero value is ready to use.
type Recent struct {
	mu  sync.Mutex
	buf []Decision
}

// Add keeps d, dropping the oldest beyond recentMax.
func (r *Recent) Add(d Decision) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.buf) == recentMax {
		r.buf = append(r.buf[:0], r.buf[1:]...)
	}
	r.buf = append(r.buf, d)
}

// List returns the kept decisions, oldest first.
func (r *Recent) List() []Decision {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Decision(nil), r.buf...)
}

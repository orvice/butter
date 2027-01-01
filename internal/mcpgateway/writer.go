package mcpgateway

import (
	"net/http"
	"sync"
	"time"
)

const (
	// pieceSize is how much is written to the client at once.
	pieceSize = 32 << 10
	// hurry is how long a client may hold up what is left at shutdown.
	hurry = time.Second
)

// connection is the client's side of a request with a limit on how long the client
// may hold it up. Without one, a client that does not read its answer, or does not
// finish its request, would keep the call from ending and so from being recorded,
// and every shutdown waiting.
type connection struct {
	http.ResponseWriter
	control  *http.ResponseController
	patience time.Duration // for each piece

	mu      sync.Mutex
	hurried bool
	reading bool
}

func newConnection(w http.ResponseWriter, patience time.Duration) *connection {
	return &connection{ResponseWriter: w, control: http.NewResponseController(w), patience: patience}
}

// until returns the deadline for what begins now. The caller holds mu.
func (c *connection) until() time.Time {
	if c.hurried {
		return time.Now().Add(hurry)
	}
	return time.Now().Add(c.patience)
}

func (c *connection) allowWrite() {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.control.SetWriteDeadline(c.until())
}

func (c *connection) Write(p []byte) (int, error) {
	written := 0
	for {
		piece := p[written:min(len(p), written+pieceSize)]
		c.allowWrite()
		n, err := c.ResponseWriter.Write(piece)
		written += n
		if err != nil || written >= len(p) {
			return written, err
		}
	}
}

// FlushError is what http.ResponseController calls.
func (c *connection) FlushError() error {
	c.allowWrite()
	return c.control.Flush()
}

// read limits how long the client may take for its request while f reads it.
func (c *connection) read(f func()) {
	c.mu.Lock()
	c.reading = true
	_ = c.control.SetReadDeadline(c.until())
	c.mu.Unlock()
	f()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reading = false
	// The server goes on reading, to learn when the client goes away.
	_ = c.control.SetReadDeadline(time.Time{})
}

// hurryUp shortens the limits for what is under way and for all that follows.
func (c *connection) hurryUp() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hurried = true
	_ = c.control.SetWriteDeadline(c.until())
	if c.reading {
		_ = c.control.SetReadDeadline(c.until())
	}
}

// release lifts the limits: the next request on the connection is not ours.
func (c *connection) release() { _ = c.control.SetWriteDeadline(time.Time{}) }

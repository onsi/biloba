package main

import (
	"bytes"
	"context"
	"io"
	"runtime"
	"sync"
	"sync/atomic"
)

// stdinIsOnlyStopSignal reports whether the client can ask bilobad to stop only by closing stdin.
// Windows has no SIGTERM: Node's kill there ends the process before it can clean up.  A var for specs.
var stdinIsOnlyStopSignal = runtime.GOOS == "windows"

// cancelStartupWhenClientLeaves returns a context that is cancelled if stdin ends before started is
// called, so that a client which stops waiting for Chrome ends the launch, and its profile directory
// goes too.  Nothing serves stdin until Chrome is up, so without this a hung launch would not notice.
// The returned reader has everything stdin had to say.  Where the client can send SIGTERM, ctx and
// stdin come back as they were.
func cancelStartupWhenClientLeaves(ctx context.Context, stdin io.Reader) (context.Context, io.Reader, func()) {
	if !stdinIsOnlyStopSignal {
		return ctx, stdin, func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	var started atomic.Bool
	return ctx, readAhead(stdin, func() {
		if !started.Load() {
			cancel()
		}
	}), func() { started.Store(true) }
}

// aheadReader is a reader whose source is drained on a goroutine of its own, so the end of the source
// is noticed before the reader gets there.
type aheadReader struct {
	mu       sync.Mutex
	arrived  *sync.Cond
	buffered bytes.Buffer
	err      error
}

// readAhead drains source into the returned reader, and calls ended once source has ended.
func readAhead(source io.Reader, ended func()) io.Reader {
	r := &aheadReader{}
	r.arrived = sync.NewCond(&r.mu)
	go func() {
		chunk := make([]byte, 32<<10)
		for {
			n, err := source.Read(chunk)
			r.mu.Lock()
			r.buffered.Write(chunk[:n])
			r.err = err
			r.arrived.Broadcast()
			r.mu.Unlock()
			if err != nil {
				ended()
				return
			}
		}
	}()
	return r
}

func (r *aheadReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for r.buffered.Len() == 0 && r.err == nil {
		r.arrived.Wait()
	}
	if r.buffered.Len() > 0 {
		return r.buffered.Read(p)
	}
	return 0, r.err
}

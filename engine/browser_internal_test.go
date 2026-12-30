package engine

import (
	"context"
	"time"

	ginkgo "github.com/onsi/ginkgo/v2"
	gomega "github.com/onsi/gomega"
)

// expiringContext is a request whose deadline passes just as executorContext checks its Err.
type expiringContext struct {
	context.Context
	deadline time.Time
}

func (c expiringContext) Deadline() (time.Time, bool) { return c.deadline, true }
func (c expiringContext) Err() error                  { return context.DeadlineExceeded }
func (c expiringContext) Done() <-chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}

var _ = ginkgo.Describe("executorContext", ginkgo.Label("no-browser"), func() {
	ginkgo.It("is already cancelled when the request context was cancelled before the call", func() {
		requestCtx, cancelRequest := context.WithCancel(context.Background())
		cancelRequest()

		ctx, cancel := executorContext(context.Background(), requestCtx)
		defer cancel()
		gomega.Expect(ctx.Err()).To(gomega.HaveOccurred())
	})

	ginkgo.It("follows a request context cancelled later", func() {
		requestCtx, cancelRequest := context.WithCancel(context.Background())
		defer cancelRequest()

		ctx, cancel := executorContext(context.Background(), requestCtx)
		defer cancel()
		gomega.Expect(ctx.Err()).NotTo(gomega.HaveOccurred())

		cancelRequest()
		gomega.Eventually(ctx.Done()).Should(gomega.BeClosed())
		gomega.Expect(ctx.Err()).To(gomega.MatchError(context.Canceled))
	})

	ginkgo.It("is cancelled when a request with a deadline is cancelled before it", func() {
		requestCtx, cancelRequest := context.WithTimeout(context.Background(), time.Hour)
		defer cancelRequest()

		ctx, cancel := executorContext(context.Background(), requestCtx)
		defer cancel()

		cancelRequest()
		gomega.Eventually(ctx.Done()).Should(gomega.BeClosed())
		gomega.Expect(ctx.Err()).To(gomega.MatchError(context.Canceled))
	})

	ginkgo.It("reports a deadline when the request's deadline passes", func() {
		// Enough requests that a race between the two contexts' timers cannot pass by luck.
		const requests = 300
		results := make(chan error, requests)
		for range requests {
			go func() {
				requestCtx, cancelRequest := context.WithTimeout(context.Background(), 5*time.Millisecond)
				defer cancelRequest()
				ctx, cancel := executorContext(context.Background(), requestCtx)
				defer cancel()
				<-ctx.Done()
				results <- ctx.Err()
			}()
		}
		for range requests {
			var err error
			gomega.Eventually(results).Should(gomega.Receive(&err))
			gomega.Expect(err).To(gomega.MatchError(context.DeadlineExceeded))
		}
	})

	ginkgo.It("reports a deadline when the request's deadline passed before the call", func() {
		requestCtx, cancelRequest := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancelRequest()

		ctx, cancel := executorContext(context.Background(), requestCtx)
		defer cancel()
		gomega.Expect(ctx.Err()).To(gomega.MatchError(context.DeadlineExceeded))
	})

	ginkgo.It("reports a deadline when the request's deadline passes during the call", func() {
		requestCtx := expiringContext{Context: context.Background(), deadline: time.Now().Add(20 * time.Millisecond)}

		ctx, cancel := executorContext(context.Background(), requestCtx)
		defer cancel()
		gomega.Expect(ctx.Err()).To(gomega.MatchError(context.DeadlineExceeded))
	})
})

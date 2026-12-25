package engine

import (
	"os"
	"path/filepath"
	"time"

	cdpbrowser "github.com/chromedp/cdproto/browser"
	ginkgo "github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

var _ = ginkgo.Describe("removing a session's download directory", ginkgo.Label("no-browser"), func() {
	ginkgo.DescribeTable("removes it again when Chrome, choosing the name of a download that just began, makes it anew", func(closing time.Duration) {
		dir := filepath.Join(ginkgo.GinkgoT().TempDir(), "downloads")
		gomega.Expect(os.Mkdir(dir, 0o755)).To(gomega.Succeed())
		session := &Session{downloadDir: dir}
		session.handleDownloadBegin(&cdpbrowser.EventDownloadWillBegin{GUID: "guid"})
		session.downloadBegan = session.downloadBegan.Add(-closing)
		made := make(chan error, 1)
		go func() { // Chrome's part
			for {
				if _, err := os.Stat(dir); os.IsNotExist(err) {
					break
				}
				time.Sleep(time.Millisecond)
			}
			time.Sleep(20 * time.Millisecond)
			made <- os.Mkdir(dir, 0o755)
		}()

		session.removeDownloadDir()

		gomega.Eventually(made).Should(gomega.Receive(gomega.Succeed()))
		gomega.Expect(dir).NotTo(gomega.BeADirectory())
	},
		ginkgo.Entry("when closing the session is quick", time.Duration(0)),
		ginkgo.Entry("when closing the session alone takes a second, as on a slow machine", time.Second),
	)

	ginkgo.It("does not wait when no download began recently", func() {
		dir := filepath.Join(ginkgo.GinkgoT().TempDir(), "downloads")
		gomega.Expect(os.Mkdir(dir, 0o755)).To(gomega.Succeed())
		started := time.Now()

		(&Session{downloadDir: dir}).removeDownloadDir()

		gomega.Expect(time.Since(started)).To(gomega.BeNumerically("<", downloadStartWindow))
		gomega.Expect(dir).NotTo(gomega.BeADirectory())
	})
})

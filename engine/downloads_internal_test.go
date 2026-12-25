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
	ginkgo.It("removes it again when Chrome, choosing the name of a download that just began, makes it anew", func() {
		dir := filepath.Join(ginkgo.GinkgoT().TempDir(), "downloads")
		gomega.Expect(os.Mkdir(dir, 0o755)).To(gomega.Succeed())
		session := &Session{downloadDir: dir}
		session.handleDownloadBegin(&cdpbrowser.EventDownloadWillBegin{GUID: "guid"})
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
	})
})

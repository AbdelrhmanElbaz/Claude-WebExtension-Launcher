package patcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
)

// DownloadProgress, when set, receives byte counts while Claude is being downloaded
// (total is -1 if the server didn't send a length). Used by the status window.
var DownloadProgress func(done, total int64)

// PrefetchedPackage / PrefetchedVersion are the Claude package the launcher
// downloaded (see Prefetch), handed to the worker via --package / --package-version.
// downloadAndExtract installs from it.
var (
	PrefetchedPackage string
	PrefetchedVersion string
)

// ErrDownloadCancelled is what a download returns after CancelDownload.
var ErrDownloadCancelled = errors.New("download cancelled")

var (
	cancelMu       sync.Mutex
	cancelDownload context.CancelFunc // the running download's, nil when there is none
)

// CancelDownload stops the download in progress, if any: it then fails with
// ErrDownloadCancelled and its partial file is removed. Safe from any goroutine.
func CancelDownload() {
	cancelMu.Lock()
	defer cancelMu.Unlock()
	if cancelDownload != nil {
		cancelDownload()
	}
}

// downloadFile fetches url into dst, reporting progress through DownloadProgress.
// A partial file is removed on failure.
func downloadFile(url, dst string) error {
	fmt.Printf("Downloading from: %s\n", url)

	ctx, cancel := context.WithCancel(context.Background())
	cancelMu.Lock()
	cancelDownload = cancel
	cancelMu.Unlock()
	defer func() {
		cancelMu.Lock()
		cancelDownload = nil
		cancelMu.Unlock()
		cancel()
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("downloading: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ErrDownloadCancelled
		}
		return fmt.Errorf("downloading: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading: HTTP %d", resp.StatusCode)
	}

	out, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("creating file: %v", err)
	}
	var body io.Reader = resp.Body
	if DownloadProgress != nil {
		body = &progressReader{r: resp.Body, total: resp.ContentLength, report: DownloadProgress}
	}
	_, err = io.Copy(out, body)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		if ctx.Err() != nil {
			return ErrDownloadCancelled
		}
		return fmt.Errorf("saving file: %v", err)
	}
	fmt.Printf("Downloaded: %s\n", dst)
	return nil
}

type progressReader struct {
	r           io.Reader
	done, total int64
	report      func(done, total int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	p.report(p.done, p.total)
	return n, err
}

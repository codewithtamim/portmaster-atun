//go:build android

package updates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/safing/portmaster/base/log"
)

// lookupRetryWaits outlasts the negative cache of the nameserver, as lookups can
// fail while the tunnel comes up.
var lookupRetryWaits = []time.Duration{
	1200 * time.Millisecond,
	2 * time.Second,
	3 * time.Second,
}

func isLookupError(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr)
}

func (d *Downloader) doRequest(req *http.Request) (*http.Response, error) {
	return doWithLookupRetry(&d.httpClient, req)
}

func doWithLookupRetry(client *http.Client, req *http.Request) (*http.Response, error) {
	resp, err := client.Do(req)
	if err == nil || !isLookupError(err) {
		return resp, err
	}
	ctx := req.Context()
	for _, wait := range lookupRetryWaits {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
		resp, err = client.Do(req.Clone(ctx))
		if err == nil || !isLookupError(err) {
			return resp, err
		}
	}
	return nil, err
}

// partialMaxAge is how long a partial download can be resumed.
// The age is taken from the validator file, as appending updates the partial file.
const partialMaxAge = 7 * 24 * time.Hour

const maxIndexDownloadSize = 32 << 20

var (
	errWrongResumeOffset = errors.New("server resumed the download at another offset")
	errDownloadTooLarge  = errors.New("download is larger than allowed")
)

// downloadLimit returns the maximum size of a download.
// The index has no artifact sizes, so these use the unpack limit.
func (d *Downloader) downloadLimit() int64 {
	if d.index == nil {
		return maxIndexDownloadSize
	}
	return MaxUnpackSize
}

func (d *Downloader) partialDir() string {
	return d.u.partialDir()
}

func (u *Updater) partialDir() string {
	return filepath.Clean(u.cfg.DownloadDirectory) + ".partial"
}

// partialPath returns the path of the partial download of the given URL.
// It is outside of the download directory, so it is not picked up as an existing file.
func (d *Downloader) partialPath(url string) string {
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(d.partialDir(), hex.EncodeToString(sum[:16]))
}

// resumeOffset returns how many bytes of the URL are already on disk.
// Without a validator the file is dropped, as it could be mixed with a newer version.
func (d *Downloader) resumeOffset(url string) int64 {
	info, err := os.Stat(d.partialPath(url))
	if err != nil {
		return 0
	}
	started, err := os.Stat(d.validatorPath(url))
	if err != nil || time.Since(started.ModTime()) > partialMaxAge ||
		d.resumeValidator(url) == "" || info.Size() >= d.downloadLimit() {
		d.dropPartial(url)
		return 0
	}
	return info.Size()
}

// resumeRequest requests the rest of a partial download and returns its offset.
// With If-Range, the server sends the full file if it has changed.
func (d *Downloader) resumeRequest(req *http.Request, url string) int64 {
	if fromStart(req.Context()) {
		d.dropPartial(url)
		return 0
	}
	offset := d.resumeOffset(url)
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		req.Header.Set("If-Range", d.resumeValidator(url))
	}
	return offset
}

// resumeRefused returns whether the server refused the range and drops the partial
// download. This happens if the partial download is already complete.
func (d *Downloader) resumeRefused(resp *http.Response, url string, offset int64) bool {
	if offset == 0 || resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		return false
	}
	d.dropPartial(url)
	return true
}

type fromStartKey struct{}

// downloadFromStart disables resuming, even if the partial file could not be deleted.
func downloadFromStart(ctx context.Context) context.Context {
	return context.WithValue(ctx, fromStartKey{}, true)
}

func fromStart(ctx context.Context) bool {
	v, _ := ctx.Value(fromStartKey{}).(bool)
	return v
}

func (d *Downloader) validatorPath(url string) string {
	return d.partialPath(url) + ".v"
}

// resumeValidator returns the saved ETag or Last-Modified header.
func (d *Downloader) resumeValidator(url string) string {
	data, err := os.ReadFile(d.validatorPath(url))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// saveValidator saves the header needed for If-Range, which does not allow weak ETags.
func (d *Downloader) saveValidator(url string, resp *http.Response) {
	validator := resp.Header.Get("ETag")
	if validator == "" || strings.HasPrefix(validator, "W/") {
		validator = resp.Header.Get("Last-Modified")
	}
	if validator == "" {
		_ = os.Remove(d.validatorPath(url))
		return
	}
	_ = os.WriteFile(d.validatorPath(url), []byte(validator), 0o600)
}

func (d *Downloader) dropPartial(url string) {
	_ = os.Remove(d.partialPath(url))
	_ = os.Remove(d.validatorPath(url))
}

// readBody streams the response to the partial file and returns the full content.
// The partial file is kept on read errors only, so the next attempt can resume.
func (d *Downloader) readBody(resp *http.Response, url string, offset int64) ([]byte, error) {
	counting := d.index != nil
	if counting {
		d.u.setProgressState(ProgressDownloading)
	}

	path := d.partialPath(url)
	limit := d.downloadLimit()
	resumed := offset > 0 && resp.StatusCode == http.StatusPartialContent
	if resumed {
		contentRange := resp.Header.Get("Content-Range")
		if !contentRangeStartsAt(contentRange, offset) {
			d.dropPartial(url)
			return nil, errWrongResumeOffset
		}
		if total, ok := contentRangeTotal(contentRange); ok && total > limit {
			d.dropPartial(url)
			return nil, fmt.Errorf("%w: %d bytes", errDownloadTooLarge, total)
		}
	} else if resp.ContentLength > limit {
		d.dropPartial(url)
		return nil, fmt.Errorf("%w: %d bytes", errDownloadTooLarge, resp.ContentLength)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create partial download directory: %w", err)
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if resumed {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	file, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open partial download: %w", err)
	}
	if !resumed {
		d.saveValidator(url, resp)
	}

	already := int64(0)
	if resumed {
		already = offset
	}
	if counting {
		if resumed {
			d.u.addDownloaded(offset)
		}
		if resp.ContentLength > 0 {
			d.u.addTotal(already + resp.ContentLength)
		}
	}
	// Read one more byte to detect files that exceed the limit.
	var body io.Reader = io.LimitReader(resp.Body, limit-already+1)
	if counting {
		body = countingReader{r: body, add: d.u.addDownloaded}
	}
	out := &writeErrorRecorder{w: file}
	written, copyErr := io.Copy(out, body)
	closeErr := file.Close()
	switch {
	case out.err != nil:
		d.dropPartial(url)
		return nil, fmt.Errorf("write partial download: %w", out.err)
	case closeErr != nil:
		d.dropPartial(url)
		return nil, closeErr
	case already+written > limit:
		d.dropPartial(url)
		return nil, fmt.Errorf("%w: over %d bytes", errDownloadTooLarge, limit)
	case copyErr != nil:
		return nil, copyErr
	}

	data, err := os.ReadFile(path)
	d.dropPartial(url)
	if err != nil {
		return nil, fmt.Errorf("read finished download: %w", err)
	}
	return data, nil
}

// writeErrorRecorder tells write errors from read errors in io.Copy.
type writeErrorRecorder struct {
	w   io.Writer
	err error
}

func (r *writeErrorRecorder) Write(p []byte) (int, error) {
	n, err := r.w.Write(p)
	if err != nil {
		r.err = err
	}
	return n, err
}

// contentRangeTotal returns the total size of a header like "bytes 1000-1999/2000".
func contentRangeTotal(header string) (int64, bool) {
	_, total, ok := strings.Cut(strings.TrimSpace(header), "/")
	if !ok || total == "*" {
		return 0, false
	}
	n, err := strconv.ParseInt(total, 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func (u *Updater) clearPartialDownloads() {
	if err := os.RemoveAll(u.partialDir()); err != nil {
		log.Debugf("updates/%s: failed to clear partial downloads: %s", u.cfg.Name, err)
	}
}

// prunePartialDownloads deletes partial downloads that cannot be resumed.
func (u *Updater) prunePartialDownloads() {
	dir := u.partialDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".v") {
			if _, err := os.Stat(filepath.Join(dir, strings.TrimSuffix(name, ".v"))); err != nil {
				_ = os.Remove(filepath.Join(dir, name))
			}
			continue
		}
		started, err := os.Stat(filepath.Join(dir, name+".v"))
		if err != nil || time.Since(started.ModTime()) > partialMaxAge {
			_ = os.Remove(filepath.Join(dir, name))
			_ = os.Remove(filepath.Join(dir, name+".v"))
		}
	}
}

func contentRangeStartsAt(header string, offset int64) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(header), "bytes ")
	if !ok {
		return false
	}
	start, _, ok := strings.Cut(rest, "-")
	return ok && start == fmt.Sprint(offset)
}

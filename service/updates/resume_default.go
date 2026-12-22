//go:build !android

package updates

import (
	"context"
	"io"
	"net/http"
)

func (d *Downloader) resumeRequest(*http.Request, string) int64 { return 0 }

func (d *Downloader) doRequest(req *http.Request) (*http.Response, error) {
	return d.httpClient.Do(req)
}

func (d *Downloader) resumeRefused(*http.Response, string, int64) bool { return false }

func downloadFromStart(ctx context.Context) context.Context { return ctx }

func (d *Downloader) readBody(resp *http.Response, _ string, _ int64) ([]byte, error) {
	return io.ReadAll(resp.Body)
}

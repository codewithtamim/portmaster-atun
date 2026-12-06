//go:build android

package resolver

import (
	"crypto/x509"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestIsCertificateTimeError(t *testing.T) {
	t.Parallel()

	expired := x509.CertificateInvalidError{Reason: x509.Expired}
	if !isCertificateTimeError(fmt.Errorf("tls: failed to verify certificate: %w", expired)) {
		t.Error("an expired certificate is a date error")
	}
	if isCertificateTimeError(x509.CertificateInvalidError{Reason: x509.NameMismatch}) {
		t.Error("a name mismatch is not a date error")
	}
	text := errors.New("x509: certificate has expired or is not yet valid: current time 2026-12-31T15:23:58Z is after 2026-12-21T19:20:01Z")
	if !isCertificateTimeError(text) {
		t.Error("the error text of a flattened error is a date error")
	}
	if isCertificateTimeError(nil) || isCertificateTimeError(errors.New("i/o timeout")) {
		t.Error("other errors are not date errors")
	}
}

func TestCertificateTimeRecent(t *testing.T) {
	t.Parallel()

	now := time.Now()
	if certificateTimeRecent(now, time.Time{}) {
		t.Error("no error yet is not recent")
	}
	if !certificateTimeRecent(now, now.Add(-time.Minute)) {
		t.Error("a minute ago is recent")
	}
	if certificateTimeRecent(now, now.Add(-time.Hour)) {
		t.Error("an hour ago is not recent")
	}
}

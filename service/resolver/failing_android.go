//go:build android

package resolver

import (
	"crypto/x509"
	"errors"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/utils/anotif"
)

const (
	certificateTimeEventID = "resolver:certificate-time"
	certificateTimeWindow  = 2 * time.Minute
)

var lastCertificateTimeError atomic.Int64 // unix nanoseconds

func platformNotifyFailingResolvers() {
	anotif.Deliver(failingResolverErrorID, "Configured DNS servers failing", "All configured DNS servers are failing.")
	if certificateTimeRecent(time.Now(), time.Unix(0, lastCertificateTimeError.Load())) {
		anotif.Deliver(certificateTimeEventID, "Date or time looks wrong", "A DNS server's certificate is not valid at this date.")
	} else {
		anotif.Retract(certificateTimeEventID)
	}
}

func isCertificateTimeError(err error) bool {
	var invalid x509.CertificateInvalidError
	return errors.As(err, &invalid) && invalid.Reason == x509.Expired
}

func certificateTimeRecent(now, last time.Time) bool {
	// The last error is in the future if a clock that was ahead has been corrected.
	age := now.Sub(last)
	return age >= 0 && age <= certificateTimeWindow
}

func platformResetFailingResolvers() {
	if anotif.AlreadyDelivered(certificateTimeEventID) {
		anotif.Retract(certificateTimeEventID)
	}
	if anotif.AlreadyDelivered(failingResolverErrorID) {
		anotif.Retract(failingResolverErrorID)
	}
}

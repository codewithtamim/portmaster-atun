//go:build android

package resolver

import (
	"crypto/x509"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/safing/portmaster/base/utils/anotif"
)

// certificateTimeEventID tells the app that the servers fail because a
// certificate is not valid at the device's date, which a wrong clock causes.
// The app then asks the user to check the date and time instead of to change
// the DNS servers.
const certificateTimeEventID = "resolver:certificate-time"

// certificateTimeWindow is how recent a certificate date error must be to
// explain that all servers are failing now.
const certificateTimeWindow = 2 * time.Minute

// lastCertificateTimeError is when a query last failed on a certificate date,
// as unix nanoseconds, or 0.
var lastCertificateTimeError atomic.Int64

// The app shows engine warnings only through anotif, so the warning that all
// configured DNS servers fail is passed on there as well. The app words it
// itself; title and message only need to be non-empty.
func platformNotifyFailingResolvers() {
	anotif.Deliver(failingResolverErrorID, "Configured DNS servers failing", "All configured DNS servers are failing.")
	if certificateTimeRecent(time.Now(), time.Unix(0, lastCertificateTimeError.Load())) {
		anotif.Deliver(certificateTimeEventID, "Date or time looks wrong", "A DNS server's certificate is not valid at this date.")
	} else {
		anotif.Retract(certificateTimeEventID)
	}
}

// platformNoteQueryError remembers a failure caused by a certificate that is
// not valid at the device's date.
func platformNoteQueryError(err error) {
	if isCertificateTimeError(err) {
		lastCertificateTimeError.Store(time.Now().UnixNano())
	}
}

// isCertificateTimeError reports whether err says that a certificate is
// expired or not yet valid, as seen by the device's clock.
func isCertificateTimeError(err error) bool {
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		return invalid.Reason == x509.Expired
	}
	return err != nil && strings.Contains(err.Error(), "certificate has expired or is not yet valid")
}

func certificateTimeRecent(now, last time.Time) bool {
	return !last.IsZero() && now.Sub(last) <= certificateTimeWindow
}

// platformResetFailingResolvers runs after every answered global query, so it
// only calls into the app when the warning is actually shown.
func platformResetFailingResolvers() {
	if anotif.AlreadyDelivered(certificateTimeEventID) {
		anotif.Retract(certificateTimeEventID)
	}
	if !anotif.AlreadyDelivered(failingResolverErrorID) {
		return
	}
	anotif.Retract(failingResolverErrorID)
}

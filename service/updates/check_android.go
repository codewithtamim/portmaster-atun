//go:build android

package updates

import (
	"time"

	"github.com/safing/portmaster/base/log"
	"github.com/safing/portmaster/service/mgr"
)

// checkRetries is the number of quick retries of a failed check. After them, the
// regular schedule takes over.
const checkRetries = 6

// checkRetryDelay returns the delay after the given number of consecutive failures.
// It doubles up to approvedRetryLast and is 0 if there is no quick retry left.
func checkRetryDelay(failures int32) time.Duration {
	if failures < 1 || failures > checkRetries {
		return 0
	}
	return approvedRetryFirst << (failures - 1)
}

func (u *Updater) retryFailedCheck() {
	u.configureLock.Lock()
	autoCheck := u.cfg.AutoCheck
	u.configureLock.Unlock()
	delay := checkRetryDelay(u.backgroundCheckFailures.Load())
	if !autoCheck || delay == 0 {
		return
	}
	log.Infof("updates/%s: checking again in %s", u.cfg.Name, delay)
	u.updateCheckWorkerMgr.Delay(delay)
}

// needsSizeFirst returns whether an update request would use mobile data before the
// user was offered the download with its size.
func (u *Updater) needsSizeFirst() bool {
	return intelProgressMetered() && !u.approvalPending() && u.progressState.Load() != ProgressAwaitingApproval
}

// startSizeCheck checks for an update, which then waits for approval.
func (u *Updater) startSizeCheck() {
	// Set before returning, so the next poll does not read the previous state.
	if !u.cacheActive.Load() {
		u.setProgressState(ProgressChecking)
	}
	u.m.Go("intel size check", func(w *mgr.WorkerCtx) error {
		defer u.attemptsFinished.Add(1)
		if err := u.waitForRunningUpdate(w.Ctx()); err != nil {
			return nil
		}
		if err := u.stageIntelForApproval(w); err != nil {
			log.Warningf("updates/%s: requested check failed: %s", u.cfg.Name, err)
			u.setStagedState(ProgressFailed)
		}
		// Not every check ends with a new state.
		u.progressState.CompareAndSwap(ProgressChecking, ProgressIdle)
		return nil
	})
}

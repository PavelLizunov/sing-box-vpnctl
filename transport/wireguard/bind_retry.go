package wireguard

import "time"

type bindRetry struct {
	timer  *time.Timer
	resume bool
}

func (e *Endpoint) cancelBindRetryLocked() {
	if retry := e.bindRetry; retry != nil {
		if retry.timer != nil {
			retry.timer.Stop()
		}
		e.bindRetry = nil
	}
}

func (e *Endpoint) refreshBindLocked(resume bool, attempt int) error {
	if retry := e.bindRetry; retry != nil {
		// Invariant: A failed Up leaves the device down, where BindUpdate alone is a no-op.
		resume = retry.resume
		e.cancelBindRetryLocked()
	}
	var err error
	if resume {
		err = e.device.Up()
	} else {
		err = e.device.BindUpdate()
	}
	if err == nil {
		return nil
	}
	retry := &bindRetry{resume: resume}
	e.bindRetry = retry
	delays := [...]time.Duration{250 * time.Millisecond, time.Second, 3 * time.Second, 8 * time.Second}
	if attempt < len(delays) {
		retry.timer = time.AfterFunc(delays[attempt], func() {
			e.stateAccess.Lock()
			defer e.stateAccess.Unlock()
			if e.bindRetry != retry || e.device == nil || e.options.Context.Err() != nil || e.pause != nil && e.pause.IsNetworkPaused() {
				return
			}
			e.refreshBindLocked(resume, attempt+1)
		})
	} else {
		e.options.Logger.Error("wireguard: UDP bind still unavailable after retries, waiting for network change")
	}
	return err
}

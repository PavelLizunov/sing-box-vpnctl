package wireguard

import (
	"context"
	"time"
)

var bindRetryDelays = [...]time.Duration{250 * time.Millisecond, time.Second, 3 * time.Second, 8 * time.Second}

type bindRetry struct {
	timer      *time.Timer
	resume     bool
	nextDemand time.Time
}

func (retry *bindRetry) stop() {
	if retry != nil && retry.timer != nil {
		retry.timer.Stop()
	}
}

func (e *Endpoint) cancelBindRetryLocked() {
	e.bindRetry.Swap(nil).stop()
}

func (e *Endpoint) refreshBindLocked(resume bool, attempt int) error {
	if retry := e.bindRetry.Load(); retry != nil {
		// Invariant: A failed Up leaves the device down, where BindUpdate alone is a no-op.
		resume = retry.resume
		retry.stop()
	}
	var err error
	if resume {
		err = e.device.Up()
	} else {
		err = e.device.BindUpdate()
	}
	if err == nil {
		e.bindRetry.Store(nil)
		return nil
	}
	retry := &bindRetry{resume: resume}
	if attempt < len(bindRetryDelays) {
		retry.timer = time.AfterFunc(bindRetryDelays[attempt], func() {
			e.stateAccess.Lock()
			defer e.stateAccess.Unlock()
			if e.bindRetry.Load() != retry || !e.canRetryBindLocked() {
				return
			}
			e.refreshBindLocked(resume, attempt+1)
		})
	} else if attempt == len(bindRetryDelays) {
		e.options.Logger.Error("wireguard: UDP bind unavailable, waiting for traffic or a network change")
	} else {
		retry.nextDemand = time.Now().Add(5 * time.Second)
	}
	e.bindRetry.Store(retry)
	return err
}

func (e *Endpoint) canRetryBindLocked() bool {
	return e.device != nil && e.options.Context.Err() == nil && (e.pause == nil || !e.pause.IsNetworkPaused())
}

func (e *Endpoint) retryBindOnDemand(ctx context.Context) {
	if e.bindRetry.Load() == nil {
		return
	}
	e.stateAccess.Lock()
	defer e.stateAccess.Unlock()
	retry := e.bindRetry.Load()
	if retry == nil || retry.timer != nil || time.Now().Before(retry.nextDemand) || !e.canRetryBindLocked() || ctx.Err() != nil {
		return
	}
	e.refreshBindLocked(false, len(bindRetryDelays)+1)
}

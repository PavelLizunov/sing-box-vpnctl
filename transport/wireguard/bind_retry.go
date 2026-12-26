package wireguard

import (
	"context"
	"errors"
	"syscall"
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
	var delay time.Duration
	if attempt < len(bindRetryDelays) {
		delay = bindRetryDelays[attempt]
	} else {
		retry.nextDemand = time.Now()
		if attempt == len(bindRetryDelays) {
			e.options.Logger.Error("wireguard: UDP bind still unavailable after retries")
		} else {
			retry.nextDemand = retry.nextDemand.Add(5 * time.Second)
		}
		// Invariant: An incoming packet cannot wake a listener that has lost its socket.
		if e.options.ListenPort != 0 && errors.Is(err, syscall.EADDRINUSE) {
			delay = 30 * time.Second
		}
	}
	if delay != 0 {
		retry.timer = time.AfterFunc(delay, func() {
			e.stateAccess.Lock()
			defer e.stateAccess.Unlock()
			if e.bindRetry.Load() != retry || !e.canRetryBindLocked() {
				return
			}
			e.refreshBindLocked(resume, min(attempt+1, len(bindRetryDelays)+1))
		})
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
	if retry == nil || retry.nextDemand.IsZero() || time.Now().Before(retry.nextDemand) || !e.canRetryBindLocked() || ctx.Err() != nil {
		return
	}
	e.refreshBindLocked(false, len(bindRetryDelays)+1)
}

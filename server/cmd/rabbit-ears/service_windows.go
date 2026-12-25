package main

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sys/windows/svc"
)

// serveAsService serves for the Service Control Manager when it started
// this process, until the service is stopped or Windows shuts down, and
// reports true; otherwise it returns false at once.
func serveAsService() (bool, error) {
	if is, err := svc.IsWindowsService(); err != nil || !is {
		return false, nil //nolint:nilerr // a process that cannot tell serves at the console
	}
	var s windowsService
	return true, errors.Join(svc.Run("", &s), s.err)
}

type windowsService struct{ err error }

func (s *windowsService) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case s.err = <-done:
			if s.err != nil {
				return true, 1
			}
			return false, 0
		case r := <-req:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: uint32((shutdownTimeout + 5*time.Second).Milliseconds())} //nolint:gosec // seconds of milliseconds
				cancel()
			default:
			}
		}
	}
}

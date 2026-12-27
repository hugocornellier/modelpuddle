package provider

import (
	"os/exec"
	"time"
)

// engineStopGrace is how long stop waits for the engine to shut down its model runners
// and exit before everything left in its process group is killed.
const engineStopGrace = 10 * time.Second

// engineProcess is a running engine together with the model runners it starts.
type engineProcess struct {
	cmd    *exec.Cmd
	exited chan struct{}
	err    error
}

func startEngineProcess(cmd *exec.Cmd, onExit func()) (*engineProcess, error) {
	inOwnGroup(cmd)
	cmd.WaitDelay = engineStopGrace
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &engineProcess{cmd: cmd, exited: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		if onExit != nil {
			onExit()
		}
		close(p.exited)
	}()
	return p, nil
}

// stop asks the engine and its runners to shut down, waits up to grace for the engine to
// exit, then kills whatever is still running in its process group.
func (p *engineProcess) stop(grace time.Duration) {
	terminateGroup(p.cmd)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-p.exited:
	case <-timer.C:
	}
	killGroup(p.cmd)
	<-p.exited
}

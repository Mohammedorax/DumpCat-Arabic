package sysinfo

import (
	"context"
	"runtime"
	"sync/atomic"
	"time"
)

type LoadState struct {
	Target    int  `json:"target"`
	High      bool `json:"high"`
	Limited   bool `json:"limited"`
	Supported bool `json:"supported"`
}

var current atomic.Pointer[LoadState]

func Load() LoadState {
	if s := current.Load(); s != nil {
		return *s
	}
	return LoadState{Supported: runtime.GOOS == "windows"}
}

func Workers(n int) int {
	s := Load()
	if s.Target == 0 {
		return n
	}
	if s.High {
		return 1
	}
	return max(1, min(n, (runtime.NumCPU()*s.Target+99)/100))
}

func budget(target, threshold, cpu, ram int, was bool) (int, bool) {
	if target < 5 || target > 100 {
		return 0, false
	}
	if threshold == 0 {
		threshold = 90
	}
	if was {
		threshold -= 5
	}
	if max(cpu, ram) >= threshold {
		return max(5, target/2), true
	}
	return target, false
}

// One controller for the local engine. Avoid sampling on machines without a budget.
func Govern(ctx context.Context, read func() (int, int)) {
	if runtime.GOOS != "windows" {
		return
	}
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	var idle, total uint64
	applied := 0
	for {
		target, threshold := read()
		state := LoadState{Supported: true}
		if target > 0 {
			i, t, mem, ok := measure()
			usage := 0
			if ok && total > 0 && t > total && i >= idle && i-idle <= t-total {
				usage = int(100 - 100*(i-idle)/(t-total))
			}
			idle, total = i, t
			state.Target, state.High = budget(target, threshold, usage, mem, Load().High)
		} else {
			total = 0
		}
		if state.Target != applied && capEngine(state.Target) == nil {
			applied = state.Target
		}
		state.Limited = applied != 0 && state.Target == applied
		current.Store(&state)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

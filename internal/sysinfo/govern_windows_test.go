package sysinfo

import "testing"

func TestWindowsBudget(t *testing.T) {
	if _, total, memory, ok := measure(); !ok || total == 0 || memory > 100 {
		t.Fatal("invalid sample")
	}
	for _, v := range []struct {
		cpu, mem, want int
		was bool
	}{{40,30,25,false},{90,40,12,false},{40,92,12,false},{86,80,12,true},{84,70,25,true}} {
		if n, high := budget(25, 90, v.cpu, v.mem, v.was); n != v.want || high != (n < 25) {
			t.Fatal(v, n, high)
		}
	}
	for _, n := range []int{25, 12, 25, 0} {
		if err := capEngine(n); err != nil {
			t.Fatalf("applying %d percent: %v", n, err)
		}
	}
}

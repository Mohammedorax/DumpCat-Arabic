package vault

import (
	"dumpcat/internal/store"
	"testing"
)

func TestScheduledSpeed(t *testing.T) {
	s := store.Settings{WorkHours: true, WorkFrom: 20, WorkUntil: 8, WorkUp: 80, WorkDown: 200}
	for _, h := range []int{20, 23, 0, 7} {
		if u,d := limits(s, h, 0, 100); u != 80 || d != 100 {t.Fatal(h,u,d)}
	}
	for _, h := range []int{8, 10, 19} {
		if u,d := limits(s, h, 0, 100); u != 0 || d != 100 {t.Fatal(h,u,d)}
	}
}

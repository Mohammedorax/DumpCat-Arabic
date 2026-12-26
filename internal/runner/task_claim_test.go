package runner

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestTaskClaim(t *testing.T) {
	r := New(nil, nil, nil, nil, t.TempDir(), "test")
	defer r.Shutdown(time.Second)
	for _, kind := range []string{"verify", "copy"} {
		var wg sync.WaitGroup
		claims := make(chan *Task, 32)
		gate := make(chan struct{})
		for i := 0; i < 32; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				task, _, err := r.reserveRunTask(kind, 88, "single")
				if err == nil {
					claims <- task
				}
			}()
		}
		close(gate)
		wg.Wait()
		close(claims)
		if len(claims) != 1 || len(r.ActiveTaskTitles()) != 1 {
			t.Fatalf("%s: %d owners", kind, len(claims))
		}
		winner := <-claims
		if !r.Cancel(winner.Key) {
			t.Fatal("lost handle")
		}
		r.removeTask(winner)
		if len(r.ActiveTaskTitles()) != 0 {
			t.Fatal("stale task")
		}
		active, _ := r.addTask("backup", 88, 2, "finishing")
		if _, _, err := r.reserveRunTask(kind, 88, "blocked"); err == nil {
			t.Fatal("overlap with finishing backup")
		}
		r.removeTask(active)
		r.SetDraining(true)
		if _, _, err := r.reserveRunTask(kind, 88, "blocked"); !errors.Is(err, ErrUpdating) {
			t.Fatal("update accepted work")
		}
		r.SetDraining(false)
	}
}

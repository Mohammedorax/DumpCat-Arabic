package vault

import (
	"errors"
	"testing"
	"time"
)

func TestTransferRetryQueue(t *testing.T) {
	now := time.Unix(100, 0)
	old := &Transfer{Device: "a", Status: "paused"}
	failed := &Transfer{Device: "a", Status: "sending"}
	newItem := &Transfer{Device: "a", Status: "queued"}
	m := new(Manager)
	m.Transfers = []*Transfer{newItem, failed, old}
	for i := 0; i < 5; i++ {
		failed.deferRetry(now, errors.New("offline"))
		at := now.Unix() + 30<<i
		if failed.RetryAt != at || m.nextTransfer("a", at-1) != newItem || m.nextTransfer("a", at) != failed {
			t.Fatal(i)
		}
	}
	failed.deferRetry(now, errors.New("offline"))
	if failed.RetryAt != 0 || m.nextTransfer("a", 9000) != newItem {
		t.Fatal("retry cap")
	}
}

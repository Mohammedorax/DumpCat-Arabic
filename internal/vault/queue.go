package vault

import "time"

// A failed transfer must not monopolize a device or block manual retries.
func (t *Transfer) deferRetry(now time.Time, err error) {
	t.Status, t.Error, t.RetryAt = "failed", err.Error(), 0
	if t.Attempts >= 5 {
		return
	}
	delay := 30 * time.Second << t.Attempts
	t.RetryAt = now.Add(delay).Unix()
	t.Attempts++
}

// Called under m.mu. Resume an in-progress item before opening another
// offer. Preserve FIFO order within the priority and regular queues.
func (m *Manager) nextTransfer(device string, now int64) *Transfer {
	var next *Transfer
	for i := len(m.Transfers) - 1; i >= 0; i-- {
		t := m.Transfers[i]
		if t.Device != device {
			continue
		}
		switch t.Status {
		case "waiting", "sending":
			return t
		case "queued":
		case "failed":
			if t.RetryAt <= 0 || now < t.RetryAt {
				continue
			}
		default:
			continue
		}
		if next == nil || (!next.Priority && t.Priority) {
			next = t
		}
	}
	if next != nil && next.Status == "failed" {
		next.Status, next.Error, next.RetryAt = "queued", "", 0
	}
	return next
}

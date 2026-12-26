package monitor

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dumpcat/internal/notify"
	"dumpcat/internal/store"
)

// Growth is the bytes written over the past seven days, before retention.
func Capacity(total, free, growth int64) (days int64, low bool) {
	days = -1
	if growth > 0 {
		days = int64(float64(free) * 7 / float64(growth))
	}
	return days, free <= 2<<30 || free <= total/10 || (days >= 0 && days < 3)
}

func (c *Checker) checkDisks(now time.Time, seen map[string]bool) bool {
	const kind = "low_disk"
	if c.Disk == nil {
		return false
	}
	items, err := c.Store.ListStorages()
	if err != nil {
		for key, v := range c.incidents {
			if v.Kind == kind {
				seen[key] = true
			}
		}
		return false
	}
	changed := false
	for _, st := range items {
		path := strings.TrimSpace(st.Config["path"])
		if st.Type != "local" || path == "" || strings.HasPrefix(path, "\\\\") {
			continue
		}
		key := kind + ":" + strconv.FormatInt(st.ID, 10)
		seen[key] = true
		total, free, e := c.Disk(path)
		if e != nil || total <= 0 || free < 0 {
			continue
		}
		days, low := Capacity(total, free, c.Store.VolumeGrowth(st.ID))
		inc := c.incidents[key]
		if low == (inc != nil) {
			continue
		}
		ev := notify.Event{Kind: kind, Time: now, URL: c.link("/#/storages")}
		ev.Add("وجهة التخزين", st.Name)
		ev.Add("المساحة المتاحة", fmt.Sprintf("%.2f GiB · %.1f%%", float64(free)/(1<<30), 100*float64(free)/float64(total)))
		if days >= 0 {
			ev.Add("الأيام المتبقية تقديريًا قبل الحذف الدوري", strconv.FormatInt(days, 10))
		}
		changed = true
		if low {
			ev.Status, ev.Title = store.StatusFailed, "تنبيه مبكر بانخفاض مساحة التخزين"
			c.incidents[key] = &Incident{Kind: kind, JobID: st.ID, Job: st.Name, Since: now, Notified: c.Send != nil}
		} else {
			ev.Status, ev.Title = notify.StatusRecovered, "عادت مساحة التخزين إلى مستوى آمن"
			delete(c.incidents, key)
			if !inc.Notified {
				continue
			}
		}
		if c.Send != nil {
			c.Send(ev)
		}
	}
	return changed
}

// The Arabic daily report and the weekly digest have separate opt-ins and clocks.
func (c *Checker) dailyIfDue(ctx context.Context, now time.Time, hour int, loc *time.Location) {
	if c.Digest == nil {
		return
	}
	const key = "arabic_daily_slot"
	now = now.In(loc)
	slot := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, loc)
	if now.Before(slot) {
		slot = slot.AddDate(0, 0, -1)
	}
	day := slot.Format("2006-01-02")
	if last, _ := c.Store.GetKV(key); last >= day {
		return
	}
	channels, err := c.Store.ListChannels()
	if err != nil {
		return
	}
	enabled := false
	for _, ch := range channels {
		if ch.Enabled && ch.Type == "email" && ch.Config["daily_ar"] == "true" {
			enabled = true
			break
		}
	}
	if err := c.Store.SetKV(key, day); err != nil || !enabled {
		return
	}
	d := c.BuildDigest(slot.AddDate(0, 0, -1), slot)
	d.Daily = true
	go c.Digest(ctx, d)
}

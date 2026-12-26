package monitor

import (
	"context"
	"strings"
	"testing"
	"time"

	"dumpcat/internal/notify"
	"dumpcat/internal/store"
)

func TestProtectionDisk(t *testing.T) {
	for _, x := range []struct {
		total, free, growth int64
		want                bool
	}{
		{100, 10, 0, true}, {10, 2, 0, true}, {100, 20, 70, true}, {100, 30, 70, false}, {100, 40, 0, false},
	} {
		if _, got := Capacity(x.total<<30, x.free<<30, x.growth<<30); got != x.want {
			t.Fatal(x)
		}
	}
	e := newEnv(t)
	if err := e.st.CreateStorage(&store.Storage{Name: "data", Type: "local", Config: map[string]string{"path": t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	free := int64(1 << 30)
	disk := func(string) (int64, int64, error) { return 100 << 30, free, nil }
	e.c.Disk = disk
	if ev := e.check("2026-10-20 10:00"); len(ev) != 1 || ev[0].Kind != "low_disk" {
		t.Fatal(ev)
	}
	e.c = e.checker()
	e.c.Disk = disk
	if ev := e.check("2026-10-20 10:01"); len(ev) != 0 {
		t.Fatal(ev)
	}
	free = 50 << 30
	if ev := e.check("2026-10-20 10:02"); len(ev) != 1 || ev[0].Status != notify.StatusRecovered {
		t.Fatal(ev)
	}
}

func TestProtectionArabicDaily(t *testing.T) {
	e := newEnv(t)
	job := e.job(t, "<test>", "", false)
	e.backup(t, job, at("2026-10-19 07:59"), store.StatusSuccess, 999)
	e.backup(t, job, at("2026-10-19 08:00"), store.StatusSuccess, 50)
	r := e.backup(t, job, at("2026-10-20 06:30"), store.StatusFailed, 0)
	ch := store.NotifyChannel{Name: "daily", Type: "email", Enabled: true, Config: map[string]string{"daily_ar": "true"}}
	if err := e.st.SaveChannel(&ch); err != nil {
		t.Fatal(err)
	}
	sent := make(chan *notify.Digest, 3)
	send := func(_ context.Context, d *notify.Digest) { sent <- d }
	e.c.Digest = send
	e.check("2026-10-20 08:00")
	select {
	case d := <-sent:
		if !d.Daily || d.Written != 50 || len(d.Jobs) != 1 || d.Jobs[0].Failed != 1 || d.Jobs[0].LastErrorID != r.ID {
			t.Fatalf("%+v", d)
		}
		page, err := d.HTML("host")
		if err != nil || !strings.Contains(page, "تقرير النسخ اليومي") || strings.Contains(page, "<test>") || !strings.Contains(page, "&lt;test&gt;") || strings.Contains(page, "Lost connection") {
			t.Fatalf("%v %s", err, page)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing daily report")
	}
	e.c = e.checker()
	e.c.Digest = send
	e.check("2026-10-20 08:10")
	ch.Config["daily_ar"] = "false"
	if err := e.st.SaveChannel(&ch); err != nil {
		t.Fatal(err)
	}
	e.check("2026-10-21 08:01")
	select {
	case <-sent:
		t.Fatal("duplicate or disabled report")
	case <-time.After(50 * time.Millisecond):
	}
}

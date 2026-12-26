package runner

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/robfig/cron/v3"
	"golang.org/x/sys/windows"

	"dumpcat/internal/store"
)

// Hash only resource identities. Profile-local row IDs, login details, passwords,
// tokens, commands and encryption keys must never appear in kernel object names.
func desktopBackupID(job *store.Job, server *store.Server, route string, targets []*store.Storage) string {
	sorted := func(values []string) []string {
		v := append([]string(nil), values...)
		slices.Sort(v)
		return v
	}
	host, instance, _ := strings.Cut(strings.ToLower(strings.TrimSpace(server.Host)), "\\")
	switch host {
	case "localhost", "127.0.0.1", "::1", "[::1]", ".", "(local)":
		host = "localhost"
	}
	var destinations []string
	for _, target := range targets {
		cfg := target.Config
		var parts []string
		if target.Type == "local" {
			p := filepath.Clean(cfg["path"])
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
			parts = []string{"local", strings.ToLower(p)}
		} else {
			parts = []string{target.Type}
			for _, key := range []string{"host", "port", "endpoint", "provider", "account", "user", "bucket", "container", "prefix", "path", "drive_id", "root_folder_id", "url"} {
				parts = append(parts, cfg[key])
			}
			// Opaque OAuth/rclone destinations have no usable account ID.
			if strings.Join(parts[1:8], "") == "" {
				parts = append(parts, target.Name)
			}
		}
		b, _ := json.Marshal(parts)
		destinations = append(destinations, string(b))
	}
	b, _ := json.Marshal([]any{
		server.Engine, host, instance, server.Port, server.Socket, route,
		job.Method, job.DBMode, sorted(job.Databases), sorted(job.ExcludeTables), sorted(destinations),
		job.Encrypt, job.Options.CopyOnly, job.Options.IncludeUsers, job.Options.Routines, job.Options.Triggers, job.Options.Events,
	})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// A named, unsignalled event acts as a lease. The service (session zero)
// and user launchers can see it, but need only SYNCHRONIZE access. Windows
// atomically elects one creator and closes all its handles on process exit.
func desktopLease(id string) (func(), error) {
	sd, err := windows.SecurityDescriptorFromString("D:(A;;0x00100000;;;AU)")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	name, err := windows.UTF16PtrFromString("Global\\DumpCat.Backup." + id)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateEventEx(&sa, name, 0, windows.SYNCHRONIZE)
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return nil, ErrJobRunning
		}
		return nil, fmt.Errorf("تعذّر حجز مهمة النسخ على هذا الجهاز: %w", err)
	}
	return func() { windows.CloseHandle(h) }, nil
}

// For calendar jobs the next deadline identifies the current slot, even on
// late catch-up. Interval jobs have no shared epoch, so debounce for one
// interval minus a small allowance for the scheduler's whole-second ticks.
func desktopSlot(expr, typ string, now time.Time) (string, time.Time) {
	s, err := cron.ParseStandard(expr)
	if err != nil {
		return "", time.Time{}
	}
	until := s.Next(now)
	if until.IsZero() {
		return "", time.Time{}
	}
	boundary := until.Unix()
	if interval, ok := s.(cron.ConstantDelaySchedule); ok {
		boundary = 0
		until = until.Add(-min(time.Second, interval.Delay/4))
	}
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%s/%s/%d", typ, expr, boundary))), until
}

func reserveDesktopBackup(id, slot string, until time.Time) (func(bool), error) {
	release, err := desktopLease(id)
	if err != nil {
		return nil, err
	}
	if slot == "" {
		return func(bool) { release() }, nil
	}
	clear, err := desktopLease(id + "." + slot)
	if err != nil {
		release()
		return nil, err
	}
	return func(success bool) {
		if delay := time.Until(until); success && delay > 0 {
			time.AfterFunc(delay, clear)
		} else {
			clear()
		}
		release()
	}, nil
}

func (r *Runner) claimDesktopBackup(job *store.Job, typ, trigger string, now time.Time) (func(bool), error) {
	if os.Getenv("DUMPCAT_DESKTOP") != "1" {
		return nil, nil
	}
	sv, err := r.Store.GetServer(job.ServerID)
	if err != nil {
		return nil, err
	}
	var route string
	if sv.AgentID != nil {
		a, err := r.Store.GetAgent(*sv.AgentID)
		if err != nil {
			return nil, err
		}
		route = "agent:" + a.Name + "/" + a.Hostname
	} else if sv.WGPeerID != nil {
		p, err := r.Store.GetWGPeer(*sv.WGPeerID)
		if err != nil {
			return nil, err
		}
		route = "peer:" + p.PublicKey
	}
	var targets []*store.Storage
	for _, t := range job.Targets {
		st, err := r.Store.GetStorage(t.StorageID)
		if err != nil {
			// A broken target should not block the other healthy copies.
			st = &store.Storage{Type: "unavailable", Name: t.StorageName}
		}
		targets = append(targets, st)
	}
	var slot string
	var until time.Time
	if trigger == "schedule" {
		expr := job.Schedule
		if typ != store.TypeFull {
			expr = job.IncrSchedule
		}
		if tz := r.Store.GetSettings().Timezone; tz != "" {
			if loc, err := time.LoadLocation(tz); err == nil {
				now = now.In(loc)
			}
		}
		slot, until = desktopSlot(strings.TrimSpace(expr), typ, now)
	}
	return reserveDesktopBackup(desktopBackupID(job, sv, route, targets), slot, until)
}

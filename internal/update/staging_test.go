package update

import (
	"context"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestUpdateStagingFailure(t *testing.T) {
	srv := releaseServer(t, "1.1.0", []byte("new binary"), "")
	for _, mode := range []string{"online", "offline"} {
		for _, failure := range []string{"disk-full", "empty-snapshot", "blocked-directory"} {
			t.Run(mode+"/"+failure, func(t *testing.T) {
				e := newEnv(t, "1.0.0", srv.URL+"/rel")
				if failure == "blocked-directory" {
					if err := os.WriteFile(Dir(e.data), []byte("unrelated"), 0600); err != nil {
						t.Fatal(err)
					}
				} else if err := savePrevious(e.data, e.exe, "0.9.0"); err != nil {
					t.Fatal(err)
				}
				var partial string
				e.m.Snapshot = func(path string) error {
					partial = path
					if failure == "empty-snapshot" {
						return os.WriteFile(path, nil, 0600)
					}
					if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
						t.Fatal(err)
					}
					return syscall.ENOSPC
				}
				ctx := context.Background()
				if mode == "online" {
					e.m.runInstall(ctx, srv.URL+"/rel", false, "admin", 0)
					st := e.m.Status().State
					if st.Phase != "failed" || len(e.restarts) != 0 || e.drain.draining {
						t.Errorf("unsafe restart or blocked work after failed staging: %+v", st)
					}
					if failure == "disk-full" && !strings.Contains(st.Error, syscall.ENOSPC.Error()) {
						t.Error("snapshot error was lost")
					}
				} else {
					o := &Offline{Version: e.m.Version, DataDir: e.data, DBPath: e.db, Exe: e.exe, Snapshot: e.m.Snapshot}
					rel, err := o.Check(ctx, srv.URL+"/rel")
					if err != nil {
						t.Fatal(err)
					}
					if err := o.Install(ctx, rel, "admin", nil); err == nil {
						t.Error("offline install accepted a broken snapshot")
					}
				}
				if read(t, e.db) != "db v1" || read(t, e.exe) != "old binary" {
					t.Fatal("staging failure changed the installed files")
				}
				if _, err := os.Stat(NewPath(e.exe)); !os.IsNotExist(err) {
					t.Error("downloaded executable left behind")
				}
				if failure == "blocked-directory" {
					if read(t, Dir(e.data)) != "unrelated" {
						t.Fatal("overwrote blocking file")
					}
					return
				}
				if partial == "" {
					t.Fatal("snapshot was not attempted")
				}
				if _, err := os.Stat(partial); !os.IsNotExist(err) {
					t.Error("incomplete snapshot left behind")
				}
				if p, err := LoadPending(e.data); err != nil || p != nil || PreviousVersion(e.data) != "0.9.0" {
					t.Fatal("failed update invalidated rollback state")
				}
			})
		}
	}
}

func TestUpdateRollbackPair(t *testing.T) {
	e := newEnv(t, "2.6.0", "")
	if err := savePrevious(e.data, e.exe, "2.5.0"); err != nil {
		t.Fatal(err)
	}
	last := &Result{Kind: "update", Status: "success", FromVersion: "2.4.0", ToVersion: "2.6.0", Snapshot: e.db}
	if e.m.rollbackInfo(last).Available {
		t.Error("rollback accepted a different previous version")
	}
	last.FromVersion = "2.5.0"
	if !e.m.rollbackInfo(last).Available {
		t.Fatal("valid rollback rejected")
	}
	last.Snapshot = filepath.Join(e.data, "empty.db")
	if err := os.WriteFile(last.Snapshot, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if e.m.rollbackInfo(last).Available {
		t.Error("rollback accepted an empty snapshot")
	}
}

func TestUpdateProbeExactVersion(t *testing.T) {
	if !matchesProbeVersion("DumpCat 2.6.1\r\n", "2.6.1") || !matchesProbeVersion("DumpCat 2.6.1-dev", "2.6.1-dev") {
		t.Fatal("exact version rejected")
	}
	for _, out := range []string{"DumpCat 2.6.10", "DumpCat 12.6.1", "DumpCat 2.6.1-rc.1", "DumpCat 2.6.1+dev", "DumpCat 2.6.1\nextra", "Other 2.6.1"} {
		if matchesProbeVersion(out, "2.6.1") {
			t.Errorf("accepted wrong version output %q", out)
		}
	}
}

func TestUpdateAutoRechecksChannel(t *testing.T) {
	// A channel can switch between the scheduled check and the install fetch.
	pub, priv := newKey(t)
	bin := []byte("trial")
	tag := "2.6.1-rc.1"
	body := manifestFor(tag, bin)
	srv, hits := signedServer(t, tag, bin, body, Sign(priv, body))
	e := newEnv(t, "2.6.0", srv.URL+"/rel")
	e.m.PublicKeys = []ed25519.PublicKey{pub}
	e.m.runInstall(context.Background(), srv.URL+"/rel", false, AutoBy, 0)
	if hits.Load() != 1 || e.m.Status().State.Phase != "failed" || e.drain.draining || len(e.restarts) != 0 {
		t.Fatal("automatic install did not reject a newly advertised prerelease")
	}
	if _, err := os.Stat(NewPath(e.exe)); !os.IsNotExist(err) {
		t.Fatal("automatic prerelease was staged")
	}
}

package mssql

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"dumpcat/internal/store"
	"github.com/microsoft/go-mssqldb/msdsn"
)

func TestSQLCompatibility(t *testing.T) {
	svc := store.Server{Host: "127.0.0.1", Port: 1433, Username: "backup", Engine: store.EngineMSSQL}
	cfg, err := config(&svc, "master")
	if err != nil {
		t.Fatal(err)
	}
	v := LocalInstance{Host: svc.Host, Port: 1433, Major: 12, State: "listening", Name: "DB"}
	lookup := func(string) []LocalInstance { return []LocalInstance{v} }
	old := func(n int) error {
		return fmt.Errorf("TLS Handshake failed: tls: server selected unsupported protocol version %d", n)
	}
	for n, want := range map[int]uint16{301: tls.VersionTLS10, 302: tls.VersionTLS11} {
		next, ok := legacyConfig(&svc, cfg, old(n), lookup)
		if !ok || next.Encryption != msdsn.EncryptionRequired || next.TLSConfig.MinVersion != want || cfg.TLSConfig.MinVersion != tls.VersionTLS12 {
			t.Fatal("unsafe compatibility choice")
		}
	}
	reject := func(s store.Server, c msdsn.Config, e error) {
		t.Helper()
		if _, ok := legacyConfig(&s, c, e, lookup); ok {
			t.Fatal("unexpected compatibility retry")
		}
	}
	for _, e := range []error{nil, old(300), errors.New("SQL Server 18456"), errors.New("x509: certificate expired"), errors.New("TLS Handshake failed: EOF"), context.DeadlineExceeded} {
		reject(svc, cfg, e)
	}
	for _, mode := range []string{"required", "verify", "disabled"} {
		s := svc
		s.TLSMode = mode
		reject(s, cfg, old(301))
	}
	id := int64(9)
	for _, change := range []func(*store.Server){func(s *store.Server) { s.AgentID = &id }, func(s *store.Server) { s.WGPeerID = &id }, func(s *store.Server) { s.CACert = "custom" }, func(s *store.Server) { s.Host += "\\OTHER" }} {
		s := svc
		change(&s)
		reject(s, cfg, old(301))
	}
	remote := cfg
	remote.Host = "192.0.2.1"
	reject(svc, remote, old(301))
	v.Major = 16
	reject(svc, cfg, old(301))
	v.Major = 0
	reject(svc, cfg, old(301))
	v.Major = 12
	v.Port = 1555
	reject(svc, cfg, old(301))
	v.Port = 1433
	v.State = "stopped"
	reject(svc, cfg, old(301))
	d := loopbackDialer{"127.0.0.1:1433"}
	for _, target := range []string{"192.0.2.1:1433", "127.0.0.1:1434"} {
		if _, err := d.DialContext(context.Background(), "tcp", target); err == nil || err.Error() != "SQL_LOCAL_ROUTE_CHANGED" {
			t.Fatal("redirect")
		}
	}
}

func TestSQLWindowsAuth(t *testing.T) {
	s := store.Server{Engine: store.EngineMSSQL, Host: "192.0.2.1", Port: 1433, Username: "@windows", Password: "ignored"}
	if _, err := config(&s, "master"); err == nil {
		t.Fatal("nonlocal Windows login")
	}
	if runtime.GOOS != "windows" {
		return
	}
	for _, s.Host = range []string{".", "(local)", "localhost", "127.0.0.1", "::1"} {
		cfg, e := config(&s, "master")
		if e != nil || cfg.User != "" || cfg.Password != "" || cfg.Parameters["authenticator"] != "winsspi" {
			t.Fatal("wrong Windows provider", e)
		}
	}
	s.Host = "127.0.0.1"
	s.Username = ".\\localuser"
	c, e := config(&s, "master")
	machine, _ := os.Hostname()
	if e != nil || c.User != machine+"\\localuser" {
		t.Fatal("local account not qualified")
	}
}

// Only run against the dedicated, disposable SQL Express instance on the Windows test host.
func TestSQLWindowsIntegration(t *testing.T) {
	if os.Getenv("DUMPCAT_TEST_WINDOWS_SQL") != "1" {
		t.Skip("requires DCTEST instance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	srv := &store.Server{Engine: store.EngineMSSQL, Host: "127.0.0.1\\DCTEST", Username: "@windows"}
	db, compat, err := openSQL(ctx, srv, "master")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var auth, encrypted, version, name string
	err = db.QueryRowContext(ctx, "SELECT auth_scheme,encrypt_option,CONVERT(nvarchar(128),SERVERPROPERTY('ProductVersion')),CONVERT(nvarchar(128),SERVERPROPERTY('InstanceName')) FROM sys.dm_exec_connections WHERE session_id=@@SPID").Scan(&auth, &encrypted, &version, &name)
	if err != nil {
		t.Fatal(err)
	}
	if compat || !strings.EqualFold(name, "DCTEST") || !strings.EqualFold(encrypted, "TRUE") || (auth != "NTLM" && auth != "KERBEROS") {
		t.Fatalf("unexpected connection %s %s %s", name, auth, encrypted)
	}
	t.Logf("PASS Windows SQL Server %s auth=%s encrypted=%s", version, auth, encrypted)
}

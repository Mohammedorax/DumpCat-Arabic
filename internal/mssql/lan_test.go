package mssql

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"dumpcat/internal/store"
	"errors"
	"github.com/microsoft/go-mssqldb/msdsn"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLANPolicy(t *testing.T) {
	ctx := context.Background()
	lookup := func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		switch host {
		case "db.test":
			return []netip.Addr{netip.MustParseAddr("10.23.0.7")}, nil
		case "mixed.test":
			return []netip.Addr{netip.MustParseAddr("192.168.1.2"), netip.MustParseAddr("203.0.113.1")}, nil
		}
		return nil, errors.New("not found")
	}
	for _, v := range []string{"", "localhost", "127.0.0.1", "::1", "192.168.1.255", "::ffff:127.0.0.1", "169.254.169.254", "10.0.0.1:1433", "10.2.1.0/24", "database\\shop", "mixed.test", "invalid..test", "203.0.113.2", "fe80::1", "missing.test"} {
		if _, e := resolvePrivate(ctx, v, lookup); e == nil {
			t.Fatalf("unexpected address %s", v)
		}
	}
	for _, v := range []string{"10.23.0.7", "172.16.2.7", "192.168.1.1", "fd00::2", "db.test"} {
		if _, e := resolvePrivate(ctx, v, lookup); e != nil {
			t.Fatal(v, e)
		}
	}
	data := msdsn.BrowserData{"A": {"InstanceName": "SHOP", "tcp": "51441"}, "B": {"InstanceName": "DCTEST", "tcp": "1433"}, "C": {"InstanceName": "bad\\host", "tcp": "1444"}, "D": {"InstanceName": "BAD", "tcp": "0"}, "E": {"InstanceName": "MISSING"}, "F": {"InstanceName": "XXX", "tcp": "65536"}}
	list := advertised(data)
	if len(list) != 2 || list[0].Name != "DCTEST" || list[1].Port != 51441 {
		t.Fatal(list)
	}
	s := store.Server{Engine: store.EngineMSSQL, Host: "lan:db.test\\shop", Username: "dbuser", TLSMode: "verify"}
	fake := func(ctx context.Context, h string) (string, []LANInstance, error) {
		if h != "db.test" {
			t.Fatal("changed host")
		}
		return "10.23.0.7", list, nil
	}
	for _, port := range []int{51441, 52911} {
		list[1].Port = port
		cfg, err := lanConfig(ctx, &s, "master", fake)
		if err != nil || cfg.Host != "10.23.0.7" || cfg.Port != uint64(port) || cfg.TLSConfig.ServerName != "db.test" || cfg.TLSConfig.InsecureSkipVerify || cfg.TLSConfig.MinVersion < tls.VersionTLS12 {
			t.Fatal("wrong settings", err)
		}
	}
	list = list[:1]
	if _, e := lanConfig(ctx, &s, "master", fake); !errors.Is(e, errSelection) {
		t.Fatal("substituted wrong instance")
	}
	id := int64(1)
	for _, change := range []func(*store.Server){func(x *store.Server) { x.AgentID = &id }, func(x *store.Server) { x.WGPeerID = &id }, func(x *store.Server) { x.Username = "@windows" }, func(x *store.Server) { x.TLSMode = "disabled" }, func(x *store.Server) { x.Port = 1433 }} {
		x := s
		change(&x)
		if _, e := lanConfig(ctx, &x, "master", fake); !errors.Is(e, errPolicy) {
			t.Fatal("route permitted", e)
		}
	}
	d := lanDialer{"10.23.0.7:1433"}
	if _, e := d.DialContext(ctx, "tcp", "192.0.2.2:1433"); !errors.Is(e, errPolicy) {
		t.Fatal("redirect")
	}
}

// The CI host owns both the private interface and this disposable database.
// Its dedicated SQL login is generated in memory and has no server roles.
func TestLANIntegration(t *testing.T) {
	host := os.Getenv("DUMPCAT_TEST_LAN_HOST")
	if host == "" || os.Getenv("DUMPCAT_TEST_WINDOWS_SQL") != "1" {
		t.Skip("requires disposable DCTEST VM")
	}
	ip, e := netip.ParseAddr(host)
	if e != nil || !privateEndpoint(ip) {
		t.Fatal("expected private interface")
	}
	local, _ := net.InterfaceAddrs()
	owned := false
	for _, a := range local {
		if prefix, e := netip.ParsePrefix(a.String()); e == nil && prefix.Addr().Unmap() == ip {
			owned = true
		}
	}
	if !owned {
		t.Fatal("not the test VM")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin := &store.Server{Engine: store.EngineMSSQL, Host: "127.0.0.1\\DCTEST", Username: "@windows"}
	db, e := Open(ctx, admin, "")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var expected int
	var list []LANInstance
	for n := 0; n < 3; n++ {
		list, e = LANInstances(ctx, host)
		if e == nil {
			for _, v := range list {
				if strings.EqualFold(v.Name, "DCTEST") {
					expected = v.Port
					break
				}
			}
			if expected != 0 {
				break
			}
		}
		time.Sleep(time.Second)
	}
	if e != nil {
		t.Fatal(e)
	}
	if expected == 0 {
		t.Fatalf("DCTEST not advertised: %+v", list)
	}
	t.Logf("SQL Browser advertised DCTEST on port %d", expected)
	login := "dc_test_" + rand.Text()[:10]
	secret := "A5!a" + rand.Text()
	if _, e = db.ExecContext(ctx, "CREATE LOGIN "+QuoteName(login)+" WITH PASSWORD="+QuoteString(secret)); e != nil {
		t.Fatal("could not prepare temporary login", e)
	}
	defer db.ExecContext(context.Background(), "DROP LOGIN "+QuoteName(login))
	remote := &store.Server{Engine: store.EngineMSSQL, Host: LANPrefix + host + "\\DCTEST", Username: login, Password: secret, TLSMode: "required"}
	client, compat, e := openSQL(ctx, remote, "master")
	if e != nil {
		t.Fatal(e)
	}
	defer client.Close()
	var name, transport, auth string
	var actual int
	e = client.QueryRowContext(ctx, "SELECT CONVERT(nvarchar(128),SERVERPROPERTY('InstanceName')),CONVERT(nvarchar(40),CONNECTIONPROPERTY('net_transport')),CONVERT(nvarchar(40),CONNECTIONPROPERTY('auth_scheme')),CONVERT(int,CONNECTIONPROPERTY('local_tcp_port'))").Scan(&name, &transport, &auth, &actual)
	// CONNECTIONPROPERTY can expose a high TCP port as a signed 16-bit
	// smallint. Recover its unsigned value without accepting other negatives.
	if actual >= -32768 && actual < 0 {
		actual += 1 << 16
	}
	if e != nil || compat || !strings.EqualFold(name, "DCTEST") || transport != "TCP" || auth != "SQL" || actual != expected {
		t.Fatalf("wrong SQL target %q %q %q actual %d expected %d err=%v", name, transport, auth, actual, expected, e)
	}
	t.Log("PASS LAN SQL Browser matched DCTEST and actual TCP port")
	var encrypted string
	if e = db.QueryRowContext(ctx, "SELECT c.encrypt_option FROM sys.dm_exec_connections c JOIN sys.dm_exec_sessions s ON s.session_id=c.session_id WHERE s.login_name=@p1", login).Scan(&encrypted); e != nil || encrypted != "TRUE" {
		t.Fatal("encryption check", e)
	}
	t.Log("PASS LAN SQL login, instance identity, TCP port and encrypted session")
}

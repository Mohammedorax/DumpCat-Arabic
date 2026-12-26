package mssql

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"net"
	"strings"

	"dumpcat/internal/store"
	"github.com/microsoft/go-mssqldb/msdsn"
)

// Compatibility never changes the OS policy, turns off encryption, follows
// a redirect, or reuses a weaker configuration for other servers.
type loopbackDialer struct{ target string }

func (d loopbackDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() || addr != d.target || (network != "tcp" && network != "tcp4" && network != "tcp6") {
		return nil, errors.New("SQL_LOCAL_ROUTE_CHANGED")
	}
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}

func legacyVersion(err error) uint16 {
	if err == nil {
		return 0
	}
	// Match only the Go TLS peer-version error, not arbitrary handshake,
	// credential, certificate, timeout or network errors.
	switch err.Error() {
	case "TLS Handshake failed: tls: server selected unsupported protocol version 301":
		return tls.VersionTLS10
	case "TLS Handshake failed: tls: server selected unsupported protocol version 302":
		return tls.VersionTLS11
	}
	return 0
}

func legacyConfig(s *store.Server, cfg msdsn.Config, err error, lookup func(string) []LocalInstance) (msdsn.Config, bool) {
	min := legacyVersion(err)
	if min == 0 || s.TLSMode != "" || s.Tunneled() || s.Socket != "" || strings.TrimSpace(s.CACert) != "" ||
		cfg.Instance != "" || cfg.Port == 0 || (cfg.Host != "127.0.0.1" && cfg.Host != "::1") ||
		cfg.Encryption != msdsn.EncryptionRequired || cfg.TLSConfig == nil || cfg.TLSConfig.MinVersion != tls.VersionTLS12 {
		return cfg, false
	}
	_, instance := splitInstance(s.Host)
	for _, v := range lookup(instance) {
		if v.State != "listening" || v.Major < 10 || v.Major > 12 || v.Host != cfg.Host || uint64(v.Port) != cfg.Port ||
			(instance != "" && !strings.EqualFold(instance, v.Name)) {
			continue
		}
		cfg.TLSConfig = cfg.TLSConfig.Clone()
		cfg.TLSConfig.MinVersion = min
		return cfg, true
	}
	return cfg, false
}

func openSQL(ctx context.Context, s *store.Server, database string) (*sql.DB, bool, error) {
	if database == "" {
		database = "master"
	}
	if strings.HasPrefix(s.Host, LANPrefix) {
		cfg, e := lanConfig(ctx, s, database, browseLAN)
		if e != nil {
			return nil, false, e
		}
		db, e := ping(ctx, cfg)
		return db, false, e
	}
	cfg, err := config(s, database)
	if err != nil {
		return nil, false, err
	}
	db, err := ping(ctx, cfg)
	if err == nil || ctx.Err() != nil {
		return db, false, err
	}
	if next, ok := legacyConfig(s, cfg, err, localInstances); ok {
		db, err = ping(ctx, next)
		return db, true, err
	}
	return nil, false, err
}

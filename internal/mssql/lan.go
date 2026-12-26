package mssql

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"dumpcat/internal/store"
	mssqldb "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/msdsn"
)

// LANPrefix distinguishes an explicitly selected SQL Browser instance from
// manual SQL targets and from the local registry. No port is persisted.
const LANPrefix = "lan:"
const browserProtocol = "dumpcat-sql-picker"

var (
	errHost       = errors.New("SQL_LAN_HOST")
	errBrowser    = errors.New("SQL_LAN_BROWSER")
	errSelection  = errors.New("SQL_LAN_INSTANCE")
	errPolicy     = errors.New("SQL_LAN_POLICY")
	validLabel    = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_-]{0,62}$")
	validInstance = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_$]{0,15}$")
)

type LANInstance struct {
	Name string `json:"name"`
	Port int    `json:"port"`
}

func privateEndpoint(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsPrivate() || a.Zone() != "" {
		return false
	}
	if a.Is4() {
		b := a.As4()
		return b[3] != 255 && b[3] != 0
	}
	return true
}

func resolvePrivate(ctx context.Context, host string, lookup func(context.Context, string, string) ([]netip.Addr, error)) (string, error) {
	if ip, e := netip.ParseAddr(host); e == nil {
		if privateEndpoint(ip) {
			return ip.Unmap().String(), nil
		}
		return "", errHost
	}
	if len(host) > 253 || strings.EqualFold(host, "localhost") || strings.Trim(host, "0123456789.") == "" {
		return "", errHost
	}
	for _, label := range strings.Split(host, ".") {
		if !validLabel.MatchString(label) || strings.HasSuffix(label, "-") {
			return "", errHost
		}
	}
	addrs, err := lookup(ctx, "ip", host)
	if err != nil || len(addrs) == 0 {
		return "", errors.New("SQL_LAN_DNS")
	}
	// Reject mixed public/private answers. Pin one address through lookup and login.
	ip := addrs[0].Unmap()
	for _, a := range addrs {
		if !privateEndpoint(a) {
			return "", errHost
		}
		if ip.Is6() && a.Unmap().Is4() {
			ip = a.Unmap()
		}
	}
	return ip.String(), nil
}

func advertised(data msdsn.BrowserData) []LANInstance {
	list := []LANInstance{}
	for _, row := range data {
		name := row["InstanceName"]
		port, e := strconv.ParseUint(row["tcp"], 10, 16)
		if !validInstance.MatchString(name) || e != nil || port == 0 {
			continue
		}
		list = append(list, LANInstance{name, int(port)})
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToUpper(list[i].Name) < strings.ToUpper(list[j].Name) })
	return list
}

// Use the driver's own SQL Browser client. This metadata-only protocol stops
// before the SQL handshake and never receives an application login.
type instancePicker struct{}

func init()                                           { msdsn.ProtocolDialers[browserProtocol] = instancePicker{} }
func (instancePicker) CallBrowser(*msdsn.Config) bool { return true }
func (instancePicker) ParseBrowserData(data msdsn.BrowserData, c *msdsn.Config) error {
	if dst, ok := c.ProtocolParameters[browserProtocol].(*[]LANInstance); ok {
		*dst = advertised(data)
	}
	return errBrowser
}
func (instancePicker) DialConnection(context.Context, *msdsn.Config) (net.Conn, error) {
	return nil, errBrowser
}

func browseLAN(ctx context.Context, host string) (string, []LANInstance, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	ip, e := resolvePrivate(ctx, host, net.DefaultResolver.LookupNetIP)
	if e != nil {
		return "", nil, e
	}
	var list []LANInstance
	cfg := msdsn.Config{Host: ip, Protocols: []string{browserProtocol}, ProtocolParameters: map[string]interface{}{browserProtocol: &list}, BrowserMessage: msdsn.BrowserAllInstances, DialTimeout: 3 * time.Second}
	_, _ = mssqldb.NewConnectorConfig(cfg).Connect(ctx)
	if len(list) == 0 {
		return "", nil, errBrowser
	}
	return ip, list, nil
}

func LANInstances(ctx context.Context, host string) ([]LANInstance, error) {
	_, list, e := browseLAN(ctx, strings.TrimSpace(host))
	return list, e
}

type lanDialer struct{ target string }

func (d lanDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if addr != d.target || (network != "tcp" && network != "tcp4" && network != "tcp6") {
		return nil, errPolicy
	}
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}

// Re-read the advertised TCP port every time the engine opens a pool. Keep
// the original DNS name for certificate validation, ignoring advertised aliases.
func lanConfig(ctx context.Context, s *store.Server, database string, browse func(context.Context, string) (string, []LANInstance, error)) (msdsn.Config, error) {
	var empty msdsn.Config
	host, name := splitInstance(strings.TrimPrefix(s.Host, LANPrefix))
	if s.Tunneled() || s.Port != 0 || s.Socket != "" || !validInstance.MatchString(name) || s.Username == "@windows" || s.Username == "" || strings.Contains(s.Username, "\\") || (s.TLSMode != "verify" && s.TLSMode != "required" && s.TLSMode != "") {
		return empty, errPolicy
	}
	ip, list, err := browse(ctx, host)
	if err != nil {
		return empty, err
	}
	addr, e := netip.ParseAddr(ip)
	if e != nil || !privateEndpoint(addr) {
		return empty, errHost
	}
	for _, v := range list {
		if !strings.EqualFold(v.Name, name) {
			continue
		}
		copy := *s
		copy.Host, copy.Port = ip, v.Port
		cfg, e := config(&copy, database)
		if e != nil {
			return empty, e
		}
		cfg.TLSConfig.ServerName = host
		cfg.HostInCertificateProvided = true
		if cfg.ProtocolParameters == nil {
			cfg.ProtocolParameters = map[string]interface{}{}
		}
		cfg.ProtocolParameters[browserProtocol] = true
		return cfg, nil
	}
	return empty, errSelection
}

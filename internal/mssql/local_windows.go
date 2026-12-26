package mssql

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"net"
	"sort"
	"strconv"
	"strings"
)

const sqlRoot = "SOFTWARE\\Microsoft\\Microsoft SQL Server\\"

func stopped(name string) bool {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false
	}
	defer windows.CloseServiceHandle(h)
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	sh, err := windows.OpenService(h, ptr, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false
	}
	service := mgr.Service{Name: name, Handle: sh}
	defer service.Close()
	state, err := service.Query()
	return err == nil && state.State == svc.Stopped
}

func tcpBindings(tcp registry.Key) []binding {
	var out []binding
	read := func(key registry.Key, host string) {
		dyn, _, _ := key.GetStringValue("TcpDynamicPorts")
		fixed, _, _ := key.GetStringValue("TcpPort")
		out = append(out, binding{host, dyn, fixed})
	}
	listen, _, err := tcp.GetIntegerValue("ListenOnAllIPs")
	if err != nil || listen != 0 {
		all, e := registry.OpenKey(tcp, "IPAll", registry.QUERY_VALUE)
		if e == nil {
			defer all.Close()
			read(all, "127.0.0.1")
			read(all, "::1")
		}
		return out
	}
	local := map[string]bool{"127.0.0.1": true, "::1": true}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ip, _, e := net.ParseCIDR(a.String()); e == nil {
			local[ip.String()] = true
		}
	}
	names, _ := tcp.ReadSubKeyNames(-1)
	for _, name := range names {
		if !strings.HasPrefix(name, "IP") || name == "IPAll" {
			continue
		}
		key, e := registry.OpenKey(tcp, name, registry.QUERY_VALUE)
		if e != nil {
			continue
		}
		enabled, _, _ := key.GetIntegerValue("Enabled")
		active, _, ea := key.GetIntegerValue("Active")
		addr, _, _ := key.GetStringValue("IpAddress")
		ip := net.ParseIP(addr)
		if enabled != 0 && (ea != nil || active != 0) && ip != nil && local[ip.String()] {
			read(key, ip.String())
		}
		key.Close()
	}
	sort.SliceStable(out, func(i, j int) bool {
		return net.ParseIP(out[i].host).IsLoopback() && !net.ParseIP(out[j].host).IsLoopback()
	})
	return out
}

func readInstance(name, id string, view uint32) LocalInstance {
	v := LocalInstance{Name: name, Service: "MSSQL$" + name, Host: "127.0.0.1"}
	if strings.EqualFold(name, "MSSQLSERVER") {
		v.Service = "MSSQLSERVER"
	}
	if stopped(v.Service) {
		v.State = "stopped"
		return v
	}
	if setup, e := registry.OpenKey(registry.LOCAL_MACHINE, sqlRoot+id+"\\Setup", registry.QUERY_VALUE|view); e == nil {
		version, _, _ := setup.GetStringValue("Version")
		setup.Close()
		major, _, _ := strings.Cut(version, ".")
		v.Major, _ = strconv.Atoi(major)
	}
	tcp, e := registry.OpenKey(registry.LOCAL_MACHINE, sqlRoot+id+"\\MSSQLServer\\SuperSocketNetLib\\Tcp", registry.READ|view)
	if e != nil {
		v.State = "unknown"
		return v
	}
	defer tcp.Close()
	if on, _, e := tcp.GetIntegerValue("Enabled"); e == nil && on == 0 {
		v.State = "disabled"
		return v
	}
	return selectBinding(v, tcpBindings(tcp), localTCP)
}

// LocalInstances reads both registry views. Values come only from machine SQL keys.
func LocalInstances() []LocalInstance { return localInstances("") }

func localInstances(only string) []LocalInstance {
	out := []LocalInstance{}
	seen := map[string]bool{}
	for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		k, e := registry.OpenKey(registry.LOCAL_MACHINE, sqlRoot+"Instance Names\\SQL", registry.QUERY_VALUE|view)
		if e != nil {
			continue
		}
		names, _ := k.ReadValueNames(-1)
		for _, n := range names {
			if only != "" && !strings.EqualFold(n, only) {
				continue
			}
			id, _, err := k.GetStringValue(n)
			if err != nil || id == "" || n == "" || strings.ContainsAny(id+n, "\\/") || seen[strings.ToUpper(n)] {
				continue
			}
			seen[strings.ToUpper(n)] = true
			out = append(out, readInstance(n, id, view))
		}
		k.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

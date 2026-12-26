package mssql

import (
	"net"
	"strconv"
	"strings"
	"time"
)

// LocalInstance describes a Windows SQL Database Engine, never a remote host.
type LocalInstance struct {
	Name    string `json:"name"`
	Service string `json:"service"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Dynamic bool   `json:"dynamic"`
	Major   int    `json:"major,omitempty"`
	State   string `json:"state"`
}

type binding struct{ host, dynamic, fixed string }

func candidates(b binding) []LocalInstance {
	var out []LocalInstance
	seen := map[int]bool{}
	for i, values := range []string{b.dynamic, b.fixed} {
		for _, v := range strings.Split(values, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err == nil && n > 0 && n <= 65535 && !seen[n] {
				seen[n] = true
				out = append(out, LocalInstance{Host: b.host, Port: n, Dynamic: i == 0})
			}
		}
	}
	return out
}

// Only try ports explicitly configured on local addresses for this instance.
// No SQL credentials are used. TCP reachability is not a login test.
func selectBinding(base LocalInstance, bindings []binding, reachable func(string, int) bool) LocalInstance {
	if base.State != "" {
		return base
	}
	base.State = "unknown"
	count := 0
	for _, b := range bindings {
		for _, c := range candidates(b) {
			if count == 0 {
				base.Host, base.Port, base.Dynamic = c.Host, c.Port, c.Dynamic
				base.State = "closed"
			}
			count++
			if count > 12 {
				return base
			}
			if reachable(c.Host, c.Port) {
				base.Host, base.Port, base.Dynamic, base.State = c.Host, c.Port, c.Dynamic, "listening"
				return base
			}
		}
	}
	return base
}

func localTCP(host string, port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 350*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func instancePort(instances []LocalInstance, host, name string) int {
	for _, v := range instances {
		if strings.EqualFold(v.Name, name) && v.Host == host && v.State == "listening" {
			return v.Port
		}
	}
	return 0
}

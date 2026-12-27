package peer

import (
	"net/netip"
	"net/url"
	"sort"
	"strings"
)

// Nearby only reads announcements already cached by the local transport.
// An advertised device is untrusted until both users compare its full ID.
func (e *Engine) Nearby() ([]string, error) {
	var entries map[string][]string
	if err := e.call("GET", "system/discovery", nil, &entries); err != nil {
		return nil, err
	}
	ids := []string{}
	for id, addresses := range entries {
		if !validID(id) || id == e.id {
			continue
		}
		for _, address := range addresses {
			if !strings.Contains(address, "://") {
				address = "tcp://" + address
			}
			u, err := url.Parse(address)
			if err != nil || !(strings.HasPrefix(u.Scheme,"tcp") || strings.HasPrefix(u.Scheme,"quic")) {
				continue
			}
			ip, err := netip.ParseAddr(u.Hostname())
			if err == nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast()) {
				ids = append(ids, id)
				break
			}
		}
		if len(ids) >= 64 { break }
	}
	sort.Strings(ids)
	return ids, nil
}

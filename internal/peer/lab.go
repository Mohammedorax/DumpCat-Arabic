package peer

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
)

// StartLab uses only the fixed, isolated point-to-point test network. It is
// not exposed by the API. Never enable discovery, UPnP or a public relay here.
func StartLab(ctx context.Context, root, address, otherAddress string) (*Engine, error) {
	if !(address == "10.10.0.1" && otherAddress == "10.10.0.2" || address == "10.10.0.2" && otherAddress == "10.10.0.1") {
		return nil, errors.New("invalid lab address")
	}
	exe, err := executable()
	if err != nil {
		return nil, err
	}
	return start(ctx, root, exe, "tcp://"+address+":22000", "tcp://"+otherAddress+":22000")
}

func labConfig(path, listen string) error {
	buf, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s := regexp.MustCompile("<listenAddress>[^<]*</listenAddress>").ReplaceAllString(string(buf), "")
	s = strings.Replace(s, "<options>", "<options><listenAddress>"+listen+"</listenAddress>", 1)
	for _, k := range []string{"globalAnnounceEnabled", "localAnnounceEnabled", "relaysEnabled", "natEnabled", "crashReportingEnabled"} {
		s = strings.ReplaceAll(s, "<"+k+">true</"+k+">", "<"+k+">false</"+k+">")
	}
	return os.WriteFile(path, []byte(s), 0600)
}

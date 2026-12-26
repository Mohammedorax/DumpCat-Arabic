package peer

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var idPattern = regexp.MustCompile("^[A-Z2-7]{7}(-[A-Z2-7]{7}){7}$")

func validID(s string) bool { return idPattern.MatchString(s) }
func (e *Engine) peerID(s string) (string, error) {
	id := strings.ToUpper(strings.TrimSpace(s))
	if !validID(id) || id == e.id {
		return "", errors.New("معرّف الجهاز غير صالح أو يخص هذا الجهاز")
	}
	return id, nil
}

func folderID(from, to string) string {
	return fmt.Sprintf("dc-%x", sha256.Sum256([]byte(from+":"+to)))[:35]
}

type object = map[string]any

func overlaps(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err == nil && (rel == "." || filepath.IsLocal(rel)) {
			return true
		}
	}
	return false
}

func (e *Engine) Pair(id, name, sendDir, receiveDir string) error {
	id, err := e.peerID(id)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = id[:7]
	}
	if !filepath.IsAbs(sendDir) || !filepath.IsAbs(receiveDir) || overlaps(sendDir, receiveDir) {
		return errors.New("يجب فصل مجلدي الاستقبال والإرسال")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, dir := range []*string{&sendDir, &receiveDir} {
		if err = os.MkdirAll(*dir, 0700); err != nil {
			return err
		}
		// Check links explicitly. Windows can expand a short TEMP path such as
		// RUNNER~1 without traversing a link. Use the expanded path for overlap.
		for at := filepath.Clean(*dir); ; at = filepath.Dir(at) {
			st, er := os.Lstat(at)
			if er != nil {
				return er
			}
			if st.Mode()&os.ModeSymlink != 0 {
				return errors.New("لا يسمح بروابط المجلدات في مسار النقل")
			}
			if at == filepath.Dir(at) {
				break
			}
		}
		*dir, err = filepath.EvalSymlinks(*dir)
		if err != nil {
			return err
		}
	}
	if overlaps(sendDir, receiveDir) {
		return errors.New("يجب فصل مجلدي الاستقبال والإرسال")
	}
	var cfg object
	if err = e.call("GET", "config", nil, &cfg); err != nil {
		return err
	}
	defaults, _ := cfg["defaults"].(object)
	folder, _ := defaults["folder"].(object)
	device, _ := defaults["device"].(object)
	if folder == nil || device == nil {
		return errors.New("invalid Syncthing configuration defaults")
	}
	devices, _ := cfg["devices"].([]any)
	folders, _ := cfg["folders"].([]any)
	peer := maps.Clone(device)
	peer["deviceID"] = id
	peer["addresses"] = []string{"dynamic"}
	if e.remote != "" {
		peer["addresses"] = []string{e.remote}
	}
	peer["name"] = name
	peer["introducer"] = false
	peer["autoAcceptFolders"] = false
	found := false
	for _, entry := range devices {
		d := entry.(object)
		if d["deviceID"] == id {
			found = true
			d["name"] = name
			d["addresses"] = peer["addresses"]
			d["introducer"] = false
			d["autoAcceptFolders"] = false
		}
	}
	if !found {
		devices = append(devices, peer)
	}
	for _, p := range []struct{ fid, path, kind string }{
		{folderID(e.id, id), sendDir, "sendonly"},
		{folderID(id, e.id), receiveDir, "receiveonly"},
	} {
		f := maps.Clone(folder)
		exists := false
		for _, entry := range folders {
			old := entry.(object)
			path, _ := old["path"].(string)
			if old["id"] == p.fid {
				if !strings.EqualFold(filepath.Clean(path), filepath.Clean(p.path)) {
					return errors.New("مسار الجهاز تغيّر. ألغِ الاقتران أولًا")
				}
				exists = true
				f = old
			} else if overlaps(path, p.path) {
				return errors.New("مسار النقل مستخدم لجهاز آخر")
			}
		}
		f["id"] = p.fid
		f["label"] = p.fid
		f["path"] = p.path
		f["type"] = p.kind
		f["devices"] = []object{{"deviceID": e.id}, {"deviceID": id}}
		f["fsWatcherEnabled"] = true
		f["fsWatcherDelayS"] = 1
		f["rescanIntervalS"] = 120
		f["ignorePerms"] = true
		if !exists {
			folders = append(folders, f)
		}
	}
	cfg["devices"] = devices
	cfg["folders"] = folders
	return e.call("PUT", "config", cfg, nil)
}

func (e *Engine) Remove(id string) error {
	id, err := e.peerID(id)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var cfg object
	if err = e.call("GET", "config", nil, &cfg); err != nil {
		return err
	}
	devices, _ := cfg["devices"].([]any)
	folders, _ := cfg["folders"].([]any)
	cfg["devices"] = slices.DeleteFunc(devices, func(a any) bool { return a.(object)["deviceID"] == id })
	cfg["folders"] = slices.DeleteFunc(folders, func(a any) bool {
		key := a.(object)["id"]
		return key == folderID(id, e.id) || key == folderID(e.id, id)
	})
	return e.call("PUT", "config", cfg, nil)
}

func (e *Engine) Status(id string) (bool, string, error) {
	id, err := e.peerID(id)
	if err != nil {
		return false, "", err
	}
	var s struct {
		Connections map[string]struct {
			Connected bool
			Type      string
		}
	}
	if err = e.call("GET", "system/connections", nil, &s); err != nil {
		return false, "", err
	}
	peer := s.Connections[id]
	return peer.Connected, peer.Type, nil
}

func (e *Engine) Limits(upKB, downKB int) error {
	if upKB < 0 || downKB < 0 || upKB > 100000000 || downKB > 100000000 {
		return errors.New("حد السرعة غير صالح")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.call("PATCH", "config/options", object{"maxSendKbps": upKB, "maxRecvKbps": downKB, "limitBandwidthInLan": true}, nil)
}

func (e *Engine) Pause(id string, paused bool) error {
	id, err := e.peerID(id)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.call("PATCH", "config/folders/"+folderID(e.id, id), object{"paused": paused}, nil)
}

func (e *Engine) Scan(id string) error {
	id, err := e.peerID(id)
	if err != nil {
		return err
	}
	return e.call("POST", "db/scan?folder="+folderID(e.id, id), nil, nil)
}

func (e *Engine) Progress(id string) (done, total int64, err error) {
	id, err = e.peerID(id)
	if err != nil {
		return
	}
	var s struct{ GlobalBytes, NeedBytes int64 }
	err = e.call("GET", "db/completion?device="+id+"&folder="+folderID(e.id, id), nil, &s)
	return max(0, s.GlobalBytes-s.NeedBytes), s.GlobalBytes, err
}

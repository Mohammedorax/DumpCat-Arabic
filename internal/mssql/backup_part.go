package mssql

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// The checkpoint contains no connection information. It is private to this run.
// Reusing a verified BAK must also reuse its counts and content signature:
// the live database may have changed while the application was down.
type backupPart struct {
	Database, Name, Directory, Kind, Base, GUID, SHA256 string
	Size                                                int64
	Rows                                                map[string]int64
	Signature                                           string
}

var ownedPart = regexp.MustCompile(`^dumpcat-[0-9a-f]{12}-[^\\/:\x00]+\.bak$`)

func resumePart(encoded, database, dir, kind, base string) (*backupPart, error) {
	var v backupPart
	if err := json.Unmarshal([]byte(encoded), &v); err != nil {
		return nil, err
	}
	if v.Database != database || v.Directory != dir || v.Kind != kind || v.Base != base || v.Size <= 0 || len(v.SHA256) != 64 || v.GUID == "" || !ownedPart.MatchString(v.Name) {
		return nil, errors.New("نقطة الاستئناف لا تطابق القاعدة أو المجلد أو سلسلة النسخ. بقي ملف BAK للمراجعة")
	}
	return &v, nil
}

func (p *backupPart) matches(h *Header) bool {
	return h != nil && h.Database == p.Database && h.Type == p.Kind && !h.Damaged && strings.EqualFold(h.BackupSetGUID, p.GUID)
}

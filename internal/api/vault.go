package api

import (
	"dumpcat/internal/vault"
	"net"
	"net/http"
	"rsc.io/qr"
)

func (s *Server) vaultHandler(w http.ResponseWriter, r *http.Request) error {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if s.Vault == nil || !net.ParseIP(host).IsLoopback() {
		return errf(403, "هذه الميزة متاحة في تطبيق سطح المكتب المحلي فقط")
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "GET" {
		if r.URL.Path == "/api/vault/qr" {
			id := s.Vault.DeviceID()
			if id == "" {
				return badRequest("شغّل النقل أولًا")
			}
			q, e := qr.Encode(id, qr.M)
			if e != nil {
				return e
			}
			w.Header().Set("Content-Type", "image/png")
			_, e = w.Write(q.PNG())
			return e
		}
		return ok(w, s.Vault.Snapshot())
	}
	var v vault.Request
	if err := readJSON(r, &v); err != nil {
		return err
	}
	result, err := s.Vault.Do(v)
	if err != nil {
		return badRequest("%s", err)
	}
	if v.Action != "list" && v.Action != "check_invite" && v.Action != "nearby" {
		s.audit(r, "vault."+v.Action, v.ID, "")
	}
	return ok(w, result)
}

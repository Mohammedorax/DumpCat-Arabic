package api

import (
	"encoding/base64"
	"net/http"
	"strconv"

	"dumpcat/internal/notify"
	"rsc.io/qr"
)

// Generate locally. No topic in a URL, third-party QR request, list or audit detail.
func (s *Server) ntfyPair(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.ID < 0 {
		return badRequest("معرّف القناة غير صالح")
	}
	var topic string
	if in.ID == 0 {
		topic = notify.NewPhoneTopic()
	} else {
		c, err := s.Store.GetChannel(in.ID)
		if err != nil {
			return err
		}
		if c.Type != "ntfy" {
			return badRequest("اختر قناة ntfy")
		}
		topic = c.Config["topic"]
		s.audit(r, "ntfy_pair", "channel:"+strconv.FormatInt(in.ID, 10), "")
	}
	link, err := notify.PhoneLink(topic)
	if err != nil {
		return badRequest("%v", err)
	}
	code, err := qr.Encode(link, qr.M)
	if err != nil {
		return err
	}
	code.Scale = 6
	return ok(w, map[string]string{
		"topic": topic,
		"qr":    "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()),
	})
}

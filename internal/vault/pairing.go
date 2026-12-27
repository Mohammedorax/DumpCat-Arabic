package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
)

var brokerHost = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,61}[a-z0-9]\.[a-z0-9][a-z0-9-]{0,61}[a-z0-9]\.workers\.dev$`)
var six = regexp.MustCompile(`^[0-9]{6}$`)
var ticket = regexp.MustCompile(`^[0-9a-f-]{36}$`)

type pairing struct {
	Code string `json:"code,omitempty"`
	Token string `json:"token,omitempty"`
	ID string `json:"id,omitempty"`
	Pending bool `json:"pending,omitempty"`
}

// A code only exchanges public device IDs. It never grants trust or file access.
func (m *Manager) exchange(r Request) (any, error) {
	m.mu.Lock()
	e, own := m.engine, m.ID
	m.mu.Unlock()
	if e == nil || !validDevice.MatchString(own) {
		return nil, errors.New("فعّل النقل على الجهازين أولًا")
	}
	if r.Action == "nearby" {
		return e.Nearby()
	}
	host := m.st.GetSettings().PairWorker
	if !brokerHost.MatchString(host) {
		return nil, errors.New("حدّد اسم مضيف خدمة الربط في إعدادات الأداء والاتصال")
	}
	action := map[string]string{"invite":"new", "redeem":"join", "check_invite":"poll"}[r.Action]
	if action == "" || action != "new" && !six.MatchString(r.Code) || action == "poll" && !ticket.MatchString(r.Token) {
		return nil, errors.New("تحقق من رمز الربط المؤقت")
	}
	b, err := json.Marshal(map[string]string{"id":own,"action":action,"code":r.Code,"token":r.Token})
	if err != nil || len(b)>512 { return nil, errors.New("بيانات الربط غير صالحة") }
	ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", "https://"+host+"/pair", bytes.NewReader(b))
	if err != nil {return nil, err}
	req.Header.Set("Content-Type","application/json")
	client := &http.Client{CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
	resp, err := client.Do(req)
	if err != nil {return nil, errors.New("تعذر الوصول لخدمة الاقتران. يمكنك استخدام المعرّف الكامل")}
	defer resp.Body.Close()
	if resp.StatusCode == 429 {return nil,errors.New("محاولات كثيرة. انتظر دقيقة ثم أعد المحاولة")}
	var result pairing
	if resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body,1024)).Decode(&result)==nil {
		switch {
		case action=="new" && six.MatchString(result.Code) && ticket.MatchString(result.Token):
			return pairing{Code:result.Code, Token:result.Token},nil
		case action=="poll" && result.Pending:
			return pairing{Pending:true},nil
		case action!="new" && validDevice.MatchString(result.ID) && result.ID!=own:
			return pairing{ID:result.ID},nil
		}
	}
	return nil, errors.New("الرمز غير صالح أو منتهي أو مستخدم. أنشئ رمزًا جديدًا")
}

func ValidWorker(host string) bool {
	return host=="" || brokerHost.MatchString(host)
}

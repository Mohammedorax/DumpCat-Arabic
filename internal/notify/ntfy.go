package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"

	"dumpcat/internal/storage"
	"dumpcat/internal/store"
)

// Anonymous ntfy.sh topics are public capabilities. Never include a host,
// path, job name, raw error or any other free-form event field in a push.
var phoneTopic = regexp.MustCompile(`^oraxbak-[a-f0-9]{32}$`)

func NewPhoneTopic() string {
	var b [16]byte
	rand.Read(b[:])
	return "oraxbak-" + hex.EncodeToString(b[:])
}

func PhoneLink(topic string) (string, error) {
	if !phoneTopic.MatchString(topic) {
		return "", errors.New("معرّف القناة غير صالح. أنشئ رمز ربط جديدًا")
	}
	return "ntfy://ntfy.sh/" + topic, nil
}

type phoneRule struct {
	key, label, priority string
}

// Zero means off. Keep the UI, validation and delivery defaults together.
var phoneRules = []phoneRule{
	{"backup_failed", "فشل نسخ قاعدة البيانات", "5"},
	{"backup_recovered", "عاد نسخ قاعدة البيانات للعمل", "3"},
	{"backup_partial", "اكتمل نسخ قاعدة البيانات جزئيًا", "4"},
	{"restore_failed", "فشلت استعادة قاعدة البيانات", "5"},
	{"verify_failed", "فشل التحقق من النسخة", "5"},
	{"drill_failed", "فشل اختبار الاستعادة", "5"},
	{"files_failed", "فشل نسخ الملفات", "5"},
	{"file_restore_failed", "فشلت استعادة الملفات", "5"},
	{"transfer_failed", "تعذّر إرسال النسخة إلى الجهاز الآخر", "4"},
	{"low_disk_failed", "مساحة التخزين منخفضة", "4"},
	{"stale_failed", "تأخر النسخ الاحتياطي", "4"},
	{"binlog_failed", "فشلت أرشفة السجل", "4"},
	{"binlog_lag_failed", "تأخرت أرشفة السجل", "4"},
	{"update_failed", "فشل تحديث البرنامج", "3"},
	{"low_disk_recovered", "عادت مساحة التخزين إلى مستوى آمن", "3"},
	{"stale_recovered", "انتظم النسخ الاحتياطي مجددًا", "3"},
	{"binlog_lag_recovered", "انتظمت أرشفة السجل مجددًا", "3"},
	{"backup_success", "اكتمل نسخ قاعدة البيانات", "0"},
	{"restore_success", "اكتملت استعادة قاعدة البيانات", "3"},
	{"drill_success", "نجح اختبار الاستعادة", "0"},
	{"files_success", "اكتمل نسخ الملفات", "0"},
	{"file_restore_success", "اكتملت استعادة الملفات", "3"},
	{"transfer_success", "أكّد الجهاز الآخر استلام النسخة", "3"},
	{"receive_success", "اكتمل استلام النسخة والتحقق منها", "3"},
	{"update_success", "اكتمل تحديث البرنامج", "0"},
	{"daily_ar", "ملخص آخر ٢٤ ساعة", "0"},
	{"digest", "الملخص الأسبوعي", "0"},
}

func phoneType() TypeDef {
	options := []storage.Option{
		{Value: "0", Label: "متوقف"}, {Value: "1", Label: "دنيا"},
		{Value: "2", Label: "منخفضة"}, {Value: "3", Label: "عادية"},
		{Value: "4", Label: "مرتفعة"}, {Value: "5", Label: "عاجلة"},
	}
	fields := []Field{{Key: "topic", Type: "password", Label: "معرّف القناة", Secret: true, Required: true}}
	for _, rule := range phoneRules {
		fields = append(fields, Field{Key: rule.key, Label: rule.label, Type: "select", Default: rule.priority, Options: options})
	}
	return TypeDef{Type: "ntfy", Label: "ntfy", Description: "تنبيهات الهاتف عبر رمز QR", Fields: fields}
}

func ValidatePhone(cfg map[string]string) error {
	if _, err := PhoneLink(cfg["topic"]); err != nil {
		return err
	}
	for _, r := range phoneRules {
		v, ok := cfg[r.key]
		if !ok {
			cfg[r.key] = r.priority
		} else if len(v) != 1 || v[0] < '0' || v[0] > '5' {
			return fmt.Errorf("أولوية غير صالحة لتنبيه «%s»", r.label)
		}
	}
	return nil
}

func phonePriority(cfg map[string]string, rule phoneRule) int {
	v, ok := cfg[rule.key]
	if !ok {
		v = rule.priority
	}
	p, err := strconv.Atoi(v)
	if err != nil || p < 1 || p > 5 {
		return 0
	}
	return p
}

// WantsReport is shared by the scheduler and the delivery filter.
func WantsReport(ch store.NotifyChannel, key string) bool {
	if !ch.Enabled || (key != "daily_ar" && key != "digest") {
		return false
	}
	if ch.Type == "ntfy" {
		return phonePriority(ch.Config, phoneRule{key: key}) > 0
	}
	return ch.Type == "email" && ch.Config[key] == "true"
}

func (n *Notifier) sendPhone(ctx context.Context, cfg map[string]string, key, summary string) error {
	if _, err := PhoneLink(cfg["topic"]); err != nil {
		return err
	}
	var message string
	var priority int
	if key == "test" {
		message, priority = "إشعار تجريبي من OraxBAK. إذا وصلتك هذه الرسالة، احفظ القناة في البرنامج.", 3
	} else {
		for _, rule := range phoneRules {
			if rule.key == key {
				message, priority = rule.label, phonePriority(cfg, rule)
				break
			}
		}
	}
	if priority == 0 {
		return nil
	}
	body, err := json.Marshal(map[string]any{
		"topic": cfg["topic"], "title": "OraxBAK", "message": message + summary, "priority": priority,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://ntfy.sh/", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := *n.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("تعذّر الاتصال بخدمة ntfy. تحقّق من اتصال الإنترنت")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return errors.New("تم بلوغ حد الإرسال في ntfy. حاول لاحقًا")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("تعذّر إرسال التنبيه إلى ntfy (HTTP %d)", resp.StatusCode)
	}
	return nil
}

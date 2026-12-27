package notify

import (
	"fmt"
	"html"
	"strings"
)

// Use run numbers instead of raw server errors which can contain credentials.
func (d *Digest) dailyText(host string) string {
	var b strings.Builder
	ok, bad, checked, failed := d.totals()
	fmt.Fprintf(&b, "تقرير النسخ اليومي • %s\n%s • %s إلى %s\n\n", host, d.From.Format("MST"), d.From.Format("2006-01-02 15:04"), d.To.Format("2006-01-02 15:04"))
	fmt.Fprintf(&b, "النسخ المكتملة %d   •   الفاشلة أو الجزئية %d\nالفحوص الناجحة %d   •   فحوص فاشلة %d\nالمهام المتأخرة %d   •   حجم النسخ %s\n", ok, bad, checked, failed, len(d.Overdue), fmtBytes(d.Written))
	if ok+bad == 0 {
		b.WriteString("لم تُسجّل نتائج نسخ خلال الفترة.\n")
	}
	for _, j := range d.Jobs {
		fmt.Fprintf(&b, "\n%s • %s\nنسخ ناجحة %d   •   فاشلة أو جزئية %d   •   أخطاء تحقق %d", j.Name, j.Server, j.OK, j.Failed, j.VerifyFailed)
		if j.Overdue {
			b.WriteString("   •   متأخرة")
		}
		if j.LastErrorID > 0 {
			fmt.Fprintf(&b, "\nراجع تفاصيل آخر خطأ في سجل العملية رقم %d.", j.LastErrorID)
		}
		b.WriteString("\n")
	}
	if len(d.Drills) > 0 {
		b.WriteString("\nاختبارات الاستعادة\n")
		for _, x := range d.Drills {
			fmt.Fprintf(&b, "%s • %s   •   ناجحة %d   •   فاشلة %d\n", x.Name, x.Job, x.Passed, x.Failed)
		}
	}
	b.WriteString(d.branchSummary())
	for _, s := range d.Storages {
		if s.Total > 0 {
			fmt.Fprintf(&b, "\n%s • المساحة المتاحة %s\n", s.Name, fmtBytes(s.Free))
			if s.DaysLeft >= 0 {
				fmt.Fprintf(&b, "الامتلاء متوقع خلال %d يوم وفق آخر أسبوع قبل الحذف.\n", s.DaysLeft)
			}
		}
	}
	return b.String()
}

func (d *Digest) branchSummary() string {
	if !d.HasBranches || d.Branches == 0 {
		return ""
	}
	return fmt.Sprintf("\nالأجهزة المتصلة %d من %d • عمليات النقل المعلّقة %d • المتعثرة %d\n", d.Online, d.Branches, d.Transfers, d.FailedTransfers)
}

func (d *Digest) dailyHTML(host string) (string, error) {
	return fmt.Sprintf("<!doctype html><html lang=\"ar\" dir=\"rtl\"><meta charset=\"utf-8\"><body style=\"font:16px/1.8 Tahoma,Arial,sans-serif;color:#0b305b;background:#f4f7fb\"><main style=\"max-width:640px;margin:auto;background:white;padding:24px\"><img src=\"cid:logo@dumpcat\" width=\"50\" height=\"50\" alt=\"\"><strong> %s</strong><div style=\"white-space:pre-wrap;overflow-wrap:anywhere\">%s</div></main></body></html>", html.EscapeString(d.Brand.name()), html.EscapeString(d.dailyText(host))), nil
}

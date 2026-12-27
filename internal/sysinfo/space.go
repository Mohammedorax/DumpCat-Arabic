package sysinfo

import (
	"errors"
	"fmt"
	"math"
)

// CheckSpace checks a known local size against the filesystem of an existing
// directory. Unavailable capacity (e.g. shares) remains an I/O-time check.
func CheckSpace(dir string, sizes ...int64) error {
	var total int64
	for _, n := range sizes {
		if n < 0 || n > math.MaxInt64-total {
			return errors.New("حجم العملية غير صالح")
		}
		total += n
	}
	if _, free, e := DiskUsage(dir); e == nil && free >= 0 && free < total {
		return fmt.Errorf("المساحة المتاحة %.1f ميجابايت والمطلوب تقديريًا %.1f ميجابايت", float64(free)/(1<<20), float64(total)/(1<<20))
	}
	return nil
}

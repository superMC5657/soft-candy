package store

import (
	"testing"
	"time"
)

func TestRetentionPointsZeroCohortIsEmpty(t *testing.T) {
	day := time.Now().AddDate(0, 0, -3).Format("2006-01-02")
	got := retentionPoints(day, 0, map[int]int64{1: 0, 3: 0, 7: 0, 14: 0, 30: 0})
	if got == nil {
		t.Fatal("retentionPoints(zero cohort) = nil, want empty non-nil slice")
	}
	if len(got) != 0 {
		t.Fatalf("retentionPoints(zero cohort) = %+v, want empty", got)
	}
}

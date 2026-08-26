package api

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/store"
)

// adminAnalyticsExport 按看板同一口径导出埋点聚合数据（CSV），便于外部工具做进一步分析。
// 输出为扁平的 section/key/value 行：totals、daily、byLicense、byVersion、byOS、byArch、byFeature。
func (s *Server) adminAnalyticsExport(c *gin.Context) {
	app := c.Query("app")
	days := 14
	if d, err := strconv.Atoi(c.DefaultQuery("days", "14")); err == nil && d > 0 && d <= 365 {
		days = d
	}
	summary, err := s.Store.TrackingSummary(c.Request.Context(), app, days)
	if errors.Is(err, store.ErrNotFound) {
		s.apiError(c, http.StatusNotFound, "APP_NOT_FOUND", "产品不存在")
		return
	}
	if err != nil {
		s.serverError(c, err)
		return
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	writeRow := func(section, key string, value any) {
		_ = w.Write([]string{csvSafe(section), csvSafe(key), csvSafe(fmt.Sprint(value))})
	}
	_ = w.Write([]string{"section", "key", "value"})
	writeRow("totals", "sessions", summary.Totals.Sessions)
	writeRow("totals", "activeDevices", summary.Totals.ActiveDevices)
	writeRow("totals", "paidSessions", summary.Totals.PaidSessions)
	writeRow("totals", "freeSessions", summary.Totals.FreeSessions)
	for _, row := range summary.Daily {
		writeRow("daily", row.Date, row.Sessions)
	}
	for _, rows := range []struct {
		section string
		items   []store.CountBy
	}{
		{"byLicense", summary.ByLicense},
		{"byVersion", summary.ByVersion},
		{"byOS", summary.ByOS},
		{"byArch", summary.ByArch},
		{"byFeature", summary.ByFeature},
	} {
		for _, row := range rows.items {
			writeRow(rows.section, row.Key, row.Count)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		s.serverError(c, err)
		return
	}

	filename := "analytics-all"
	if app != "" {
		filename = "analytics-" + app
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.csv"`, filename, time.Now().Format("20060102")))
	// UTF-8 BOM 让 Excel 正确识别中文表头/内容
	_, _ = c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})
	_, _ = c.Writer.Write(buf.Bytes())
}

// csvSafe 防止公式注入：以 =、+、-、@ 或 tab/CR 开头的单元格（如客户端可控的
// licenseStatus/version/os/arch/formats 键）加单引号前缀，避免在 Excel/LibreOffice
// 中被当作公式执行。
func csvSafe(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

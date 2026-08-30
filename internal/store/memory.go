package store

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"soft-candy/internal/analytics"
	"soft-candy/internal/mail"
)

const maxInt64 = int64(1<<63 - 1)

// MemoryStore 仅用于本地联调（STORE_DRIVER=memory），数据不持久化。
type MemoryStore struct {
	mu                 sync.Mutex
	apps               []App
	appBySlug          map[string]int
	orders             map[string]*Order
	orderByID          map[int64]*Order
	orderSeq           []*Order // 按创建顺序，用于管理端倒序列表
	cdkByOrder         map[int64]*memoryCDK
	cdkByCode          map[string]*memoryCDK
	licenseLevels      []LicenseLevel
	activations        []Activation
	versions           []Version
	trackingEvents     []TrackingEvent
	mailOutbox         []mail.QueuedMail
	mailOutboxSeq      int64
	analyticsOutbox    []analytics.QueuedEvent
	analyticsOutboxSeq int64
	nextID             int64
}

type memoryCDK struct {
	OrderID      int64
	Code         string
	AppID        int64
	LicenseLevel string
	MaxUses      int
	Revoked      bool
	RevokedAt    *time.Time
	RevokeReason string
}

func NewMemoryStore() *MemoryStore {
	s := &MemoryStore{
		appBySlug:  map[string]int{},
		orders:     map[string]*Order{},
		orderByID:  map[int64]*Order{},
		cdkByOrder: map[int64]*memoryCDK{},
		cdkByCode:  map[string]*memoryCDK{},
	}
	for _, app := range SeedApps {
		s.nextID++
		app.ID = s.nextID
		s.apps = append(s.apps, app)
		s.appBySlug[app.Slug] = len(s.apps) - 1
	}
	return s
}

func (s *MemoryStore) ListApps(_ context.Context) ([]App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]App, 0, len(s.apps))
	for _, a := range s.apps {
		if a.OnSale {
			out = append(out, cloneApp(a))
		}
	}
	return out, nil
}

func (s *MemoryStore) ListAllApps(_ context.Context) ([]App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]App, 0, len(s.apps))
	for _, a := range s.apps {
		out = append(out, cloneApp(a))
	}
	return out, nil
}

func (s *MemoryStore) CreateApp(_ context.Context, app *App) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.appBySlug[app.Slug]; ok {
		return ErrDuplicate
	}
	cp := cloneApp(*app)
	s.nextID++
	cp.ID = s.nextID
	s.apps = append(s.apps, cp)
	s.appBySlug[app.Slug] = len(s.apps) - 1
	app.ID = cp.ID
	return nil
}

func (s *MemoryStore) UpdateApp(_ context.Context, app *App) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.appBySlug[app.Slug]
	if !ok {
		return ErrNotFound
	}
	cp := cloneApp(*app)
	cp.ID = s.apps[idx].ID
	s.apps[idx] = cp
	app.ID = cp.ID
	return nil
}

// SetAnalyticsToken 设置产品的埋点上报鉴权 token（空 = 关闭鉴权），语义与 Postgres 一致。
func (s *MemoryStore) SetAnalyticsToken(_ context.Context, slug, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.appBySlug[slug]
	if !ok {
		return ErrNotFound
	}
	s.apps[idx].AnalyticsToken = token
	return nil
}

// DeleteApp 物理删除产品：已有订单或激活码引用时拒绝（保留交易审计）；
// 同时清理该产品的授权等级、版本条目与埋点（与 Postgres ON DELETE CASCADE 语义一致）。
func (s *MemoryStore) DeleteApp(_ context.Context, slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.appBySlug[slug]
	if !ok {
		return ErrNotFound
	}
	id := s.apps[idx].ID
	for _, o := range s.orders {
		if o.AppID == id {
			return ErrAppHasReferences
		}
	}
	for _, c := range s.cdkByOrder {
		if c.AppID == id {
			return ErrAppHasReferences
		}
	}
	s.apps = append(s.apps[:idx], s.apps[idx+1:]...)
	delete(s.appBySlug, slug)
	for i := idx; i < len(s.apps); i++ { // 删除中间元素后重建索引
		s.appBySlug[s.apps[i].Slug] = i
	}
	levels := s.licenseLevels[:0]
	for _, l := range s.licenseLevels {
		if l.AppSlug != slug {
			levels = append(levels, l)
		}
	}
	s.licenseLevels = levels
	versions := s.versions[:0]
	for _, v := range s.versions {
		if v.AppSlug != slug {
			versions = append(versions, v)
		}
	}
	s.versions = versions
	events := s.trackingEvents[:0]
	for _, e := range s.trackingEvents {
		if e.AppID != id {
			events = append(events, e)
		}
	}
	s.trackingEvents = events
	oevents := s.analyticsOutbox[:0]
	for _, e := range s.analyticsOutbox {
		if e.AppID != id {
			oevents = append(oevents, e)
		}
	}
	s.analyticsOutbox = oevents
	return nil
}

func (s *MemoryStore) GetAppBySlug(_ context.Context, slug string) (*App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.appBySlug[slug]
	if !ok {
		return nil, ErrNotFound
	}
	a := cloneApp(s.apps[idx])
	return &a, nil
}

func (s *MemoryStore) CreateOrder(_ context.Context, o *Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	o.ID = s.nextID
	if o.CreatedAt.IsZero() {
		o.CreatedAt = time.Now()
	}
	cp := *o
	s.orders[o.OrderNo] = &cp
	s.orderByID[o.ID] = &cp
	s.orderSeq = append(s.orderSeq, &cp)
	return nil
}

func (s *MemoryStore) ListOrders(_ context.Context, f OrderFilter) ([]Order, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	filtered := make([]Order, 0)
	for i := len(s.orderSeq) - 1; i >= 0; i-- { // 新订单在前
		o := s.orderSeq[i]
		if f.Status != "" && o.Status != f.Status {
			continue
		}
		if f.Email != "" && !strings.Contains(o.Email, f.Email) {
			continue
		}
		cp := *o
		if rec, ok := s.cdkByOrder[o.ID]; ok && !rec.Revoked {
			cp.CDK = rec.Code
			cp.LicenseLevel = rec.LicenseLevel
			cp.ActivationLimit = rec.MaxUses
		}
		filtered = append(filtered, cp)
	}

	total := len(filtered)
	limit, offset := f.Limit, f.Offset
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(filtered) {
		return []Order{}, total, nil
	}
	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[offset:end], total, nil
}

func (s *MemoryStore) RevokeCDKsByOrder(_ context.Context, orderID int64, reason RevokeReason) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.cdkByOrder[orderID]; ok {
		now := time.Now()
		rec.Revoked = true
		rec.RevokedAt = &now
		rec.RevokeReason = string(reason)
	}
	// 作废即解绑：清掉该订单（含历史补发旧码，CDKID 均为 order.ID）的全部设备绑定。
	kept := s.activations[:0]
	for _, a := range s.activations {
		if a.CDKID != orderID {
			kept = append(kept, a)
		}
	}
	s.activations = kept
	return nil
}

func (s *MemoryStore) MarkOrderRefunded(_ context.Context, orderNo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[orderNo]
	if !ok {
		return ErrNotFound
	}
	if o.Status != "paid" {
		return ErrNotPaid
	}
	o.Status = "refunded"
	return nil
}

func (s *MemoryStore) PublishVersion(_ context.Context, v *Version) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.appBySlug[v.AppSlug]; !ok {
		return ErrNotFound
	}
	if v.SourceType == "" {
		v.SourceType = DownloadSourceOSSCDN
	}
	for _, e := range s.versions {
		if e.AppSlug == v.AppSlug && e.Platform == v.Platform && e.Channel == v.Channel && e.Version == v.Version {
			return ErrDuplicate
		}
	}
	cp := *v
	cp.PublishedAt = time.Now()
	s.versions = append(s.versions, cp)
	v.PublishedAt = cp.PublishedAt
	return nil
}

func (s *MemoryStore) LatestVersion(_ context.Context, slug, platform, channel string) (*Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *Version
	for i := range s.versions {
		v := &s.versions[i]
		if v.AppSlug != slug || v.Platform != platform || v.Channel != channel {
			continue
		}
		if best == nil || compareVersions(v.Version, best.Version) > 0 {
			best = v
		}
	}
	if best == nil {
		return nil, ErrNotFound
	}
	cp := *best
	return &cp, nil
}

func (s *MemoryStore) ListVersions(_ context.Context, slug string) ([]Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Version, 0)
	for i := len(s.versions) - 1; i >= 0; i-- {
		if s.versions[i].AppSlug == slug {
			out = append(out, s.versions[i])
		}
	}
	return out, nil
}

func (s *MemoryStore) DeleteVersion(_ context.Context, slug, platform, channel, version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.versions {
		v := &s.versions[i]
		if v.AppSlug == slug && v.Platform == platform && v.Channel == channel && v.Version == version {
			s.versions = append(s.versions[:i], s.versions[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

// compareVersions 按点分段比较数字版本号（如 1.2.10 > 1.2.9）
func compareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var na, nb int
		if i < len(pa) {
			na, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			nb, _ = strconv.Atoi(pb[i])
		}
		if na != nb {
			return na - nb
		}
	}
	return 0
}

func (s *MemoryStore) GetOrderByNo(_ context.Context, orderNo string) (*Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[orderNo]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *o
	if rec, ok := s.cdkByOrder[o.ID]; ok && !rec.Revoked {
		cp.CDK = rec.Code
		cp.LicenseLevel = rec.LicenseLevel
		cp.ActivationLimit = rec.MaxUses
	}
	return &cp, nil
}

func (s *MemoryStore) MarkOrderPaid(_ context.Context, orderNo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[orderNo]
	if !ok {
		return ErrNotFound
	}
	if o.Status != "pending" {
		return ErrNotPending
	}
	now := time.Now()
	o.Status = "paid"
	o.PaidAt = &now
	return nil
}

func (s *MemoryStore) MarkOrderExpired(_ context.Context, orderNo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[orderNo]
	if !ok {
		return ErrNotFound
	}
	if o.Status != "pending" {
		return ErrNotPending
	}
	o.Status = "expired"
	return nil
}

// DeleteOrder 删除订单条目：pending / expired / refunded（未支付或已退款、无有效发卡服务）可删。
// 已支付（未退款）订单保留用于售后与审计，返回 ErrOrderNotDeletable。
// 连带清理该订单的激活码与设备绑定（与 Postgres 事务内删 cdks、activations 级联语义一致）。
func (s *MemoryStore) DeleteOrder(_ context.Context, orderNo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[orderNo]
	if !ok {
		return ErrNotFound
	}
	if o.Status != "pending" && o.Status != "expired" && o.Status != "refunded" {
		return ErrOrderNotDeletable
	}
	if rec, ok := s.cdkByOrder[o.ID]; ok {
		delete(s.cdkByCode, rec.Code)
		delete(s.cdkByOrder, o.ID)
	}
	kept := s.activations[:0]
	for _, a := range s.activations {
		if a.CDKID != o.ID {
			kept = append(kept, a)
		}
	}
	s.activations = kept
	delete(s.orders, orderNo)
	delete(s.orderByID, o.ID)
	for i, e := range s.orderSeq {
		if e.OrderNo == orderNo {
			s.orderSeq = append(s.orderSeq[:i], s.orderSeq[i+1:]...)
			break
		}
	}
	return nil
}

func (s *MemoryStore) CountRecentOrdersByEmail(_ context.Context, email string, since time.Duration) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-since)
	n := 0
	for _, o := range s.orders {
		if o.Email == email && o.CreatedAt.After(cutoff) {
			n++
		}
	}
	return n, nil
}

func (s *MemoryStore) CreateCDK(_ context.Context, orderID, appID int64, code, licenseLevel string, maxUses int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.cdkByOrder[orderID]; ok && !rec.Revoked {
		return ErrDuplicateCDK
	}
	// 与 Postgres 语义一致：补发换码时旧码记录保留（revoked=true，仍可按 code 查询黑名单信息），
	// cdkByOrder 仅指向该订单当前有效的新码。
	rec := &memoryCDK{
		OrderID: orderID, Code: code, AppID: appID,
		LicenseLevel: licenseLevel, MaxUses: maxUses,
	}
	s.cdkByOrder[orderID] = rec
	s.cdkByCode[code] = rec
	return nil
}

func (s *MemoryStore) GetCDKByCode(_ context.Context, code string) (*CDK, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.cdkByCode[strings.ToUpper(code)]
	if !ok {
		return nil, ErrNotFound
	}
	order, ok := s.orderByID[rec.OrderID]
	if !ok {
		return nil, ErrNotFound
	}
	return &CDK{
		ID:           order.ID,
		Code:         rec.Code,
		AppID:        rec.AppID,
		AppSlug:      order.AppSlug,
		LicenseLevel: rec.LicenseLevel,
		MaxUses:      rec.MaxUses,
		Revoked:      rec.Revoked,
		RevokedAt:    rec.RevokedAt,
		RevokeReason: rec.RevokeReason,
		OrderStatus:  order.Status,
		Email:        order.Email,
	}, nil
}

func (s *MemoryStore) ListLicenseLevels(_ context.Context, appSlug string) ([]LicenseLevel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []LicenseLevel{}
	for _, l := range s.licenseLevels {
		if l.AppSlug == appSlug {
			out = append(out, cloneLicenseLevel(l))
		}
	}
	return out, nil
}

func (s *MemoryStore) GetLicenseLevel(_ context.Context, appSlug, name string) (*LicenseLevel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.licenseLevels {
		if l.AppSlug == appSlug && l.Name == name {
			cp := cloneLicenseLevel(l)
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (s *MemoryStore) GetLicenseLevelByID(_ context.Context, id int64) (*LicenseLevel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.licenseLevels {
		if l.ID == id {
			cp := cloneLicenseLevel(l)
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (s *MemoryStore) CreateLicenseLevel(_ context.Context, level *LicenseLevel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.appBySlug[level.AppSlug]; !ok {
		return ErrNotFound
	}
	for _, l := range s.licenseLevels {
		if l.AppSlug == level.AppSlug && l.Name == level.Name {
			return ErrDuplicate
		}
	}
	s.nextID++
	level.ID = s.nextID
	level.CreatedAt = time.Now()
	level.Features = cloneStrings(level.Features)
	s.licenseLevels = append(s.licenseLevels, *level)
	return nil
}

func (s *MemoryStore) UpdateLicenseLevel(_ context.Context, level *LicenseLevel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.licenseLevels {
		l := &s.licenseLevels[i]
		if l.ID != level.ID {
			continue
		}
		for j, other := range s.licenseLevels {
			if i != j && other.AppSlug == l.AppSlug && other.Name == level.Name {
				return ErrDuplicate
			}
		}
		l.Name = level.Name
		l.Label = level.Label
		l.Description = level.Description
		l.PublicKey = level.PublicKey
		l.PrivateKey = level.PrivateKey
		l.Features = cloneStrings(level.Features)
		l.TokenTTLDays = level.TokenTTLDays
		l.Enabled = level.Enabled
		level.AppSlug = l.AppSlug
		level.CreatedAt = l.CreatedAt
		return nil
	}
	return ErrNotFound
}

func (s *MemoryStore) DeleteLicenseLevel(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, l := range s.licenseLevels {
		if l.ID == id {
			s.licenseLevels = append(s.licenseLevels[:i], s.licenseLevels[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (s *MemoryStore) BindDevice(_ context.Context, cdkID int64, deviceID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.cdkByOrder[cdkID]
	if !ok {
		return false, ErrNotFound
	}
	if rec.Revoked {
		return false, ErrRevoked
	}
	for i := range s.activations {
		if s.activations[i].CDKID == cdkID && s.activations[i].DeviceID == deviceID {
			now := time.Now()
			s.activations[i].LastSeenAt = &now
			return false, nil
		}
	}
	count := 0
	for _, a := range s.activations {
		if a.CDKID == cdkID {
			count++
		}
	}
	if count >= rec.MaxUses {
		return false, ErrLimitExceeded
	}
	s.nextID++
	now := time.Now()
	s.activations = append(s.activations, Activation{
		ID: s.nextID, CDKID: cdkID, DeviceID: deviceID,
		ActivatedAt: now, LastSeenAt: &now,
	})
	return true, nil
}

// TouchActivation 刷新设备最近在线时间；未绑定时返回 ErrNotFound。
func (s *MemoryStore) TouchActivation(_ context.Context, cdkID int64, deviceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.activations {
		if s.activations[i].CDKID == cdkID && s.activations[i].DeviceID == deviceID {
			now := time.Now()
			s.activations[i].LastSeenAt = &now
			return nil
		}
	}
	return ErrNotFound
}

func (s *MemoryStore) GetActivation(_ context.Context, cdkID int64, deviceID string) (*Activation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.activations {
		if a.CDKID == cdkID && a.DeviceID == deviceID {
			cp := s.activationWithMeta(a)
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (s *MemoryStore) ListActivationsByCDK(_ context.Context, cdkID int64) ([]Activation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Activation{}
	for _, a := range s.activations {
		if a.CDKID == cdkID {
			out = append(out, s.activationWithMeta(a))
		}
	}
	return out, nil
}

func (s *MemoryStore) ListRecentActivations(_ context.Context, appSlug string, limit int) ([]Activation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Activation{}
	for _, a := range s.activations {
		m := s.activationWithMeta(a)
		if m.AppSlug == appSlug {
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].ActivatedAt.After(out[j].ActivatedAt)
	})
	if limit <= 0 || limit > len(out) {
		limit = len(out)
	}
	return out[:limit], nil
}

func (s *MemoryStore) UnbindActivation(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.activations {
		if a.ID == id {
			s.activations = append(s.activations[:i], s.activations[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (s *MemoryStore) UnbindDevice(_ context.Context, cdkID int64, deviceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.activations {
		if a.CDKID == cdkID && a.DeviceID == deviceID {
			s.activations = append(s.activations[:i], s.activations[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (s *MemoryStore) activationWithMeta(a Activation) Activation {
	if rec, ok := s.cdkByOrder[a.CDKID]; ok {
		a.Code = rec.Code
		a.LicenseLevel = rec.LicenseLevel
		if order, ok := s.orderByID[rec.OrderID]; ok {
			a.AppSlug = order.AppSlug
		}
	}
	return a
}

func cloneLicenseLevel(l LicenseLevel) LicenseLevel {
	l.Features = cloneStrings(l.Features)
	return l
}

func cloneStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneApp(a App) App {
	features := make([]Feature, len(a.Features))
	copy(features, a.Features)
	a.Features = features
	return a
}

// RecordTrackingEvent 追加一条 canonical 埋点事件（Memory 联调实现，重启即丢）。
func (s *MemoryStore) RecordTrackingEvent(_ context.Context, e *TrackingEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trackingEvents = append(s.trackingEvents, *e)
	return nil
}

// TrackingSummary 聚合埋点看板数据，语义与 Postgres 实现一致：
// 窗口从本地自然日零点起算，概览、趋势与分组共用同一窗口并补齐零值日期。
func (s *MemoryStore) TrackingSummary(_ context.Context, appSlug string, days int) (*TrackingSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if days < 1 {
		days = 1
	}
	appID := int64(0)
	if appSlug != "" {
		idx, ok := s.appBySlug[appSlug]
		if !ok {
			return nil, ErrNotFound
		}
		appID = s.apps[idx].ID
	}
	start := trackingWindowStart(days)

	var sum TrackingSummary
	sum.AppSlug = appSlug
	sum.Days = days
	byDay := map[string]int64{}
	for _, e := range s.trackingEvents {
		if appID != 0 && e.AppID != appID {
			continue
		}
		if e.ReceivedAt.Before(start) {
			continue
		}
		sum.Totals.Sessions++
		switch e.LicenseStatus {
		case "pro":
			sum.Totals.PaidSessions++
		case "free":
			sum.Totals.FreeSessions++
		}
		day := e.ReceivedAt.Format("2006-01-02")
		byDay[day]++
	}
	// 活跃设备：窗口内去重（与 Postgres COUNT(DISTINCT device_id) 一致）
	seen := map[string]struct{}{}
	for _, e := range s.trackingEvents {
		if appID != 0 && e.AppID != appID {
			continue
		}
		if e.ReceivedAt.Before(start) {
			continue
		}
		if e.DeviceID == "" {
			continue
		}
		if _, ok := seen[e.DeviceID]; !ok {
			seen[e.DeviceID] = struct{}{}
			sum.Totals.ActiveDevices++
		}
	}
	// 每日趋势补齐零值
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		sum.Daily = append(sum.Daily, DailyCount{Date: day, Sessions: byDay[day]})
	}
	// 分组计数
	countBy := func(key func(TrackingEvent) string) []CountBy {
		counts := map[string]int64{}
		for _, e := range s.trackingEvents {
			if appID != 0 && e.AppID != appID {
				continue
			}
			if e.ReceivedAt.Before(start) {
				continue
			}
			k := key(e)
			if k == "" {
				k = "(unknown)"
			}
			counts[k]++
		}
		out := make([]CountBy, 0, len(counts))
		for k, n := range counts {
			out = append(out, CountBy{Key: k, Count: n})
		}
		// 按计数降序（与 Postgres ORDER BY 2 DESC 一致）
		for i := 1; i < len(out); i++ {
			for j := i; j > 0 && out[j].Count > out[j-1].Count; j-- {
				out[j], out[j-1] = out[j-1], out[j]
			}
		}
		return out
	}
	sum.ByLicense = countBy(func(e TrackingEvent) string { return e.LicenseStatus })
	sum.ByVersion = countBy(func(e TrackingEvent) string { return e.Version })
	sum.ByOS = countBy(func(e TrackingEvent) string { return e.OS })
	sum.ByArch = countBy(func(e TrackingEvent) string { return e.Arch })
	slugByID := map[int64]string{}
	for _, a := range s.apps {
		slugByID[a.ID] = a.Slug
	}
	sum.ByFeature = featureCounts(s.trackingEvents, appID, start, slugByID)
	return &sum, nil
}

// TrackingRetention 聚合埋点留存分析（口径与 Postgres 实现一致）：
//   - cohort 日 = 设备首次活跃日（该设备最早的 received_at 自然日）；
//   - cohort 大小 = 首次活跃于该日的去重设备数；
//   - 留存点 = cohort 日 + retentionDays[N] 当天仍活跃（有事件）的设备数与留存率。
//
// 窗口限制为 cohort 日 >= trackingWindowStart(days)；未到期的留存点由 retentionPoints 过滤。
func (s *MemoryStore) TrackingRetention(_ context.Context, appSlug string, days int) (*TrackingRetention, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if days < 1 {
		days = 1
	}
	appID := int64(0)
	if appSlug != "" {
		idx, ok := s.appBySlug[appSlug]
		if !ok {
			return nil, ErrNotFound
		}
		appID = s.apps[idx].ID
	}
	start := trackingWindowStart(days)
	dayOf := func(t time.Time) string { return t.Format("2006-01-02") }

	// 每设备的首次活跃日（全量历史，不受窗口限制——cohort 日由窗口过滤）
	firstByDevice := map[string]string{}
	// 每设备活跃过哪些自然日（用于留存观察点判断）
	activeDaysByDevice := map[string]map[string]struct{}{}
	for _, e := range s.trackingEvents {
		if appID != 0 && e.AppID != appID {
			continue
		}
		if e.DeviceID == "" {
			continue
		}
		d := dayOf(e.ReceivedAt)
		if _, ok := activeDaysByDevice[e.DeviceID]; !ok {
			activeDaysByDevice[e.DeviceID] = map[string]struct{}{}
		}
		activeDaysByDevice[e.DeviceID][d] = struct{}{}
		if prev, ok := firstByDevice[e.DeviceID]; !ok || d < prev {
			firstByDevice[e.DeviceID] = d
		}
	}

	// cohort 日 -> 设备数 / 各留存点留存设备数
	cohortByDay := map[string]map[string]struct{}{}
	for device, first := range firstByDevice {
		if first < dayOf(start) {
			continue // 首次活跃早于窗口起点，不算本窗口 cohort
		}
		if _, ok := cohortByDay[first]; !ok {
			cohortByDay[first] = map[string]struct{}{}
		}
		cohortByDay[first][device] = struct{}{}
	}
	// 补齐窗口内零 cohort 日期，保证表格连续（与 Daily 零值补齐一致）
	ret := &TrackingRetention{AppSlug: appSlug, Days: days, Cohorts: []RetentionCohort{}}
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		devices := cohortByDay[day]
		cohortSize := int64(len(devices))
		retained := map[int]int64{}
		if cohortSize > 0 {
			for _, n := range retentionDays {
				target := addDays(day, n)
				for device := range devices {
					if _, ok := activeDaysByDevice[device][target]; ok {
						retained[n]++
					}
				}
			}
		}
		ret.Cohorts = append(ret.Cohorts, RetentionCohort{
			Date:      day,
			Devices:   cohortSize,
			Retention: retentionPoints(day, cohortSize, retained),
		})
	}
	return ret, nil
}

// addDays 对 "2006-01-02" 日期字符串做纯天数加减（不依赖时区）。
func addDays(day string, n int) string {
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		return ""
	}
	return d.AddDate(0, 0, n).Format("2006-01-02")
}

// featureCounts 从各应用原始负载的 formats 字段统计功能使用分布；指定 app（appID != 0）
// 时仅统计该应用且键不拼前缀；全部应用（appID == 0）时键拼为 "appSlug/格式"，避免不同
// 应用的同名 formats 键被静默相加（与 Postgres 的 CASE 拆桶语义一致）。其它应用未提供
// 该字段时返回空切片，不影响通用聚合。
func featureCounts(events []TrackingEvent, appID int64, start time.Time, slugByID map[int64]string) []CountBy {
	counts := map[string]int64{}
	for _, e := range events {
		if appID != 0 && e.AppID != appID {
			continue
		}
		if e.ReceivedAt.Before(start) {
			continue
		}
		var p struct {
			Formats map[string]json.RawMessage `json:"formats"`
		}
		if json.Unmarshal(e.Payload, &p) != nil || p.Formats == nil {
			continue
		}
		for key, raw := range p.Formats {
			n, ok := featureFormatValue(raw)
			if !ok {
				continue
			}
			if n <= 0 {
				continue
			}
			if key == "" {
				key = "(unknown)"
			}
			k := key
			if appID == 0 {
				slug := slugByID[e.AppID]
				if slug == "" {
					slug = "app#" + strconv.FormatInt(e.AppID, 10)
				}
				k = slug + "/" + key
			}
			counts[k] = addFeatureCount(counts[k], n)
		}
	}
	out := make([]CountBy, 0, len(counts))
	for key, n := range counts {
		out = append(out, CountBy{Key: key, Count: n})
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Count > out[j-1].Count; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// featureFormatValue 将单个 formats JSON 值按 Postgres byFeature 的规则转换：
// 只接受 1..9 位十进制数字（JSON 数字或 JSON 数字字符串），其余值按 0 处理。
func featureFormatValue(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	text := strings.TrimSpace(string(raw))
	if len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return 0, false
		}
		text = s
	}
	if text == "" || len(text) > 9 {
		return 0, false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// addFeatureCount 与 Postgres 的 LEAST(SUM(...), 9223372036854775807) 一致，
// 单值合法后总和不溢出 int64。
func addFeatureCount(current, n int64) int64 {
	if current > maxInt64-n {
		return maxInt64
	}
	return current + n
}

// Enqueue 落库一封待发邮件（Memory 联调实现，重启即丢）。
func (s *MemoryStore) Enqueue(_ context.Context, m mail.QueuedMail) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mailOutboxSeq++
	m.ID = s.mailOutboxSeq
	m.Status = "pending"
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now()
	}
	s.mailOutbox = append(s.mailOutbox, m)
	return nil
}

// ClaimDue 原子领取到期邮件并把 next_at 推进为租约，语义与 Postgres 实现一致。
func (s *MemoryStore) ClaimDue(_ context.Context, now time.Time, limit int, lease time.Duration) ([]mail.QueuedMail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		limit = 1
	}
	out := []mail.QueuedMail{}
	for i := range s.mailOutbox {
		if len(out) >= limit {
			break
		}
		m := &s.mailOutbox[i]
		if m.Status == "pending" && !m.NextAt.After(now) {
			out = append(out, *m)
			m.NextAt = now.Add(lease)
		}
	}
	return out, nil
}

// MarkSent 标记邮件已成功发送。
func (s *MemoryStore) MarkSent(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.mailOutbox {
		if s.mailOutbox[i].ID == id {
			now := time.Now()
			s.mailOutbox[i].Status = "sent"
			s.mailOutbox[i].SentAt = &now
			s.mailOutbox[i].LastError = ""
			return nil
		}
	}
	return ErrNotFound
}

// MarkFailed 记录一次发送失败；dropped 为 true 时置为终态，否则保持 pending 等待重试。
func (s *MemoryStore) MarkFailed(_ context.Context, id int64, attempts int, nextAt time.Time, dropped bool, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.mailOutbox {
		if s.mailOutbox[i].ID == id {
			m := &s.mailOutbox[i]
			m.Attempts = attempts
			m.NextAt = nextAt
			m.LastError = errMsg
			m.Status = "pending"
			if dropped {
				m.Status = "dropped"
			}
			return nil
		}
	}
	return ErrNotFound
}

// ListMailOutbox 按状态分页返回邮件队列（status 为空返回全部）。
func (s *MemoryStore) ListMailOutbox(_ context.Context, status string, limit, offset int) ([]mail.QueuedMail, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	filtered := []mail.QueuedMail{}
	for i := len(s.mailOutbox) - 1; i >= 0; i-- { // 新邮件在前
		m := s.mailOutbox[i]
		if status != "" && m.Status != status {
			continue
		}
		filtered = append(filtered, m)
	}
	total := len(filtered)
	if offset >= total {
		return []mail.QueuedMail{}, total, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return filtered[offset:end], total, nil
}

// RetryMail 手动重试邮件：dropped 随时可重试；pending 仅在未被 worker 认领
// （next_at 未进入租约或退避）时允许重试；已发送、不存在或正在处理中返回 ErrNotFound。
func (s *MemoryStore) RetryMail(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for i := range s.mailOutbox {
		m := &s.mailOutbox[i]
		if m.ID != id {
			continue
		}
		if m.Status != "pending" && m.Status != "dropped" {
			return ErrNotFound
		}
		if m.Status == "pending" && m.NextAt.After(now) {
			return ErrNotFound
		}
		m.Status = "pending"
		m.Attempts = 0
		m.NextAt = now
		m.LastError = ""
		return nil
	}
	return ErrNotFound
}

// EnqueueEvent 入队一条待重试埋点事件（Memory 联调实现，重启即丢）。
func (s *MemoryStore) EnqueueEvent(_ context.Context, e analytics.QueuedEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.analyticsOutboxSeq++
	e.ID = s.analyticsOutboxSeq
	e.Status = "pending"
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	s.analyticsOutbox = append(s.analyticsOutbox, e)
	return nil
}

// ClaimDueEvents 原子领取到期事件并把 next_at 推进为租约，语义与 Postgres 实现一致。
func (s *MemoryStore) ClaimDueEvents(_ context.Context, now time.Time, limit int, lease time.Duration) ([]analytics.QueuedEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		limit = 1
	}
	out := []analytics.QueuedEvent{}
	for i := range s.analyticsOutbox {
		if len(out) >= limit {
			break
		}
		e := &s.analyticsOutbox[i]
		if e.Status == "pending" && !e.NextAt.After(now) {
			out = append(out, *e)
			e.NextAt = now.Add(lease)
		}
	}
	return out, nil
}

// MarkEventSent 标记事件已成功落库。
func (s *MemoryStore) MarkEventSent(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.analyticsOutbox {
		if s.analyticsOutbox[i].ID == id {
			now := time.Now()
			s.analyticsOutbox[i].Status = "sent"
			s.analyticsOutbox[i].SentAt = &now
			s.analyticsOutbox[i].LastError = ""
			return nil
		}
	}
	return ErrNotFound
}

// MarkEventFailed 记录一次投递失败；dropped 为 true 时置为终态，否则保持 pending 等待重试。
func (s *MemoryStore) MarkEventFailed(_ context.Context, id int64, attempts int, nextAt time.Time, dropped bool, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.analyticsOutbox {
		if s.analyticsOutbox[i].ID == id {
			e := &s.analyticsOutbox[i]
			e.Attempts = attempts
			e.NextAt = nextAt
			e.LastError = errMsg
			e.Status = "pending"
			if dropped {
				e.Status = "dropped"
			}
			return nil
		}
	}
	return ErrNotFound
}

// ListAnalyticsOutbox 按状态分页返回排队事件（status 为空返回全部）；顺带反查 AppSlug。
func (s *MemoryStore) ListAnalyticsOutbox(_ context.Context, status string, limit, offset int) ([]analytics.QueuedEvent, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	slugByID := map[int64]string{}
	for _, a := range s.apps {
		slugByID[a.ID] = a.Slug
	}
	filtered := []analytics.QueuedEvent{}
	for i := len(s.analyticsOutbox) - 1; i >= 0; i-- { // 新事件在前
		e := s.analyticsOutbox[i]
		if status != "" && e.Status != status {
			continue
		}
		e.Payload = nil
		e.AppSlug = slugByID[e.AppID]
		filtered = append(filtered, e)
	}
	total := len(filtered)
	if offset >= total {
		return []analytics.QueuedEvent{}, total, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return filtered[offset:end], total, nil
}

// RetryAnalyticsEvent 手动重试事件：dropped 随时可重试；pending 仅在未被 worker 认领
// （next_at 未进入租约或退避）时允许重试；已投递、不存在或正在处理中返回 ErrNotFound。
func (s *MemoryStore) RetryAnalyticsEvent(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for i := range s.analyticsOutbox {
		e := &s.analyticsOutbox[i]
		if e.ID != id {
			continue
		}
		if e.Status != "pending" && e.Status != "dropped" {
			return ErrNotFound
		}
		if e.Status == "pending" && e.NextAt.After(now) {
			return ErrNotFound
		}
		e.Status = "pending"
		e.Attempts = 0
		e.NextAt = now
		e.LastError = ""
		return nil
	}
	return ErrNotFound
}

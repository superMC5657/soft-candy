package store

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MemoryStore 仅用于本地联调（STORE_DRIVER=memory），数据不持久化。
type MemoryStore struct {
	mu         sync.Mutex
	apps       []App
	appBySlug  map[string]int
	orders     map[string]*Order
	orderSeq   []*Order // 按创建顺序，用于管理端倒序列表
	cdkByOrder map[int64]string
	versions   []Version
	nextID     int64
}

func NewMemoryStore() *MemoryStore {
	s := &MemoryStore{
		appBySlug:  map[string]int{},
		orders:     map[string]*Order{},
		cdkByOrder: map[int64]string{},
	}
	for _, app := range SeedApps {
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
		if code, ok := s.cdkByOrder[o.ID]; ok {
			cp.CDK = code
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

func (s *MemoryStore) RevokeCDKsByOrder(_ context.Context, orderID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cdkByOrder, orderID)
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
	if code, ok := s.cdkByOrder[o.ID]; ok {
		cp.CDK = code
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

func (s *MemoryStore) CreateCDK(_ context.Context, orderID, _ int64, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.cdkByOrder[orderID]; ok {
		return ErrDuplicateCDK
	}
	s.cdkByOrder[orderID] = code
	return nil
}

func (s *MemoryStore) GetCDKByOrder(_ context.Context, orderID int64) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, ok := s.cdkByOrder[orderID]
	if !ok {
		return "", ErrNotFound
	}
	return code, nil
}

func cloneApp(a App) App {
	features := make([]Feature, len(a.Features))
	copy(features, a.Features)
	a.Features = features
	return a
}

package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Postgres 集成测试：设置 SC_TEST_DATABASE_URL（指向 PG 服务器任意库的 DSN，
// 如 postgres://softcandy:***@localhost:5432/postgres）后运行；未设置时全部跳过，
// 保证默认 go test ./... 不依赖 Docker。
//
//	SC_TEST_DATABASE_URL=postgres://softcandy:softcandy_dev_password@localhost:5432/postgres \
//	  go test ./internal/store/ -count=1
//
// 测试使用专用库 softcandy_test（每次运行前 DROP + CREATE），不触碰开发库 softcandy。

var (
	pgOnce  sync.Once
	pgStore *PostgresStore
	pgErr   error

	pgSeq atomic.Int64 // 每个用例生成唯一的订单号 / 激活码后缀
)

func pg(t *testing.T) *PostgresStore {
	t.Helper()
	if os.Getenv("SC_TEST_DATABASE_URL") == "" {
		t.Skip("SC_TEST_DATABASE_URL 未设置，跳过 Postgres 集成测试")
	}
	pgOnce.Do(func() { pgStore, pgErr = buildTestStore() })
	if pgErr != nil {
		t.Fatalf("初始化 Postgres 测试库失败: %v", pgErr)
	}
	return pgStore
}

func buildTestStore() (*PostgresStore, error) {
	ctx := context.Background()

	serverDSN := os.Getenv("SC_TEST_DATABASE_URL")
	server, err := pgx.Connect(ctx, serverDSN)
	if err != nil {
		return nil, fmt.Errorf("连接 PG 服务器失败: %w", err)
	}
	if _, err := server.Exec(ctx, `DROP DATABASE IF EXISTS softcandy_test WITH (FORCE)`); err != nil {
		_ = server.Close(ctx)
		return nil, fmt.Errorf("清理旧测试库失败: %w", err)
	}
	if _, err := server.Exec(ctx, `CREATE DATABASE softcandy_test`); err != nil {
		_ = server.Close(ctx)
		return nil, fmt.Errorf("创建测试库失败: %w", err)
	}
	if err := server.Close(ctx); err != nil {
		return nil, err
	}

	testDSN, err := withDatabase(serverDSN, "softcandy_test")
	if err != nil {
		return nil, err
	}
	schemaSQL, err := os.ReadFile(filepath.Join("..", "..", "sql", "schema.sql"))
	if err != nil {
		return nil, fmt.Errorf("读取 schema.sql 失败: %w", err)
	}
	return NewPostgresStore(ctx, testDSN, string(schemaSQL))
}

// withDatabase 替换 DSN 中的库名，保留用户/密码/主机/查询参数
func withDatabase(dsn, db string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("解析 DSN 失败: %w", err)
	}
	u.Path = "/" + db
	return u.String(), nil
}

func pgSeqNo() int64 { return pgSeq.Add(1) }

// newPaidOrderWithCDK 建一笔已支付订单并发一张 maxUses 次的激活码
func newPaidOrderWithCDK(t *testing.T, s *PostgresStore, ctx context.Context, maxUses int) (*Order, *CDK) {
	t.Helper()
	app, err := s.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("获取种子应用失败: %v", err)
	}
	seq := pgSeqNo()
	order := &Order{
		OrderNo: fmt.Sprintf("PGTEST%012d", seq),
		AppID:   app.ID,
		Email:   fmt.Sprintf("buyer%d@example.com", seq),
		Price:   app.Price,
	}
	if err := s.CreateOrder(ctx, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := s.MarkOrderPaid(ctx, order.OrderNo); err != nil {
		t.Fatalf("MarkOrderPaid: %v", err)
	}
	code := fmt.Sprintf("PGTS-%04d-AAAA-BBBB", seq)
	if err := s.CreateCDK(ctx, order.ID, app.ID, code, "pro", maxUses); err != nil {
		t.Fatalf("CreateCDK: %v", err)
	}
	cdk, err := s.GetCDKByCode(ctx, code)
	if err != nil {
		t.Fatalf("GetCDKByCode: %v", err)
	}
	return order, cdk
}

// 397be1f 回归场景：未拉黑 CDK 的 NULL revoked_at / revoke_reason 扫描
func TestPGGetCDKByCodeNotRevoked(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	order, cdk := newPaidOrderWithCDK(t, s, ctx, 2)

	if cdk.Revoked {
		t.Error("新发 CDK 不应处于拉黑状态")
	}
	if cdk.RevokedAt != nil {
		t.Errorf("未拉黑 CDK 的 RevokedAt 应为 NULL，得到 %v", cdk.RevokedAt)
	}
	if cdk.RevokeReason != "" {
		t.Errorf("未拉黑 CDK 的 RevokeReason 应为空串，得到 %q", cdk.RevokeReason)
	}
	if cdk.OrderStatus != "paid" {
		t.Errorf("OrderStatus = %q, want paid", cdk.OrderStatus)
	}
	if cdk.Email != order.Email {
		t.Errorf("CDK 购买邮箱 = %q, want %q", cdk.Email, order.Email)
	}
	if cdk.MaxUses != 2 || cdk.AppSlug != "sujiya" || cdk.LicenseLevel != "pro" {
		t.Errorf("CDK 字段回读异常: %+v", cdk)
	}

	if _, err := s.GetCDKByCode(ctx, "PGTS-0000-CCCC-DDDD"); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在的激活码应返回 ErrNotFound，得到 %v", err)
	}
}

// 订单状态机：pending → paid 幂等受控；pending → expired；不存在订单报 ErrNotFound
func TestPGOrderStateMachine(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	app, err := s.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("获取种子应用失败: %v", err)
	}
	seq := pgSeqNo()
	order := &Order{
		OrderNo: fmt.Sprintf("PGTEST%012d", seq),
		AppID:   app.ID,
		Email:   fmt.Sprintf("buyer%d@example.com", seq),
		Price:   app.Price,
	}
	if err := s.CreateOrder(ctx, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if order.ID == 0 || order.CreatedAt.IsZero() {
		t.Error("CreateOrder 应回填 ID 与 CreatedAt")
	}

	got, err := s.GetOrderByNo(ctx, order.OrderNo)
	if err != nil {
		t.Fatalf("GetOrderByNo: %v", err)
	}
	if got.Status != "pending" || got.CDK != "" || got.PaidAt != nil {
		t.Errorf("新订单应为 pending 且无 CDK，得到 %+v", got)
	}
	if got.AppSlug != "sujiya" || got.AppName != app.Name {
		t.Errorf("订单应带出应用信息: %+v", got)
	}

	if err := s.MarkOrderPaid(ctx, order.OrderNo); err != nil {
		t.Fatalf("MarkOrderPaid: %v", err)
	}
	if err := s.MarkOrderPaid(ctx, order.OrderNo); !errors.Is(err, ErrNotPending) {
		t.Errorf("重复置 paid 应返回 ErrNotPending，得到 %v", err)
	}
	got, err = s.GetOrderByNo(ctx, order.OrderNo)
	if err != nil {
		t.Fatalf("GetOrderByNo: %v", err)
	}
	if got.Status != "paid" || got.PaidAt == nil {
		t.Errorf("已支付订单应有 paid 状态与 PaidAt，得到 %+v", got)
	}

	// CDK 发出后订单查询带出激活码与次数/等级覆盖
	code := fmt.Sprintf("PGTS-%04d-EEEE-FFFF", seq)
	if err := s.CreateCDK(ctx, order.ID, app.ID, code, "team", 5); err != nil {
		t.Fatalf("CreateCDK: %v", err)
	}
	got, err = s.GetOrderByNo(ctx, order.OrderNo)
	if err != nil {
		t.Fatalf("GetOrderByNo: %v", err)
	}
	if got.CDK != code || got.ActivationLimit != 5 || got.LicenseLevel != "team" {
		t.Errorf("订单应带出有效 CDK 覆盖值: CDK=%q limit=%d level=%q", got.CDK, got.ActivationLimit, got.LicenseLevel)
	}

	// 另一单走过期分支
	expSeq := pgSeqNo()
	expOrder := &Order{
		OrderNo: fmt.Sprintf("PGTEST%012d", expSeq),
		AppID:   app.ID,
		Email:   fmt.Sprintf("buyer%d@example.com", expSeq),
		Price:   app.Price,
	}
	if err := s.CreateOrder(ctx, expOrder); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := s.MarkOrderExpired(ctx, expOrder.OrderNo); err != nil {
		t.Fatalf("MarkOrderExpired: %v", err)
	}
	if err := s.MarkOrderPaid(ctx, expOrder.OrderNo); !errors.Is(err, ErrNotPending) {
		t.Errorf("expired 订单不能再置 paid，得到 %v", err)
	}

	if err := s.MarkOrderPaid(ctx, "PGTEST-NO-SUCH-ORDER"); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在的订单应返回 ErrNotFound，得到 %v", err)
	}
}

// 设备绑定：幂等重绑、次数上限、解绑释放名额、解绑不存在报 ErrNotFound
func TestPGBindDeviceLimitAndUnbind(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	_, cdk := newPaidOrderWithCDK(t, s, ctx, 2)

	created, err := s.BindDevice(ctx, cdk.ID, "device-pg-a")
	if err != nil || !created {
		t.Fatalf("首次绑定应返回 (true, nil)，得到 (%v, %v)", created, err)
	}
	created, err = s.BindDevice(ctx, cdk.ID, "device-pg-a")
	if err != nil || created {
		t.Fatalf("同设备重绑应幂等返回 (false, nil)，得到 (%v, %v)", created, err)
	}

	if _, err := s.BindDevice(ctx, cdk.ID, "device-pg-b"); err != nil {
		t.Fatalf("第二个设备绑定失败: %v", err)
	}
	if _, err := s.BindDevice(ctx, cdk.ID, "device-pg-c"); !errors.Is(err, ErrLimitExceeded) {
		t.Errorf("超出次数上限应返回 ErrLimitExceeded，得到 %v", err)
	}

	act, err := s.GetActivation(ctx, cdk.ID, "device-pg-b")
	if err != nil {
		t.Fatalf("GetActivation: %v", err)
	}
	if act.Code != cdk.Code || act.AppSlug != "sujiya" || act.DeviceID != "device-pg-b" || act.ActivatedAt.IsZero() {
		t.Errorf("激活记录回读异常: %+v", act)
	}

	if err := s.UnbindDevice(ctx, cdk.ID, "device-pg-b"); err != nil {
		t.Fatalf("UnbindDevice: %v", err)
	}
	if err := s.UnbindDevice(ctx, cdk.ID, "device-pg-b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("重复解绑应返回 ErrNotFound，得到 %v", err)
	}
	if _, err := s.GetActivation(ctx, cdk.ID, "device-pg-b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("解绑后激活记录应不存在，得到 %v", err)
	}

	// 名额已释放，第三个设备可绑定
	if created, err := s.BindDevice(ctx, cdk.ID, "device-pg-c"); err != nil || !created {
		t.Errorf("解绑释放名额后应可绑定新设备，得到 (%v, %v)", created, err)
	}
}

// 拉黑：RevokeCDKsByOrder 写入拉黑信息并同事务解绑全部设备
func TestPGRevokeCDKsByOrder(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	order, cdk := newPaidOrderWithCDK(t, s, ctx, 2)
	for _, d := range []string{"device-rv-a", "device-rv-b"} {
		if _, err := s.BindDevice(ctx, cdk.ID, d); err != nil {
			t.Fatalf("绑定 %s 失败: %v", d, err)
		}
	}

	if err := s.RevokeCDKsByOrder(ctx, order.ID, RevokeReasonRefund); err != nil {
		t.Fatalf("RevokeCDKsByOrder: %v", err)
	}

	got, err := s.GetCDKByCode(ctx, cdk.Code)
	if err != nil {
		t.Fatalf("拉黑后仍可按 code 查询黑名单信息: %v", err)
	}
	if !got.Revoked || got.RevokedAt == nil || got.RevokeReason != string(RevokeReasonRefund) {
		t.Errorf("拉黑信息不完整: Revoked=%v RevokedAt=%v Reason=%q", got.Revoked, got.RevokedAt, got.RevokeReason)
	}

	for _, d := range []string{"device-rv-a", "device-rv-b"} {
		if _, err := s.GetActivation(ctx, cdk.ID, d); !errors.Is(err, ErrNotFound) {
			t.Errorf("拉黑后设备 %s 的绑定应被清除，得到 %v", d, err)
		}
	}
	if _, err := s.BindDevice(ctx, cdk.ID, "device-rv-c"); !errors.Is(err, ErrRevoked) {
		t.Errorf("拉黑后新设备绑定应返回 ErrRevoked，得到 %v", err)
	}

	// 拉黑后订单查询不再带出该 CDK
	o, err := s.GetOrderByNo(ctx, order.OrderNo)
	if err != nil {
		t.Fatalf("GetOrderByNo: %v", err)
	}
	if o.CDK != "" {
		t.Errorf("已拉黑 CDK 不应再出现在订单中，得到 %q", o.CDK)
	}
}

// 版本分发：数字分段排序（1.2.10 > 1.9.0）、平台/通道过滤、重复发布冲突
func TestPGLatestVersionOrdering(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	for _, v := range []string{"1.2.9", "1.2.10", "1.9.0", "1.10.0"} {
		if err := s.PublishVersion(ctx, &Version{
			AppSlug: "sujiya", Version: v, Platform: "windows", Channel: "stable",
			SourceType: DownloadSourceGitHub, DownloadURL: "https://example.com/" + v, Notes: "v" + v,
		}); err != nil {
			t.Fatalf("PublishVersion %s: %v", v, err)
		}
	}
	if err := s.PublishVersion(ctx, &Version{
		AppSlug: "sujiya", Version: "2.0.0", Platform: "windows", Channel: "beta",
		DownloadURL: "https://example.com/beta",
	}); err != nil {
		t.Fatalf("PublishVersion beta: %v", err)
	}

	latest, err := s.LatestVersion(ctx, "sujiya", "windows", "stable")
	if err != nil {
		t.Fatalf("LatestVersion: %v", err)
	}
	// 数字分段比较：1.10.0 > 1.9.0（字典序会误判），1.2.10 > 1.2.9
	if latest.Version != "1.10.0" {
		t.Errorf("最新版本 = %q, want 1.10.0（数字分段比较，非字典序）", latest.Version)
	}
	if latest.SourceType != DownloadSourceGitHub || latest.DownloadURL == "" || latest.ForceUpdate {
		t.Errorf("版本字段回读异常: %+v", latest)
	}

	// beta 通道不混入 stable
	beta, err := s.LatestVersion(ctx, "sujiya", "windows", "beta")
	if err != nil {
		t.Fatalf("LatestVersion beta: %v", err)
	}
	if beta.Version != "2.0.0" {
		t.Errorf("beta 最新版本 = %q, want 2.0.0", beta.Version)
	}
	if beta.SourceType != DownloadSourceOSSCDN {
		t.Errorf("未指定 sourceType 应默认 oss_cdn，得到 %q", beta.SourceType)
	}

	if err := s.PublishVersion(ctx, &Version{
		AppSlug: "sujiya", Version: "1.2.10", Platform: "windows", Channel: "stable",
		DownloadURL: "https://example.com/dup",
	}); !errors.Is(err, ErrDuplicate) {
		t.Errorf("同平台/通道/版本重复发布应返回 ErrDuplicate，得到 %v", err)
	}
	if _, err := s.LatestVersion(ctx, "jianqiexia", "windows", "stable"); !errors.Is(err, ErrNotFound) {
		t.Errorf("无版本记录应返回 ErrNotFound，得到 %v", err)
	}
}

// 应用更新：features 整体替换、封面与配图 URL 往返、下架后公开接口不可见
func TestPGUpdateAppFeaturesAndImages(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	app, err := s.GetAppBySlug(ctx, "jianqiexia")
	if err != nil {
		t.Fatalf("获取种子应用失败: %v", err)
	}
	app.CoverImageURL = "/uploads/cover-test.png"
	app.Features = []Feature{
		{Title: "新功能一", Text: "整体替换后的第一个", ImageURL: "/uploads/feat-1.png"},
		{Title: "新功能二", Text: "整体替换后的第二个"},
	}
	if err := s.UpdateApp(ctx, app); err != nil {
		t.Fatalf("UpdateApp: %v", err)
	}

	got, err := s.GetAppBySlug(ctx, "jianqiexia")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	if got.CoverImageURL != "/uploads/cover-test.png" {
		t.Errorf("封面往返异常: cover=%q", got.CoverImageURL)
	}
	if len(got.Features) != 2 {
		t.Fatalf("features 应整体替换为 2 条，得到 %d 条", len(got.Features))
	}
	if got.Features[0].ImageURL != "/uploads/feat-1.png" || got.Features[1].ImageURL != "" {
		t.Errorf("功能配图往返异常: %+v", got.Features)
	}
	if got.Features[0].Title != "新功能一" || got.Features[1].Title != "新功能二" {
		t.Errorf("功能顺序异常: %+v", got.Features)
	}

	// 下架后前台不可见，管理列表仍可见
	app.OnSale = false
	if err := s.UpdateApp(ctx, app); err != nil {
		t.Fatalf("UpdateApp 下架: %v", err)
	}
	if _, err := s.GetAppBySlug(ctx, "jianqiexia"); !errors.Is(err, ErrNotFound) {
		t.Errorf("下架应用公开查询应返回 ErrNotFound，得到 %v", err)
	}
	all, err := s.ListAllApps(ctx)
	if err != nil {
		t.Fatalf("ListAllApps: %v", err)
	}
	found := false
	for _, a := range all {
		if a.Slug == "jianqiexia" {
			found = true
		}
	}
	if !found {
		t.Error("下架应用应仍在管理列表中")
	}

	// 恢复上架，避免影响其他用例对种子数据的假设
	app.OnSale = true
	if err := s.UpdateApp(ctx, app); err != nil {
		t.Fatalf("UpdateApp 恢复上架: %v", err)
	}
}

// 授权等级 CRUD 往返与唯一约束
func TestPGLicenseLevelCRUD(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	level := &LicenseLevel{
		AppSlug: "sujiya", Name: "pgtest", Label: "测试等级",
		Description: "集成测试专用", PublicKey: "pub-key-pem", PrivateKey: "priv-key-pem",
		Features: []string{"pro", "ocr"}, Enabled: true,
	}
	if err := s.CreateLicenseLevel(ctx, level); err != nil {
		t.Fatalf("CreateLicenseLevel: %v", err)
	}
	if level.ID == 0 || level.CreatedAt.IsZero() {
		t.Error("创建应回填 ID 与 CreatedAt")
	}

	got, err := s.GetLicenseLevel(ctx, "sujiya", "pgtest")
	if err != nil {
		t.Fatalf("GetLicenseLevel: %v", err)
	}
	if got.Label != "测试等级" || got.PublicKey != "pub-key-pem" || got.PrivateKey != "priv-key-pem" {
		t.Errorf("等级字段往返异常: %+v", got)
	}
	if len(got.Features) != 2 || got.Features[0] != "pro" || got.Features[1] != "ocr" {
		t.Errorf("功能列表往返异常: %+v", got.Features)
	}
	if !got.Enabled {
		t.Error("新建等级应默认可用")
	}

	// 停用往返（verify 停用语义依赖该字段）
	got.Enabled = false
	got.Label = "测试等级（停用）"
	if err := s.UpdateLicenseLevel(ctx, got); err != nil {
		t.Fatalf("UpdateLicenseLevel: %v", err)
	}
	updated, err := s.GetLicenseLevelByID(ctx, got.ID)
	if err != nil {
		t.Fatalf("GetLicenseLevelByID: %v", err)
	}
	if updated.Enabled || updated.Label != "测试等级（停用）" {
		t.Errorf("更新未生效: enabled=%v label=%q", updated.Enabled, updated.Label)
	}

	levels, err := s.ListLicenseLevels(ctx, "sujiya")
	if err != nil {
		t.Fatalf("ListLicenseLevels: %v", err)
	}
	count := 0
	for _, l := range levels {
		if l.AppSlug == "sujiya" {
			count++
		}
	}
	if count == 0 {
		t.Error("ListLicenseLevels 应包含新等级")
	}

	dup := &LicenseLevel{AppSlug: "sujiya", Name: "pgtest", PublicKey: "x", PrivateKey: "y"}
	if err := s.CreateLicenseLevel(ctx, dup); !errors.Is(err, ErrDuplicate) {
		t.Errorf("同应用重名等级应返回 ErrDuplicate，得到 %v", err)
	}
	missing := &LicenseLevel{AppSlug: "no-such-app", Name: "pgtest", PublicKey: "x", PrivateKey: "y"}
	if err := s.CreateLicenseLevel(ctx, missing); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在的应用应返回 ErrNotFound，得到 %v", err)
	}

	if err := s.DeleteLicenseLevel(ctx, got.ID); err != nil {
		t.Fatalf("DeleteLicenseLevel: %v", err)
	}
	if _, err := s.GetLicenseLevel(ctx, "sujiya", "pgtest"); !errors.Is(err, ErrNotFound) {
		t.Errorf("删除后查询应返回 ErrNotFound，得到 %v", err)
	}
	if err := s.DeleteLicenseLevel(ctx, got.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("重复删除应返回 ErrNotFound，得到 %v", err)
	}
}

// TestPGTrackingEvents 覆盖 canonical 埋点落库与看板聚合（tracking_events 表）。
func TestPGTrackingEvents(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	app, err := s.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug: %v", err)
	}
	// 自建一个专用产品，避免依赖其它测试可能删除的 seed 产品（jianqiexia）
	other := &App{Slug: "pg-analytics", Name: "PG 埋点测试", Category: "测试", Price: 1}
	if err := s.CreateApp(ctx, other); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}

	now := time.Now()
	evs := []TrackingEvent{
		{AppID: app.ID, EventType: "session", DeviceID: "dev-a", LicenseStatus: "pro", Version: "0.5.0", OS: "Windows", Arch: "x86_64", EventAt: now.Add(-2 * time.Hour), ReceivedAt: now, Payload: []byte(`{"imagesViewed":3,"formats":{"jpg":3}}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "dev-a", LicenseStatus: "pro", Version: "0.5.0", OS: "Windows", Arch: "x86_64", EventAt: now.Add(-time.Hour), ReceivedAt: now, Payload: []byte(`{"imagesViewed":5,"formats":{"jpg":5,"png":1}}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "dev-b", LicenseStatus: "free", Version: "0.4.1", OS: "Windows", Arch: "x86_64", EventAt: now, ReceivedAt: now, Payload: []byte(`{"imagesViewed":1,"formats":{"jpg":1}}`)},
		{AppID: other.ID, EventType: "session", DeviceID: "dev-c", LicenseStatus: "free", Version: "0.2.0", OS: "macOS", Arch: "arm64", EventAt: now, ReceivedAt: now, Payload: []byte(`{}`)},
	}
	for i := range evs {
		if err := s.RecordTrackingEvent(ctx, &evs[i]); err != nil {
			t.Fatalf("RecordTrackingEvent #%d: %v", i, err)
		}
	}

	// 全部应用聚合
	sum, err := s.TrackingSummary(ctx, "", 14)
	if err != nil {
		t.Fatalf("TrackingSummary(all): %v", err)
	}
	if sum.Totals.Sessions != 4 {
		t.Errorf("Sessions = %d, want 4", sum.Totals.Sessions)
	}
	if sum.Totals.ActiveDevices != 3 {
		t.Errorf("ActiveDevices = %d, want 3", sum.Totals.ActiveDevices)
	}
	if sum.Totals.PaidSessions != 2 || sum.Totals.FreeSessions != 2 {
		t.Errorf("Paid/Free = %d/%d, want 2/2", sum.Totals.PaidSessions, sum.Totals.FreeSessions)
	}
	if len(sum.Daily) != 14 {
		t.Errorf("Daily 长度 = %d, want 14（零值日期应补齐）", len(sum.Daily))
	}
	if sum.Daily[len(sum.Daily)-1].Sessions != 4 {
		t.Errorf("今日会话数 = %d, want 4", sum.Daily[len(sum.Daily)-1].Sessions)
	}
	if len(sum.ByVersion) != 3 {
		t.Errorf("ByVersion 长度 = %d, want 3", len(sum.ByVersion))
	}
	if len(sum.ByOS) != 2 {
		t.Errorf("ByOS 长度 = %d, want 2", len(sum.ByOS))
	}
	if len(sum.ByFeature) != 2 || sum.ByFeature[0].Key != "sujiya/jpg" || sum.ByFeature[0].Count != 9 ||
		sum.ByFeature[1].Key != "sujiya/png" || sum.ByFeature[1].Count != 1 {
		t.Errorf("ByFeature = %+v, want sujiya/jpg=9, sujiya/png=1（全部应用按 appSlug 拆桶）", sum.ByFeature)
	}

	// 按应用过滤：sujiya 3 条
	only, err := s.TrackingSummary(ctx, "sujiya", 14)
	if err != nil {
		t.Fatalf("TrackingSummary(sujiya): %v", err)
	}
	if only.Totals.Sessions != 3 || only.Totals.ActiveDevices != 2 {
		t.Errorf("sujiya Sessions/Devices = %d/%d, want 3/2", only.Totals.Sessions, only.Totals.ActiveDevices)
	}

	// 不存在的应用返回 ErrNotFound
	if _, err := s.TrackingSummary(ctx, "no-such-app", 14); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在应用 err = %v, want ErrNotFound", err)
	}

	// 删除产品级联清理埋点
	if err := s.DeleteApp(ctx, "pg-analytics"); err != nil {
		t.Fatalf("DeleteApp(pg-analytics): %v", err)
	}
	after, err := s.TrackingSummary(ctx, "", 14)
	if err != nil {
		t.Fatalf("TrackingSummary(after delete): %v", err)
	}
	if after.Totals.Sessions != 3 {
		t.Errorf("删除产品后 Sessions = %d, want 3（埋点应随产品级联清理）", after.Totals.Sessions)
	}
}

func TestPGTrackingSummaryWindowStartsAtLocalDay(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	app := &App{Slug: "pg-window", Name: "PG 窗口测试", Category: "测试", Price: 1, OnSale: true}
	if err := s.CreateApp(ctx, app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	t.Cleanup(func() { _ = s.DeleteApp(ctx, app.Slug) })

	now := time.Now()
	events := []TrackingEvent{
		{AppID: app.ID, EventType: "session", DeviceID: "window-device", LicenseStatus: "pro",
			Version: "0.5.0", OS: "Windows", EventAt: now.AddDate(0, 0, -1), ReceivedAt: now.AddDate(0, 0, -1),
			Payload: []byte("{}")},
		{AppID: app.ID, EventType: "session", DeviceID: "window-device", LicenseStatus: "pro",
			Version: "0.5.0", OS: "Windows", EventAt: now, ReceivedAt: now,
			Payload: []byte("{}")},
	}
	for i := range events {
		if err := s.RecordTrackingEvent(ctx, &events[i]); err != nil {
			t.Fatalf("RecordTrackingEvent #%d: %v", i, err)
		}
	}

	sum, err := s.TrackingSummary(ctx, app.Slug, 1)
	if err != nil {
		t.Fatalf("TrackingSummary: %v", err)
	}
	if sum.Totals.Sessions != 1 || sum.Totals.ActiveDevices != 1 {
		t.Errorf("近 1 天 Sessions/Devices = %d/%d, want 1/1（昨天事件不应计入自然日窗口）",
			sum.Totals.Sessions, sum.Totals.ActiveDevices)
	}
	if len(sum.Daily) != 1 || sum.Daily[0].Sessions != 1 {
		t.Errorf("Daily = %+v, want 仅今日 1 条会话", sum.Daily)
	}
	if len(sum.ByLicense) != 1 || sum.ByLicense[0].Count != 1 {
		t.Errorf("ByLicense = %+v, want 仅 pro 1 条会话", sum.ByLicense)
	}
}

// TestPGTrackingSummaryClampsFeatureCounts 覆盖 review 修复：客户端可上报超长/超大的
// formats 计数（如接近 int64 上限），聚合必须被钳制而不是让 SUM(bigint) 扫描 int64 溢出
// 或超长字符串 cast bigint 报错导致 /admin/analytics/* 返回 500。
func TestPGTrackingSummaryClampsFeatureCounts(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	app := &App{Slug: "pg-clamp", Name: "PG 钳制测试", Category: "测试", Price: 1, OnSale: true}
	if err := s.CreateApp(ctx, app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	t.Cleanup(func() { _ = s.DeleteApp(ctx, app.Slug) })

	now := time.Now()
	events := []TrackingEvent{
		{AppID: app.ID, EventType: "session", DeviceID: "dev-clamp", LicenseStatus: "pro",
			Version: "0.1.0", OS: "Windows", EventAt: now, ReceivedAt: now,
			Payload: []byte(`{"formats":{"evil":9223372036854775807,"huge19":9999999999999999999,"ok":5}}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "dev-clamp", LicenseStatus: "pro",
			Version: "0.1.0", OS: "Windows", EventAt: now, ReceivedAt: now,
			Payload: []byte(`{"formats":{"evil":9223372036854775807,"ok":3}}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "dev-clamp", LicenseStatus: "pro",
			Version: "0.1.0", OS: "Windows", EventAt: now, ReceivedAt: now,
			Payload: []byte(`{"formats":null}`)},
		{AppID: app.ID, EventType: "session", DeviceID: "dev-clamp", LicenseStatus: "pro",
			Version: "0.1.0", OS: "Windows", EventAt: now, ReceivedAt: now,
			Payload: []byte(`{"formats":{"jpg":"2","ok":4}}`)},
	}
	for i := range events {
		if err := s.RecordTrackingEvent(ctx, &events[i]); err != nil {
			t.Fatalf("RecordTrackingEvent #%d: %v", i, err)
		}
	}

	sum, err := s.TrackingSummary(ctx, app.Slug, 14)
	if err != nil {
		t.Fatalf("TrackingSummary（超大 formats 计数不应导致 500）: %v", err)
	}
	got := map[string]int64{}
	for _, c := range sum.ByFeature {
		got[c.Key] = c.Count
	}
	// 19 位超限值被钳为 0（原实现 SUM 溢出或 cast 报错），合法小值正常累加
	if got["ok"] != 12 {
		t.Errorf("ByFeature[ok] = %d, want 12（合法计数应正常累加）", got["ok"])
	}
	if got["evil"] != 0 || got["huge19"] != 0 {
		t.Errorf("ByFeature = %+v, want evil/huge19 均钳为 0", sum.ByFeature)
	}
	if got["jpg"] != 2 {
		t.Errorf("ByFeature[jpg] = %d, want 2（数字字符串应按 Postgres 规则累加）", got["jpg"])
	}
}

// TestPGTrackingSummaryByFeatureSplitsByApp 覆盖 byFeature 拆桶口径：全部应用时同名
// formats 键（如两类产品各自的 "png"）必须按 "appSlug/格式" 拆开，不得跨应用相加；
// 指定单应用时保持纯格式键。
func TestPGTrackingSummaryByFeatureSplitsByApp(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	a, err := s.GetAppBySlug(ctx, "sujiya")
	if err != nil {
		t.Fatalf("GetAppBySlug(sujiya): %v", err)
	}
	// 其它 PG 测试在本库留下事件（测试共享同一 softcandy_test 库），先清空使全量断言精确
	if _, err := s.pool.Exec(ctx, `DELETE FROM tracking_events`); err != nil {
		t.Fatalf("清理 tracking_events 失败: %v", err)
	}
	b := &App{Slug: "pg-feature-split", Name: "PG 功能拆桶测试", Category: "测试", Price: 1}
	if err := s.CreateApp(ctx, b); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	now := time.Now()
	evs := []TrackingEvent{
		{AppID: a.ID, EventType: "session", DeviceID: "dev-a", ReceivedAt: now, Payload: []byte(`{"formats":{"png":2}}`)},
		{AppID: b.ID, EventType: "session", DeviceID: "dev-b", ReceivedAt: now, Payload: []byte(`{"formats":{"png":3,"txt":1}}`)},
	}
	for i := range evs {
		if err := s.RecordTrackingEvent(ctx, &evs[i]); err != nil {
			t.Fatalf("RecordTrackingEvent #%d: %v", i, err)
		}
	}

	// 全部应用：同名键拆桶
	all, err := s.TrackingSummary(ctx, "", 7)
	if err != nil {
		t.Fatalf("TrackingSummary(全部): %v", err)
	}
	got := map[string]int64{}
	for _, c := range all.ByFeature {
		got[c.Key] = c.Count
	}
	if got["sujiya/png"] != 2 || got["pg-feature-split/png"] != 3 || got["pg-feature-split/txt"] != 1 {
		t.Fatalf("ByFeature = %+v, want sujiya/png=2, pg-feature-split/png=3, pg-feature-split/txt=1", all.ByFeature)
	}
	if got["png"] != 0 {
		t.Fatalf("ByFeature 出现未拆桶的裸键 png: %+v", all.ByFeature)
	}

	// 指定单应用：纯格式键
	one, err := s.TrackingSummary(ctx, "sujiya", 7)
	if err != nil {
		t.Fatalf("TrackingSummary(sujiya): %v", err)
	}
	if len(one.ByFeature) != 1 || one.ByFeature[0].Key != "png" || one.ByFeature[0].Count != 2 {
		t.Fatalf("ByFeature(sujiya) = %+v, want png=2", one.ByFeature)
	}
}

// TestPGTrackingRetention 覆盖 Postgres 留存分析（口径与 Memory 一致）：
// cohort 日 = 设备首次活跃日；留存点为 cohort 日 + 1/3/7 天仍活跃的设备数/率；
// 未到期点不返回；按 app 过滤与不存在 app 返回 ErrNotFound。
func TestPGTrackingRetention(t *testing.T) {
	s := pg(t)
	ctx := context.Background()

	app := &App{Slug: "pg-retention", Name: "PG 留存测试", Category: "测试", Price: 1, OnSale: true}
	if err := s.CreateApp(ctx, app); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	t.Cleanup(func() { _ = s.DeleteApp(ctx, app.Slug) })

	now := time.Now()
	noon := func(daysAgo int) time.Time {
		d := now.AddDate(0, 0, -daysAgo)
		return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, d.Location())
	}
	basic := TrackingEvent{EventType: "session", LicenseStatus: "free",
		Version: "0.5.0", OS: "Windows", Arch: "x86_64", Payload: []byte("{}")}
	mk := func(device string, daysAgo int) TrackingEvent {
		e := basic
		e.AppID = app.ID
		e.DeviceID = device
		e.EventAt = noon(daysAgo)
		e.ReceivedAt = noon(daysAgo)
		return e
	}
	events := []TrackingEvent{
		mk("pgd0", 1), mk("pgd0", 0), // 昨天首次 + 今天活跃 → 第 1 天留存
		mk("pgd1", 1),                // 昨天首次 + 今天不活跃 → 第 1 天流失
		mk("pgd2", 4), mk("pgd2", 1), // 4 天前首次 + 昨天活跃 → 第 3 天留存
		mk("pgd3", 0), // 今天首次 → 全部未到期
	}
	for i := range events {
		if err := s.RecordTrackingEvent(ctx, &events[i]); err != nil {
			t.Fatalf("RecordTrackingEvent #%d: %v", i, err)
		}
	}

	ret, err := s.TrackingRetention(ctx, app.Slug, 7)
	if err != nil {
		t.Fatalf("TrackingRetention: %v", err)
	}
	if len(ret.Cohorts) != 7 {
		t.Fatalf("Cohorts 长度 = %d, want 7（零值日期补齐）", len(ret.Cohorts))
	}
	byDay := map[string]RetentionCohort{}
	for _, c := range ret.Cohorts {
		byDay[c.Date] = c
	}
	yesterday := noon(1).Format("2006-01-02")
	today := noon(0).Format("2006-01-02")
	day4ago := noon(4).Format("2006-01-02")
	day2ago := noon(2).Format("2006-01-02")
	find := func(pts []RetentionPoint, day int) *RetentionPoint {
		for i := range pts {
			if pts[i].Day == day {
				return &pts[i]
			}
		}
		return nil
	}

	// 零 cohort 日期应返回空 retention（与 Memory 保持一致，而不是 "0 / 0.0%"）。
	if c := byDay[day2ago]; c.Devices != 0 || len(c.Retention) != 0 {
		t.Errorf("day2ago 零 cohort 行 = %+v, want Devices=0 Retention=[]", c)
	}

	c := byDay[yesterday]
	if c.Devices != 2 {
		t.Errorf("昨天 cohort 设备数 = %d, want 2", c.Devices)
	}
	if p := find(c.Retention, 1); p == nil || p.Devices != 1 || p.Rate != 50 {
		t.Errorf("昨天 cohort 第 1 天留存 = %+v, want Devices=1 Rate=50", p)
	}
	if p := find(c.Retention, 3); p != nil {
		t.Errorf("昨天 cohort 第 3 天未到期却返回: %+v", p)
	}

	c4 := byDay[day4ago]
	if c4.Devices != 1 {
		t.Errorf("day4ago cohort 设备数 = %d, want 1", c4.Devices)
	}
	if p := find(c4.Retention, 1); p == nil || p.Devices != 0 {
		t.Errorf("day4ago cohort 第 1 天留存 = %+v, want Devices=0", p)
	}
	if p := find(c4.Retention, 3); p == nil || p.Devices != 1 || p.Rate != 100 {
		t.Errorf("day4ago cohort 第 3 天留存 = %+v, want Devices=1 Rate=100", p)
	}

	ct := byDay[today]
	if ct.Devices != 1 {
		t.Errorf("今天 cohort 设备数 = %d, want 1", ct.Devices)
	}
	if len(ct.Retention) != 0 {
		t.Errorf("今天 cohort 留存点 = %+v, want 空（全部未到期）", ct.Retention)
	}

	if _, err := s.TrackingRetention(ctx, "no-such-app", 7); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在 app err = %v, want ErrNotFound", err)
	}
}

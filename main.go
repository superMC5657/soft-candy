package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // 内嵌时区库，无系统 tzdata 的环境（如精简 Linux）也能加载 Asia/Shanghai

	"github.com/gin-gonic/gin"

	"soft-candy/internal/analytics"
	"soft-candy/internal/api"
	"soft-candy/internal/auth"
	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

//go:embed sql/schema.sql
var schemaSQL string

// 前端构建产物打进单二进制（共识第 5 节）。构建前先执行 cd web && npm run build
//
//go:embed all:web/dist
var webDist embed.FS

func main() {
	// 时间口径统一北京时间：日志、看板自然日窗口、outbox 退避等本地时间运算都以
	// Asia/Shanghai 为准，不随宿主机时区漂移；数据库侧由 postgres 容器 TZ 对齐
	// （见 docker-compose.yml），生产系统 PostgreSQL 需配置 timezone='Asia/Shanghai'
	// （见 docs/project-status.md §4.4）。timestamptz 存的是绝对时刻，此设置只影响
	// 展示与按日切分，不涉及数据迁移。
	beijing, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		log.Fatalf("加载 Asia/Shanghai 时区失败: %v", err)
	}
	time.Local = beijing

	cfg := config.Load()

	ctx := context.Background()
	st, err := initStore(ctx, cfg)
	if err != nil {
		log.Fatalf("存储初始化失败: %v", err)
	}

	payProvider, err := initPayProvider(cfg)
	if err != nil {
		log.Fatalf("支付渠道初始化失败: %v", err)
	}
	mailSender := initMailSender(cfg)
	// 异步发信队列：Send 只入队立即返回，worker 发送 + 失败指数退避重试，
	// 支付回调/补发/退款不再被 SMTP 阻塞。
	// 存储实现支持 Outbox 时走持久化队列：postgres 落库 mail_outbox 不丢邮件，
	// memory 也复用同一队列语义便于管理端联调（重启即丢）。
	if outbox, ok := st.(mail.Outbox); ok {
		mailSender = mail.NewPersistentQueue(mailSender, outbox, mail.QueueConfig{})
	} else {
		mailSender = mail.NewQueue(mailSender, mail.QueueConfig{})
	}

	log.Printf("启动配置: store=%s payment=%s mail=%s", cfg.StoreDriver, payProvider.Name(), mailSender.Name())

	if cfg.StoreDriver == "memory" {
		log.Println("警告: STORE_DRIVER=memory 仅供本地联调，重启后数据丢失；生产必须用 postgres")
	}

	server := api.NewServer(cfg, st, payProvider, mailSender)
	// 埋点统一走通用会话组件：不按 slug 注册专用组件，任何产品上报都解析公共字段
	// （deviceId / licenseStatus / version / os / arch / sessionStart / sessionEnd）并落库
	// tracking_events，应用自有字段由 payload JSONB 原样保留——slug 改名不再影响上报链路
	// （见 docs/tracking-design.md §6.2）。落库失败进入 analytics_outbox 排队重试
	// （后台 worker 重新投递，进程重启不丢排队事件）；入队也失败时只记日志、不阻塞上报。
	directSink := func(ctx context.Context, e analytics.Event) error {
		receivedAt := e.ReceivedAt
		if receivedAt.IsZero() {
			receivedAt = time.Now()
		}
		return st.RecordTrackingEvent(ctx, &store.TrackingEvent{
			AppID:         e.AppID,
			EventType:     e.EventType,
			DeviceID:      e.DeviceID,
			LicenseStatus: e.LicenseStatus,
			Version:       e.Version,
			OS:            e.OS,
			Arch:          e.Arch,
			EventAt:       e.EventAt,
			ReceivedAt:    receivedAt,
			Payload:       e.Payload,
		})
	}
	var analyticsQueue *analytics.PersistentQueue
	if outbox, ok := st.(analytics.Outbox); ok {
		analyticsQueue = analytics.NewPersistentQueue(directSink, outbox, analytics.OutboxConfig{})
	}
	// 落库入口（directSink）+ outbox 排队重试由统一会话组件使用。
	sink := func(ctx context.Context, e analytics.Event) error {
		if err := directSink(ctx, e); err != nil {
			if analyticsQueue != nil {
				if qErr := analyticsQueue.Enqueue(ctx, e); qErr != nil {
					log.Printf("[analytics] appID=%d 落库失败且入队失败（同故障面，数据尽力而为）: %v", e.AppID, err)
				} else {
					log.Printf("[analytics] appID=%d 落库失败，已入 analytics_outbox 排队重试: %v", e.AppID, err)
				}
			}
			return err // 组件记录「落库失败（忽略，不影响上报）」
		}
		return nil
	}
	session := analytics.NewSession()
	session.Sink = sink
	// fallback 即统一组件：全部应用（含未注册 slug）都解析公共字段落库
	server.Analytics = analytics.NewRegistry(session)
	server.Auth = initAuthenticator(cfg)

	r := gin.Default()
	server.Register(r)
	mountUploads(r, cfg.UploadDir)
	mountSPA(r)

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: r}

	go func() {
		log.Printf("商店服务监听 :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("监听失败: %v", err)
		}
	}()

	// 优雅关停
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("正在关停…")
	shutdownCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("关停异常: %v", err)
	}
	// 等待邮件队列把已入队的邮件发完（独立 5s 预算，避免被 HTTP 关停耗尽；超时丢弃剩余）
	queueCtx, queueCancel := context.WithTimeout(ctx, 5*time.Second)
	defer queueCancel()
	switch q := mailSender.(type) {
	case *mail.Queue:
		q.Close(queueCtx)
	case *mail.PersistentQueue:
		q.Close(queueCtx)
	}
	// 埋点重试队列同样排空到期事件；剩余事件留在 outbox，下次启动续投
	if analyticsQueue != nil {
		analyticsQueue.Close(queueCtx)
	}
}

func initStore(ctx context.Context, cfg *config.Config) (store.Store, error) {
	switch cfg.StoreDriver {
	case "postgres":
		if cfg.DatabaseURL == "" {
			return nil, os.ErrNotExist
		}
		return store.NewPostgresStore(ctx, cfg.DatabaseURL, schemaSQL)
	default:
		return store.NewMemoryStore(), nil
	}
}

func initPayProvider(cfg *config.Config) (pay.Provider, error) {
	switch cfg.PaymentProvider {
	case "hupijiao":
		if cfg.HupijiaoAppID == "" || cfg.HupijiaoSecret == "" {
			return nil, os.ErrPermission
		}
		return &pay.HupijiaoProvider{
			AppID:     cfg.HupijiaoAppID,
			Secret:    cfg.HupijiaoSecret,
			APIURL:    cfg.HupijiaoAPIURL,
			RefundURL: cfg.HupijiaoRefundURL,
		}, nil
	default:
		return &pay.MockProvider{SiteBaseURL: cfg.SiteBaseURL}, nil
	}
}

func initMailSender(cfg *config.Config) mail.Sender {
	if cfg.MailProvider == "smtp" && cfg.SMTPUser != "" {
		return &mail.SMTPSender{
			Host: cfg.SMTPHost,
			Port: cfg.SMTPPort,
			User: cfg.SMTPUser,
			Pass: cfg.SMTPPass,
			From: cfg.SMTPFrom,
		}
	}
	return &mail.ConsoleSender{}
}

// initAuthenticator 构建单管理员认证器。未配置的凭据在启动时一次性生成并打印，
// 方便本地首登；生产环境必须通过环境变量固化（否则重启即变）。
func initAuthenticator(cfg *config.Config) *auth.Authenticator {
	password := cfg.AdminPassword
	if password == "" {
		password = auth.RandomPassword()
		log.Printf("[admin] 未配置 ADMIN_PASSWORD，生成一次性密码: %s（生产必须用环境变量设置）", password)
	}
	totpSecret := cfg.AdminTOTPSecret
	if cfg.AdminTOTPEnabled && totpSecret == "" {
		totpSecret = auth.RandomTOTPSecret()
		log.Printf("[admin] 未配置 ADMIN_TOTP_SECRET，生成 TOTP 密钥，请用绑定器 App 添加: %s", auth.OTPAuthURI("软糖铺", "admin", totpSecret))
	}
	if !cfg.AdminTOTPEnabled {
		log.Println("[admin] ADMIN_TOTP_ENABLED=false，管理后台登录不要求动态码")
	}
	jwtSecret := []byte(cfg.AdminJWTSecret)
	if cfg.AdminJWTSecret == "" {
		jwtSecret = auth.RandomBytes(32)
		log.Println("[admin] 未配置 ADMIN_JWT_SECRET，本次会话用随机密钥（重启后登录失效）")
	}
	return auth.NewAuthenticator(password, totpSecret, cfg.AdminTOTPEnabled, jwtSecret, cfg.AdminTokenTTL)
}

// mountUploads 服务管理端上传的图片（本地磁盘 UPLOAD_DIR）。
// 文件名随机、换图即换名，可按 immutable 永久缓存；备份时需要连同该目录一起备份。
func mountUploads(r *gin.Engine, dir string) {
	if err := os.MkdirAll(filepath.Join(dir, api.UploadAppSubdir), 0o755); err != nil {
		log.Fatalf("创建上传目录失败: %v", err)
	}
	files := http.StripPrefix("/uploads/", http.FileServer(http.Dir(dir)))
	r.GET("/uploads/*filepath", func(c *gin.Context) {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(c.Writer, c.Request)
	})
}

// mountSPA 用 go:embed 的前端产物服务静态资源，非 /api 路径回退 index.html（Vue Router history 模式）
func mountSPA(r *gin.Engine) {
	spaFS, err := fs.Sub(webDist, "web/dist")
	if err != nil {
		log.Fatalf("读取内嵌前端产物失败: %v", err)
	}
	fileServer := http.FileServer(http.FS(spaFS))

	r.NoRoute(gin.WrapH(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"NOT_FOUND","message":"接口不存在"}`))
			return
		}
		// 存在的静态文件直接服务，其余回退 index.html
		if p := strings.TrimPrefix(req.URL.Path, "/"); p != "" {
			if f, err := spaFS.Open(p); err == nil {
				f.Close()
				fileServer.ServeHTTP(w, req)
				return
			}
		}
		req.URL.Path = "/"
		fileServer.ServeHTTP(w, req)
	})))
}

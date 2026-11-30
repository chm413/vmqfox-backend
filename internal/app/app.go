package app

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/hulisang/vmqfox-backend/internal/adapter/httpclient"
	"github.com/hulisang/vmqfox-backend/internal/adapter/mysql"
	"github.com/hulisang/vmqfox-backend/internal/adapter/qrcodeimage"
	"github.com/hulisang/vmqfox-backend/internal/adapter/system"
	"github.com/hulisang/vmqfox-backend/internal/auth"
	"github.com/hulisang/vmqfox-backend/internal/config"
	"github.com/hulisang/vmqfox-backend/internal/domain/secret"
	transport "github.com/hulisang/vmqfox-backend/internal/http"
	"github.com/hulisang/vmqfox-backend/internal/http/handler"
	"github.com/hulisang/vmqfox-backend/internal/http/middleware"
	"github.com/hulisang/vmqfox-backend/internal/job"
	"github.com/hulisang/vmqfox-backend/internal/tunables"
	"github.com/hulisang/vmqfox-backend/internal/usecase"
	"gorm.io/gorm"
)

type backgroundJob interface {
	Run(context.Context)
}

type App struct {
	server     *http.Server
	db         *gorm.DB
	jobs       []backgroundJob
	tunables   *tunables.Store
	jobsCancel context.CancelFunc
	jobsWG     sync.WaitGroup
	start      sync.Once
	close      sync.Once
	closeErr   error

	// MerchantRepo / MerchantKeyRepo 暂时没有 handler 消费，先由装配层持有，
	// 供 P1 的商户管理用例直接复用同一批仓储实例——避免每个用例各自 New 一份，
	// 导致事务边界与连接池使用不可控。
	MerchantRepo    *mysql.MerchantRepository
	MerchantKeyRepo *mysql.MerchantKeyRepository
	// MasterKeys 是主密钥 Box；未配置 VMQ_MASTER_KEY 时为 nil，所有加解密会返回
	// ErrNoMasterKey，绝不退化为明文。nil 与非 nil 的判定只发生在用例层。
	MasterKeys *secret.Box
}

func New(cfg config.Config, db *gorm.DB, tokenParser *auth.TokenService, logger *log.Logger) (*App, error) {
	if db == nil {
		return nil, errors.New("数据库连接不能为空")
	}
	if tokenParser == nil {
		return nil, errors.New("Token 服务不能为空")
	}
	if logger == nil {
		logger = log.Default()
	}

	if cfg.Server.Mode != "" {
		gin.SetMode(cfg.Server.Mode)
	}
	status := newStatusProvider(db, cfg)
	transactions := mysql.NewTransactionManager(db)
	credentials := mysql.NewAdminCredentialRepository(db)
	settings := mysql.NewSettingRepository(db)
	orders := mysql.NewOrderRepository(db)
	priceLocks := mysql.NewPriceLockRepository(db)
	qrcodes := mysql.NewQRCodeRepository(db)
	paymentEvents := mysql.NewPaymentEventRepository(db)
	outbox := mysql.NewOutboxRepository(db)
	merchantRepo := mysql.NewMerchantRepository(db)
	merchantKeyRepo := mysql.NewMerchantKeyRepository(db)
	clock := system.Clock{}
	publicTokens := system.PublicTokenGenerator{}
	passwords := auth.NewBcryptPasswordHasher()
	qrImageCodec := qrcodeimage.New()

	// 运行参数快照：环境变量只作为默认层，数据库设置优先。
	// 首次 Reload 失败不阻塞启动（例如手工把某个值写坏），继续用环境变量默认值，
	// 后台保存一次合法值或下一次轮询即可恢复。
	tunableStore := tunables.New(settings, cfg.TunablesFromConfig(), logger)
	if reloadErr := tunableStore.Reload(context.Background()); reloadErr != nil {
		logger.Printf("运行参数加载失败，暂用环境变量默认值: %v", reloadErr)
	}

	// 主密钥自检放在用例装配之前：配错/缺失的主密钥必须比任何服务先失败，
	// 否则会出现「进程起来了、界面正常、所有商户验签失败」的静默故障。
	masterKeys, err := configureMasterKey(cfg.MasterKey, settings, logger)
	if err != nil {
		return nil, err
	}

	authService, err := usecase.NewAuthService(usecase.AuthServiceDeps{
		Credentials: credentials,
		Passwords:   passwords,
		Tokens:      tokenParser,
	})
	if err != nil {
		return nil, err
	}
	settingsService, err := usecase.NewSettingsService(usecase.SettingsServiceDeps{
		Transactions: transactions,
		Credentials:  credentials,
		Passwords:    passwords,
		Settings:     settings,
		Clock:        clock,
		Tunables:     tunableStore,
		Reloader:     tunableStore,
	})
	if err != nil {
		return nil, err
	}
	qrImageService, err := usecase.NewQRCodeImageService(usecase.QRCodeImageServiceDeps{
		Codec: qrImageCodec,
	})
	if err != nil {
		return nil, err
	}
	qrCodeService, err := usecase.NewQRCodeService(usecase.QRCodeServiceDeps{
		QRCodes: qrcodes,
	})
	if err != nil {
		return nil, err
	}
	merchantService, err := usecase.NewMerchantService(usecase.MerchantServiceDeps{
		Merchants: merchantRepo,
		Keys:      merchantKeyRepo,
		Secrets:   masterKeys,
		Now:       clock.Now,
	})
	if err != nil {
		return nil, err
	}
	orderService, err := usecase.NewOrderService(usecase.OrderServiceDeps{
		Transactions: transactions,
		Orders:       orders,
		PriceLocks:   priceLocks,
		QRCodes:      qrcodes,
		Settings:     settings,
		Outbox:       outbox,
		Clock:        clock,
		OrderIDs:     system.OrderIDGenerator{},
		PublicTokens: publicTokens,
		FrontendURL:  cfg.Server.FrontendURL,
		// EPay 订单的同步回跳要按商户签名；原生订单不读这三项，缺失不影响既有链路。
		Merchants:    merchantRepo,
		MerchantKeys: merchantKeyRepo,
		MasterKeys:   masterKeys,
	})
	if err != nil {
		return nil, err
	}
	// EPay 下单用例：三个入口（submit.php/mapi.php/api.php）共用，
	// 金额与二维码选择复用 OrderService 的内部逻辑，不另起一套资金路径。
	epayService, err := usecase.NewEPayService(usecase.EPayServiceDeps{
		Orders:       orderService,
		Merchants:    merchantRepo,
		MerchantKeys: merchantKeyRepo,
		MasterKeys:   masterKeys,
		NotifyURLs: httpclient.NotifyURLPolicy{
			AllowHTTP:    cfg.Outbound.AllowInsecureHTTP,
			AllowedCIDRs: cfg.Outbound.AllowedCIDRs,
		},
	})
	if err != nil {
		return nil, err
	}
	monitorService, err := usecase.NewMonitorService(usecase.MonitorServiceDeps{
		Transactions: transactions,
		Orders:       orders,
		PriceLocks:   priceLocks,
		Settings:     settings,
		Events:       paymentEvents,
		Outbox:       outbox,
		Clock:        clock,
		PublicTokens: publicTokens,
		SignTTL:      cfg.Jobs.MonitorSignTTL,
		MatchSkew:    cfg.Jobs.MonitorMatchSkew,
		Tunables:     tunableStore.Current,
		// EPay 订单到账后要按商户协议生成回调载荷；原生订单不读这三项。
		Merchants:    merchantRepo,
		MerchantKeys: merchantKeyRepo,
		MasterKeys:   masterKeys,
	})
	if err != nil {
		return nil, err
	}

	backgroundJobs := make([]backgroundJob, 0, 2)
	if cfg.Runtime.CanWrite() {
		notificationService, serviceErr := usecase.NewNotificationService(usecase.NotificationServiceDeps{
			Transactions: transactions,
			Orders:       orders,
			Outbox:       outbox,
			Notifier:     httpclient.NewNotifier(nil, cfg.Outbound),
			Clock:        clock,
			MaxAttempts:  cfg.Jobs.NotificationMaxAttempts,
			Tunables:     tunableStore.Current,
			// V2 回调的 timestamp 有时效，必须在投递时重签；原生与 V1 仍用入队时的固化签名。
			MerchantKeys: merchantKeyRepo,
			MasterKeys:   masterKeys,
		})
		if serviceErr != nil {
			return nil, serviceErr
		}
		notificationWorker, workerErr := job.NewNotificationWorker(notificationService, job.NotificationWorkerConfig{
			PollInterval:   cfg.Jobs.NotificationPollInterval,
			AttemptTimeout: cfg.Jobs.NotificationAttemptTimeout,
			LeaseDuration:  cfg.Jobs.NotificationLeaseDuration,
			BatchSize:      cfg.Jobs.NotificationBatchSize,
			Concurrency:    cfg.Jobs.NotificationConcurrency,
			Provider:       tunableStore.Current,
		}, logger)
		if workerErr != nil {
			return nil, workerErr
		}

		lifecycleService, serviceErr := usecase.NewLifecycleService(usecase.LifecycleServiceDeps{
			Transactions: transactions,
			Orders:       orders,
			PriceLocks:   priceLocks,
			Settings:     settings,
			Clock:        clock,
			Events:       paymentEvents,
			Outbox:       outbox,
			Retention:    cfg.Jobs.HistoryRetention,
			Tunables:     tunableStore.Current,
			// 关单与过期清理要按商户窗口判定，原生订单仍回落到全局 settings.close。
			Merchants: merchantRepo,
		})
		if serviceErr != nil {
			return nil, serviceErr
		}
		lifecycleWorker, workerErr := job.NewLifecycleWorker(lifecycleService, job.LifecycleWorkerConfig{
			PollInterval:     cfg.Jobs.LifecyclePollInterval,
			AttemptTimeout:   cfg.Jobs.LifecycleAttemptTimeout,
			HeartbeatTimeout: cfg.Jobs.MonitorHeartbeatTimeout,
			BatchSize:        cfg.Jobs.LifecycleBatchSize,
			Provider:         tunableStore.Current,
		}, logger)
		if workerErr != nil {
			return nil, workerErr
		}
		backgroundJobs = append(backgroundJobs, notificationWorker, lifecycleWorker)
	}

	handlers := handler.New(handler.Dependencies{
		Auth:         authService,
		Settings:     settingsService,
		Orders:       orderService,
		Monitor:      monitorService,
		QRCodes:      qrCodeService,
		QRCodeImages: qrImageService,
		TokenParser:  tokenParser,
		Status:       status,
		Merchants:    merchantService,
		EPay:         epayService,
	})
	engine := transport.NewRouter(transport.RouterDeps{
		Handlers:    handlers,
		TokenParser: tokenParser,
		Origin:      cfg.Server.AllowedOrigin,
		RuntimeMode: middleware.RuntimeMode(cfg.Runtime.Mode),
		RateLimit:   cfg.RateLimit,
		RateRules:   tunableStore.RateRules,
		Logger:      logger,
	})

	return &App{
		db:              db,
		jobs:            backgroundJobs,
		tunables:        tunableStore,
		MerchantRepo:    merchantRepo,
		MerchantKeyRepo: merchantKeyRepo,
		MasterKeys:      masterKeys,
		server: &http.Server{
			Addr:              cfg.Server.Address(),
			Handler:           engine,
			ReadHeaderTimeout: cfg.Server.ReadHeaderTimeout,
			ReadTimeout:       cfg.Server.ReadTimeout,
			WriteTimeout:      cfg.Server.WriteTimeout,
			IdleTimeout:       cfg.Server.IdleTimeout,
		},
	}, nil
}

func (a *App) Start(ctx context.Context) {
	a.start.Do(func() {
		if ctx.Err() != nil {
			return
		}
		jobContext, cancel := context.WithCancel(ctx)
		a.jobsCancel = cancel
		// 运行参数刷新与是否启用后台写任务无关：shadow 模式也要能热加载限流额度。
		if a.tunables != nil {
			a.jobsWG.Add(1)
			go func() {
				defer a.jobsWG.Done()
				a.tunables.Run(jobContext, 10*time.Second)
			}()
		}
		for _, job := range a.jobs {
			a.jobsWG.Add(1)
			go func(j backgroundJob) {
				defer a.jobsWG.Done()
				j.Run(jobContext)
			}(job)
		}
	})
}

func (a *App) Server() *http.Server { return a.server }

func (a *App) Close(ctx context.Context) error {
	a.close.Do(func() {
		if a.jobsCancel != nil {
			a.jobsCancel()
		}
		if a.server != nil {
			if shutdownErr := a.server.Shutdown(ctx); shutdownErr != nil && a.closeErr == nil {
				a.closeErr = shutdownErr
			}
		}
		jobsDone := make(chan struct{})
		go func() {
			a.jobsWG.Wait()
			close(jobsDone)
		}()
		select {
		case <-jobsDone:
		case <-ctx.Done():
			if a.closeErr == nil {
				a.closeErr = ctx.Err()
			}
		}
		if a.db != nil {
			sqlDB, dbErr := a.db.DB()
			if dbErr != nil && a.closeErr == nil {
				a.closeErr = dbErr
			}
			if sqlDB != nil {
				if dbErr = sqlDB.Close(); dbErr != nil && a.closeErr == nil {
					a.closeErr = dbErr
				}
			}
		}
	})
	return a.closeErr
}

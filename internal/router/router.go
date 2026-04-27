package router

import (
	"card-payment-service/internal/gateway"
	"card-payment-service/internal/handler"
	appRedis "card-payment-service/internal/infra/redis"
	"card-payment-service/internal/logger"
	"card-payment-service/internal/middleware"
	"card-payment-service/internal/repository"
	"card-payment-service/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type Config struct {
	rg             *gin.RouterGroup
	db             *gorm.DB
	client         *redis.Client
	secret         string
	container      *Container
	paymentGateway gateway.Gateway
}

type Container struct {
	MerchantRepo repository.MerchantRepository
	APIKeyRepo   repository.APIKeyRepository
	TxRepo       repository.TransactionRepository
	IdemRepo     repository.IdempotencyKeyRepository
	RefundRepo   repository.RefundRepository
}

func NewContainer(db *gorm.DB) *Container {
	return &Container{
		MerchantRepo: repository.NewMerchantRepository(db),
		APIKeyRepo:   repository.NewAPIKeyRepository(db),
		TxRepo:       repository.NewTransactionRepository(db),
		IdemRepo:     repository.NewIdempotencyKeyRepository(db),
		RefundRepo:   repository.NewRefundRepository(db),
	}
}

func RegisterRoutes(r *gin.Engine, db *gorm.DB, client *redis.Client, secret string) {
	v1 := r.Group("/v1")

	container := NewContainer(db)

	cfg := &Config{
		rg:             v1,
		db:             db,
		client:         client,
		secret:         secret,
		container:      container,
		paymentGateway: gateway.NewMockGateway(),
	}

	registerMerchant(cfg)
	registerPayment(cfg)
	registerWebhook(cfg)
}

func registerMerchant(cfg *Config) {
	h := buildMerchantHandler(cfg)

	merchant := cfg.rg.Group("/merchants")
	{
		merchant.POST("/register", h.Register)
		merchant.PATCH("/activate", h.Activate)
	}
}

func registerPayment(cfg *Config) {
	h, authSvc := buildPaymentHandler(cfg)

	payment := cfg.rg.Group("/payments")
	payment.Use(middleware.MerchantAuth(authSvc))

	// routes with idempotency key
	withIdemKey := payment.Group("")
	withIdemKey.Use(middleware.RequireIdempotencyKey())
	{
		withIdemKey.POST("/authorize", h.Authorize)
		withIdemKey.POST("/charge", h.Charge)
		withIdemKey.POST("/:transaction_id/refund", h.Refund)
	}
	// routes without idempotency key
	payment.POST("/:transaction_id/capture", h.Capture)
	payment.POST("/:transaction_id/void", h.Void)
}

func registerWebhook(cfg *Config) {
	h := buildWebhookHandler(cfg)

	cfg.rg.POST("/api/webhooks/payment", h.HandlePayment)
	// need to new api create signature for test webhook
}

// <---------- builders handler ----------->
func buildMerchantHandler(cfg *Config) *handler.MerchantHandler {
	log := logger.With("merchant_service")

	svc := service.NewMerchantService(cfg.container.MerchantRepo, cfg.container.APIKeyRepo, log)

	return handler.NewMerchantHandler(svc, log)
}

func buildPaymentHandler(cfg *Config) (*handler.PaymentHandler, service.AuthService) {
	log := logger.With("payment_service")

	redisLocker := appRedis.NewRedisLocker(cfg.client)

	paymentSrv := service.NewPaymentService(
		cfg.container.TxRepo,
		cfg.container.IdemRepo,
		cfg.container.RefundRepo,
		cfg.paymentGateway,
		redisLocker,
		log,
	)

	authSvc := service.NewAuthService(cfg.container.APIKeyRepo, cfg.container.MerchantRepo)

	handler := handler.NewPaymentHandler(paymentSrv, log)

	return handler, authSvc
}

func buildWebhookHandler(cfg *Config) *handler.WebhookHandler {
	log := logger.With("webhook_service")

	svc := service.NewWebhookService(
		cfg.container.RefundRepo,

		cfg.container.MerchantRepo,
		cfg.container.IdemRepo,
		log,
	)

	return handler.NewWebhookHandler(svc, cfg.secret, log)
}

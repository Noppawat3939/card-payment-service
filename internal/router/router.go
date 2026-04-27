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
	rg     *gin.RouterGroup
	db     *gorm.DB
	client *redis.Client
	secret string
}

func RegisterRoutes(r *gin.Engine, db *gorm.DB, client *redis.Client, secret string) {
	// versioning
	v1 := r.Group("/v1")
	cfg := &Config{rg: v1, db: db, client: client}

	registerMerchant(cfg)
	registerPayment(cfg)
	registerWebhook(r, cfg.db, cfg.secret)
}

func registerMerchant(cfg *Config) {
	merchantRepo := repository.NewMerchantRepository(cfg.db)
	apiKeyRepo := repository.NewAPIKeyRepository(cfg.db)

	logger := logger.With("merchant_service")
	merchantService := service.NewMerchantService(merchantRepo, apiKeyRepo, logger)

	merchantHandler := handler.NewMerchantHandler(merchantService, logger)

	merchant := cfg.rg.Group("/merchants")
	{
		merchant.POST("/register", merchantHandler.Register)
		merchant.PATCH("/activate", merchantHandler.Activate)
	}
}

func registerPayment(cfg *Config) {
	logger := logger.With("payment_service")

	txRepo := repository.NewTransactionRepository(cfg.db)
	idemRepo := repository.NewIdempotencyKeyRepository(cfg.db)
	refundRepo := repository.NewRefundRepository(cfg.db)
	gateway := gateway.NewMockGateway()

	redisLocker := appRedis.NewRedisLocker(cfg.client)
	paymentService := service.NewPaymentService(txRepo, idemRepo, refundRepo, gateway, redisLocker, logger)
	authService := initAuthService(cfg)

	paymentHandler := handler.NewPaymentHandler(paymentService, logger)

	payment := cfg.rg.Group("/payments")
	payment.Use(middleware.MerchantAuth(authService))

	// routes with idempotency key
	withIdemKey := payment.Group("")
	withIdemKey.Use(middleware.RequireIdempotencyKey())
	{
		withIdemKey.POST("/authorize", paymentHandler.Authorize)
		withIdemKey.POST("/charge", paymentHandler.Charge)
		withIdemKey.POST("/:transaction_id/refund", paymentHandler.Refund)
	}
	// routes without idempotency key
	payment.POST("/:transaction_id/capture", paymentHandler.Capture)
	payment.POST("/:transaction_id/void", paymentHandler.Void)
}

func initAuthService(cfg *Config) service.AuthService {
	apiRepo := repository.NewAPIKeyRepository(cfg.db)
	merchantRepo := repository.NewMerchantRepository(cfg.db)
	service := service.NewAuthService(apiRepo, merchantRepo)

	return service
}

func registerWebhook(r *gin.Engine, db *gorm.DB, secret string) {
	refundRepo := repository.NewRefundRepository(db)
	merchantRepo := repository.NewMerchantRepository(db)
	idemKeyRepo := repository.NewIdempotencyKeyRepository(db)

	logger := logger.With("webhook_service")
	webhookSvc := service.NewWebhookService(refundRepo, merchantRepo, idemKeyRepo, logger)

	webhookHandler := handler.NewWebhookHandler(webhookSvc, secret, logger)

	r.POST("/api/webhooks/payment", webhookHandler.HandlePayment)

	// need to new api create signature for test webhook
}

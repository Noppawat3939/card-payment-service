package service

import (
	"bytes"
	"card-payment-service/internal/domain"
	"card-payment-service/internal/repository"
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
)

const (
	webhookMaxRetries  = 3
	webhookBaseDelay   = 1 * time.Second
	webhookMaxDelay    = 10 * time.Second
	webhookCallTimeout = 10 * time.Second
	webhookIdemTTL     = 24 * time.Hour
)

type WebhookService struct {
	refundRepo   repository.RefundRepository
	merchantRepo repository.MerchantRepository
	idemRepo     repository.IdempotencyKeyRepository
	httpClient   *http.Client
	log          zerolog.Logger
}

func NewWebhookService(
	refundRepo repository.RefundRepository,
	merchantRepo repository.MerchantRepository,
	idemRepo repository.IdempotencyKeyRepository,
	log zerolog.Logger,
) *WebhookService {
	return &WebhookService{
		refundRepo:   refundRepo,
		merchantRepo: merchantRepo,
		idemRepo:     idemRepo,
		httpClient:   &http.Client{Timeout: webhookCallTimeout},
		log:          log,
	}
}

type WebhookPayload struct {
	Event      string `json:"event"`
	RefundRef  string `json:"refund_ref"`
	GatewayRef string `json:"gateway_ref"`
	Status     string `json:"status"`
}

func (s *WebhookService) HandleRefundCompleted(ctx context.Context, payload WebhookPayload) error {
	// initialize log HandleRefundCompleted service
	log := s.log.With().
		Str("func", "HandleRefundCompleted").
		Str("event", payload.Event).
		Str("refund_ref", payload.RefundRef).
		Logger()

	// check idempotency key
	idemKey := s.webhookIdemKey(payload.RefundRef)
	if s.isWebhookProcessed(ctx, idemKey, log) {
		return nil
	}

	// find refund by refund_ref
	refund, err := s.refundRepo.FindByRefundRef(ctx, payload.RefundRef)
	if err != nil {
		log.Error().Err(err).Msg("refund not found — ignoring webhook")
		return nil
	}

	// re-assign log
	log = log.With().
		Str("refund_id", refund.ID.String()).
		Str("current_status", string(refund.Status)).
		Logger()

	// check final state and save idempotency
	if s.isFinalState(refund.Status) {
		s.saveIdempotency(ctx, idemKey, log)
		return nil
	}

	// valid transaction: processing -> completed
	updatePayload := domain.Refund{Status: domain.RefundCompleted}
	_, err = s.refundRepo.UpdateByQueryAndReturn(ctx, map[string]interface{}{"refund_ref": refund.RefundRef, "status": domain.RefundProcessing}, updatePayload)
	if err != nil {
		log.Error().Err(err).Msg("failed to update refund status")
		return err
	}

	log.Info().Msg("refund status updated to completed")

	// save idempotency
	s.saveIdempotency(ctx, idemKey, log)

	// notify to merchant
	go s.notifyMerchant(refund, payload, log)

	return nil
}

func (s *WebhookService) isWebhookProcessed(ctx context.Context, idemKey string, log zerolog.Logger) bool {
	key := uuid.NewSHA1(uuid.NameSpaceURL, []byte(idemKey))
	idem, err := s.idemRepo.FindByKeyAndMerchantID(ctx, key, uuid.Nil)
	if err != nil || idem == nil {
		return false
	}

	log.Warn().Str("idem_key", idemKey).Msg("duplicate webhook — already processed")
	return true
}

func (s *WebhookService) webhookIdemKey(refundRef string) string {
	return fmt.Sprintf("webhook:refund.completed:%s", refundRef)
}

func (s *WebhookService) isFinalState(status domain.RefundStatus) bool {
	return status == domain.RefundCompleted || status == domain.RefundFailed
}

func (s *WebhookService) saveIdempotency(ctx context.Context, idemKey string, log zerolog.Logger) {
	key := uuid.NewSHA1(uuid.NameSpaceURL, []byte(idemKey))
	err := s.idemRepo.Create(ctx, &domain.IdempotencyKey{
		Key:        key,
		MerchantID: uuid.Nil,
		Response:   []byte(`{"processed":true}`),
		ExpiresAt:  time.Now().Add(webhookIdemTTL),
	})

	if err != nil {
		log.Warn().Err(err).Msg("failed to save webhook idempotency — duplicate may reprocess")
	}
}

func (s *WebhookService) notifyMerchant(refund *domain.Refund, payload WebhookPayload, log zerolog.Logger) {
	// create new context with timeout (prev context is destroyed)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// query webhook_url from merchant
	merchant, err := s.merchantRepo.FindByID(ctx, refund.MerchantID)
	if err != nil {
		log.Warn().Err(err).Msg("merchant webhook url not found - skipping")
		return
	}

	// build payload and send to merchnat
	body, err := json.Marshal(map[string]any{
		"event":     payload.Event,
		"refund_id": refund.ID.String(),
		"status":    domain.RefundCompleted,
		"amount":    refund.Amount,
	})
	if err != nil {
		log.Error().Err(err).Msg("failed to marshal merchant webhook payload")
		return
	}

	s.dispatchWithRetry(ctx, *merchant.WebhookURL, body, log)
}

func (s *WebhookService) dispatchWithRetry(ctx context.Context, url string, body []byte, log zerolog.Logger) {
	var lastErr error

	for attempt := 1; attempt <= webhookMaxRetries; attempt++ {
		lastErr = s.post(ctx, url, body)
		if lastErr == nil {
			log.Info().Str("url", url).Int("attempt", attempt).Msg("merchant webhook delivered")
			return
		}

		if attempt == webhookMaxRetries {
			break
		}

		delay := s.nextDelay(attempt)
		log.Warn().Err(lastErr).Int("attempt", attempt).Dur("retry_after", delay).Msg("merchant webhook failed — retrying")

		select {
		case <-ctx.Done():
			log.Warn().Msg("merchant webhook notify cancelled")
			return
		case <-time.After(delay):
		}
	}

	log.Error().
		Err(lastErr).
		Str("url", url).
		Int("max_attempts", webhookMaxRetries).
		Msg("merchant webhook failed after max retries")
}

func (s *WebhookService) post(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("non-2xx response: %d", resp.StatusCode)
	}

	return nil
}

func (s *WebhookService) nextDelay(attempt int) time.Duration {
	exp := webhookBaseDelay * (1 << (attempt - 1))
	jitter := time.Duration(rand.Int63n(int64(webhookBaseDelay)))
	delay := exp + jitter
	if delay > webhookMaxDelay {
		delay = webhookMaxDelay
	}
	return delay
}

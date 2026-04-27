package handler

import (
	"card-payment-service/internal/response"
	"card-payment-service/internal/service"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

type WebhookHandler struct {
	webhookService *service.WebhookService
	webhookSecret  string
	log            zerolog.Logger
}

func NewWebhookHandler(webhookService *service.WebhookService, webhookSecret string, log zerolog.Logger) *WebhookHandler {
	return &WebhookHandler{webhookService, webhookSecret, log}
}

func (h *WebhookHandler) HandlePayment(c *gin.Context) {
	// verify HMAC signature
	signature := c.GetHeader("X-Signature")
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		h.logErr(c, err)
		response.Error(c, http.StatusBadRequest, "failed to read body")
		return
	}

	if !h.verifyHMAC(body, signature) {
		msg := "invalid signature"
		log.Warn().Msg(msg)
		response.Unauthorized(c, msg)
		return
	}

	// parse payload
	var payload service.WebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		h.logErr(c, err)
		response.BadRequest(c)
		return
	}

	// route by event type
	switch payload.Event {
	case "refund.completed":
		if err := h.webhookService.HandleRefundCompleted(c.Request.Context(), payload); err != nil {
			response.OK(c, payload)
			return
		}
	default:
		log.Warn().Str("event", payload.Event).Msg("unhandled webhook event")
	}

	response.OK(c, map[string]bool{"reserved": true})
}

func (h *WebhookHandler) logErr(c *gin.Context, err error) {
	h.log.Err(err).Str("path", c.FullPath()).Msg(err.Error())
}

func (h *WebhookHandler) verifyHMAC(body []byte, signature string) bool {
	mac := hmac.New(sha256.New, []byte(h.webhookSecret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}

package handler

import (
	"card-payment-service/internal/handler/dto"
	"card-payment-service/internal/handler/mapper"
	"card-payment-service/internal/httpx"
	"card-payment-service/internal/response"
	"card-payment-service/internal/service"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
)

type PaymentHandler struct {
	paymentService *service.PaymentService
	log            zerolog.Logger
}

func NewPaymentHandler(
	paymentService *service.PaymentService,
	log zerolog.Logger,
) *PaymentHandler {
	return &PaymentHandler{
		paymentService,
		log,
	}
}

func (h *PaymentHandler) Authorize(c *gin.Context) {
	var req dto.AuthorizePaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logErr(c, err)
		response.BadRequest(c)
		return
	}

	input := mapper.ToChargeInput(c, req)

	authorizedResp, err := h.paymentService.Authorize(c, input)
	if err != nil {
		h.logErr(c, err)
		response.FromError(c, err)
		return
	}

	data := dto.AuthorizePaymentResponse{
		TransactionID: authorizedResp.TransactionID,
		Status:        authorizedResp.Status,
	}
	response.Created(c, data)
}

func (h *PaymentHandler) Capture(c *gin.Context) {
	meta, err := httpx.GetPaymentMeta(c, httpx.PaymentRequireMetaData{
		MerchantID:    true,
		TransactionID: true,
	})

	if err != nil {
		h.logErr(c, err)
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	capturedResp, err := h.paymentService.Capture(c, service.CaptureInput{
		TransactionID: meta.TransactionID,
		MerchantID:    meta.MerchantID,
	})
	if err != nil {
		h.logErr(c, err)
		response.FromError(c, err)
		return
	}

	data := dto.CapturePaymentResponse{
		TransactionID: capturedResp.TransactionID,
		Status:        capturedResp.Status,
	}
	response.OK(c, data)
}

func (h *PaymentHandler) Charge(c *gin.Context) {
	var req dto.AuthorizePaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.logErr(c, err)
		response.BadRequest(c)
		return
	}

	input := mapper.ToChargeInput(c, req)

	chargedResp, err := h.paymentService.Charge(c, input)
	if err != nil {
		h.logErr(c, err)
		response.FromError(c, err)
		return
	}

	response.OK(c, &dto.CapturePaymentResponse{
		TransactionID: chargedResp.TransactionID,
		Status:        chargedResp.Status,
	})
}

func (h *PaymentHandler) Void(c *gin.Context) {
	meta, err := httpx.GetPaymentMeta(c, httpx.PaymentRequireMetaData{
		TransactionID: true, MerchantID: true,
	})

	if err != nil {
		h.logErr(c, err)
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	voidedResp, err := h.paymentService.Void(c, service.VoidInput{
		TransactionID: meta.TransactionID,
		MerchantID:    meta.MerchantID,
	})
	if err != nil {
		h.logErr(c, err)
		response.FromError(c, err)
		return
	}

	data := dto.VoidPaymentResponse{
		TransactionID: voidedResp.TransactionID,
		Status:        voidedResp.Status,
	}
	response.OK(c, data)
}

func (h *PaymentHandler) Refund(c *gin.Context) {
	meta, err := httpx.GetPaymentMeta(c, httpx.PaymentRequireMetaData{
		TransactionID:  true,
		MerchantID:     true,
		IdempotencyKey: true,
	})
	fmt.Println("❌", meta)

	if err != nil {
		h.logErr(c, err)
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	refundedResp, err := h.paymentService.Refund(c, service.RefundInput{
		TransactionID:  meta.TransactionID,
		MerchantID:     meta.MerchantID,
		IdempotencyKey: meta.IdempotencyKey,
	})
	if err != nil {
		h.logErr(c, err)
		response.FromError(c, err)
		return
	}

	data := dto.RefundResponse{
		RefundID: refundedResp.RefundID,
		Status:   refundedResp.Status,
	}
	response.OK(c, data)
}

func (h *PaymentHandler) logErr(c *gin.Context, err error) {
	h.log.Err(err).Str("path", c.FullPath()).Msg(err.Error())
}

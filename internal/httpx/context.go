package httpx

import (
	"card-payment-service/internal/domain"
	"card-payment-service/internal/middleware"
	"errors"
	"log"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type PaymentRequestMeta struct {
	TransactionID  uuid.UUID
	MerchantID     uuid.UUID
	IdempotencyKey uuid.UUID
}

type PaymentRequireMetaData struct {
	TransactionID  bool
	MerchantID     bool
	IdempotencyKey bool
}

// check metadata when require is true
func GetPaymentMeta(c *gin.Context, require PaymentRequireMetaData) (*PaymentRequestMeta, error) {
	var meta PaymentRequestMeta

	// required transaction_id
	if require.TransactionID {
		txID, err := getTransactionID(c)
		if err != nil {
			log.Printf("failed to get transaction id:%v", err)
			return nil, err
		}
		meta.TransactionID = txID
	}

	// required merchant_id
	if require.MerchantID {
		merchantID, err := getMerchantID(c)
		if err != nil {
			log.Printf("failed to get merchant id:%v", err)
			return nil, err
		}
		meta.MerchantID = merchantID
	}

	// required idempotency key
	if require.IdempotencyKey {
		idemKey, err := getIdempotencyKey(c)
		if err != nil {
			log.Printf("failed to get idempotency key:%v", err)
			return nil, err
		}
		meta.IdempotencyKey = idemKey
	}
	return &meta, nil
}

func getTransactionID(c *gin.Context) (uuid.UUID, error) {
	txStr := c.Param("transaction_id")

	if txStr == "" {
		return uuid.Nil, domain.ErrMissingTransactionID
	}

	txID, err := uuid.Parse(txStr)

	if err != nil {
		return uuid.Nil, err
	}

	return txID, nil
}

func getMerchantID(c *gin.Context) (uuid.UUID, error) {
	val, ok := c.Get(middleware.MerchantIDKey)
	if !ok {
		return uuid.Nil, domain.ErrMissingMerchantID
	}

	merchantID, ok := val.(uuid.UUID)
	if !ok {
		return uuid.Nil, errors.New("merchant_id invalid type")
	}

	return merchantID, nil
}

func getIdempotencyKey(c *gin.Context) (uuid.UUID, error) {
	idemKeyStr, ok := c.Get(middleware.IdempotencyKeyContextKey)
	if !ok {
		return uuid.Nil, errors.New("missing idempotency key")
	}

	idemKey, err := uuid.Parse(idemKeyStr.(string))

	if err != nil {
		return uuid.Nil, errors.New("idempotency key invalid type")
	}

	return idemKey, nil
}

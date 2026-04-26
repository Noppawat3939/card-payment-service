package repository

import (
	"card-payment-service/internal/domain"
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RefundRepository interface {
	Create(ctx context.Context, data *domain.Refund) error
	FindByRefundRef(ctx context.Context, refundRef string) (*domain.Refund, error)
	UpdateByQueryAndReturn(ctx context.Context, query map[string]interface{}, values domain.Refund) (*domain.Refund, error)
}

type refundRepository struct {
	db *gorm.DB
}

func NewRefundRepository(db *gorm.DB) RefundRepository {
	return &refundRepository{db}
}

func (r *refundRepository) Create(ctx context.Context, data *domain.Refund) error {
	return r.db.WithContext(ctx).Create(data).Error
}

func (r *refundRepository) FindByRefundRef(ctx context.Context, refundRef string) (*domain.Refund, error) {
	var data domain.Refund

	if err := r.db.WithContext(ctx).Where("refund_ref = ?", refundRef).First(&data).Error; err != nil {
		return nil, err
	}

	return &data, nil
}

func (r *refundRepository) UpdateByQueryAndReturn(ctx context.Context, query map[string]interface{}, values domain.Refund) (*domain.Refund, error) {
	var data domain.Refund
	if err := r.db.WithContext(ctx).
		Model(&data).
		Clauses(clause.Returning{}).
		Where(query).
		Updates(values).
		Error; err != nil {
		return nil, err
	}

	return &data, nil
}

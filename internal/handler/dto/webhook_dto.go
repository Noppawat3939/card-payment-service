package dto

type WebhookRequest struct {
	Event      string `json:"event"       binding:"required"`
	RefundRef  string `json:"refund_ref"`
	GatewayRef string `json:"gateway_ref" binding:"required"`
	Status     string `json:"status"      binding:"required"`
}

type WebhookResponse struct {
	Received bool `json:"received"`
}

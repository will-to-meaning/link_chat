package protocol

const (
	OpVIPGet     = "vip.get"
	OpVIPRedeem  = "vip.redeem"
	EvVIPUpdated = "vip.updated"
)

type VIPStatus struct {
	Active     bool  `json:"active"`
	ExpiresAt  int64 `json:"expires_at"`
	ServerTime int64 `json:"server_time"`
}

type VIPRedeemReq struct {
	Code string `json:"code"`
}

type VIPRedeemRes struct {
	RewardType       string    `json:"reward_type"`
	Seconds          int64     `json:"seconds"`
	GrantedExpiresAt int64     `json:"granted_expires_at"`
	AlreadyRedeemed  bool      `json:"already_redeemed,omitempty"`
	VIP              VIPStatus `json:"vip"`
}

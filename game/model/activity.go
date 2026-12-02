package model

type RoleActivity struct {
	ActivityID    string `json:"activity_id"`
	RoundStart    int64  `json:"round_start,omitempty"`
	Progress      int64  `json:"progress"`
	Claimed       bool   `json:"claimed"`
	LastLoginDate string `json:"last_login_date,omitempty"`
}

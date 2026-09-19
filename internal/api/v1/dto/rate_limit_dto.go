package dto

type RateLimitConfig struct {
	Enabled      bool   `json:"enabled"`
	Duration     int    `json:"duration"`
	Count        int    `json:"count"`
	Action       string `json:"action"`
	ChallengeSec int    `json:"challenge_sec"`
}

type FloodExclude struct {
	Extensions []string `json:"extensions"`
	Paths      []string `json:"paths"`
}

type RateLimitResponse struct {
	Basic     RateLimitConfig `json:"basic"`
	Attack    RateLimitConfig `json:"attack"`
	Error     RateLimitConfig `json:"error"`
	StreamTCP RateLimitConfig `json:"stream_tcp"`
	StreamUDP RateLimitConfig `json:"stream_udp"`
	Exclude   FloodExclude    `json:"exclude"`
}

type RateLimitUpdateRequest struct {
	Basic     *RateLimitConfig `json:"basic,omitempty"`
	Attack    *RateLimitConfig `json:"attack,omitempty"`
	Error     *RateLimitConfig `json:"error,omitempty"`
	StreamTCP *RateLimitConfig `json:"stream_tcp,omitempty"`
	StreamUDP *RateLimitConfig `json:"stream_udp,omitempty"`
	Exclude   *FloodExclude    `json:"exclude,omitempty"`
}

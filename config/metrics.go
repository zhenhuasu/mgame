package config

// Metrics 各服务共用的 Prometheus 指标暴露配置。
type Metrics struct {
	// 是否启动指标 HTTP 端点
	Enabled bool `yaml:"enabled"`
	// 指标监听地址，如 0.0.0.0:9101；enabled=true 时必填
	Listen string `yaml:"listen"`
	// 指标路径，默认 /metrics
	Path string `yaml:"path"`
}

// ApplyDefaults 填充默认值。
func (m *Metrics) ApplyDefaults() {
	if m.Path == "" {
		m.Path = "/metrics"
	}
}

// Validate 校验指标配置。
func (m *Metrics) Validate() error {
	m.ApplyDefaults()
	if m.Enabled && m.Listen == "" {
		return errf("metrics.listen required when metrics.enabled=true")
	}
	return nil
}

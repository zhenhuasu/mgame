// Package webui 托管 Web-GM 前端静态资源。
package webui

import "embed"

//go:embed all:dist
var distFS embed.FS

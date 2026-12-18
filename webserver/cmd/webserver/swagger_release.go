//go:build !debug

// release 构建（默认）：不挂载 Swagger 文档。
// 评审 P2-6 的挂载选择——契约面仅限 debug 构建（-tags debug），生产不暴露。
package main

import "github.com/gin-gonic/gin"

// mountSwagger 在 release 构建下为空实现（不注册任何路由）。
func mountSwagger(*gin.Engine) {}

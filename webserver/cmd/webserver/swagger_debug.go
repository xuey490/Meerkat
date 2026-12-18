//go:build debug

// DEBUG 构建专用：挂载 Swagger 交互文档（评审 P2-6）。
//
// 挂载选择：仅 debug 构建（go build -tags debug）暴露文档 UI；release 构建走
// swagger_release.go 的空实现，不注册路由、不打包 docs 资源，避免在生产
// 暴露 API 契约面。swagger.json 由 swag 从代码注解生成到 docs/ 目录。
package main

import (
	"github.com/gin-gonic/gin"
	httpSwagger "github.com/swaggo/http-swagger"

	_ "github.com/company/monitor-webserver/docs" // swag 生成的文档（swag.Register）
)

// mountSwagger 在 /api/v1/docs 下挂载 Swagger UI（index.html）与 doc.json。
func mountSwagger(engine *gin.Engine) {
	engine.GET("/api/v1/docs/*any", gin.WrapH(httpSwagger.Handler(
		// 显式指向挂载路径下的 doc.json，避免挂载点变化时 UI 拿不到契约。
		httpSwagger.URL("/api/v1/docs/doc.json"),
	)))
}

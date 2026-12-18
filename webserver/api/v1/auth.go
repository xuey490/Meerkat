package v1

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/company/monitor-webserver/api/middleware"
	"github.com/company/monitor-webserver/internal/captcha"
	"github.com/company/monitor-webserver/internal/dto"
	"github.com/company/monitor-webserver/internal/service"
)

// 认证相关的响应码（与迁移前保持一致）。
const (
	// captchaCode 验证码校验失败。
	captchaCode = "A0211"
	// credentialsCode 用户名或密码错误。
	credentialsCode = "A0210"
	// refreshCode 刷新令牌无效。
	refreshCode = "A0231"
)

// CaptchaConfig 是验证码相关配置。
type CaptchaConfig struct {
	// Enabled 是否启用验证码。
	Enabled bool
	// Width 图片宽度。
	Width int
	// Height 图片高度。
	Height int
}

// AuthAPI 是认证模块的 HTTP 控制器。
type AuthAPI struct {
	// auth 认证应用服务。
	auth *service.AuthService
	// captcha 验证码仓储（进程内或 Redis 实现），可为 nil（未启用）。
	captcha captcha.Store
	// captchaCfg 验证码配置。
	captchaCfg CaptchaConfig
}

// NewAuthAPI 创建认证控制器。
//
// 参数 Parameters:
//   - auth (*service.AuthService): 认证应用服务。
//   - captchaStore (captcha.Store): 验证码仓储（接口，进程内或 Redis 实现），可为 nil。
//   - captchaCfg (CaptchaConfig): 验证码配置。
//
// 返回 Returns:
//   - api (*AuthAPI): 认证控制器。
func NewAuthAPI(auth *service.AuthService, captchaStore captcha.Store, captchaCfg CaptchaConfig) *AuthAPI {
	return &AuthAPI{auth: auth, captcha: captchaStore, captchaCfg: captchaCfg}
}

// RegisterPublic 注册无需登录的认证路由（验证码、登录、刷新令牌）。
//
// 参数 Parameters:
//   - group (*gin.RouterGroup): /api/v1 路由组。
func (h *AuthAPI) RegisterPublic(group *gin.RouterGroup) {
	auth := group.Group("/auth")
	auth.GET("/captcha", h.Captcha)
	auth.POST("/login", h.Login)
	auth.POST("/refresh-token", h.Refresh)
}

// RegisterAuthed 注册需要登录的认证路由（退出、当前用户）。
//
// 参数 Parameters:
//   - group (*gin.RouterGroup): 已挂载登录鉴权中间件的路由组。
func (h *AuthAPI) RegisterAuthed(group *gin.RouterGroup) {
	group.DELETE("/auth/logout", h.Logout)
	group.GET("/users/me", h.Me)
}

// Captcha 处理 GET /api/v1/auth/captcha：生成验证码并返回 ID 与图片 Data URI。
//
// 响应带 no-store，避免浏览器缓存导致验证码与 ID 不匹配；
// 配置 captcha.enabled=false 时返回空 ID 与空图片，登录将跳过验证码校验。
//
//	@Summary	获取登录验证码
//	@Description	生成图形验证码，返回 ID 与图片 Data URI；captcha.enabled=false 时返回空值（登录跳过校验）。
//	@Tags	认证
//	@Produce	json
//	@Success	200	{object}	dto.CaptchaResponse	"验证码（统一响应壳 {code,msg,data}）"
//	@Failure	500	{object}	nil	"生成验证码失败（B0001）"
//	@Router	/auth/captcha [get]
func (h *AuthAPI) Captcha(c *gin.Context) {
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate")
	c.Header("Pragma", "no-cache")
	if !h.captchaCfg.Enabled || h.captcha == nil {
		OK(c, dto.CaptchaResponse{})
		return
	}
	// 随机源或后端异常时验证码生成失败：直接 500，绝不返回可预测的验证码（评审 P1-7）。
	id, text, err := h.captcha.Generate()
	if err != nil {
		write(c, http.StatusInternalServerError, "B0001", "生成验证码失败", nil)
		return
	}
	uri, err := captcha.Render(text, h.captchaCfg.Width, h.captchaCfg.Height)
	if err != nil {
		write(c, http.StatusInternalServerError, "B0001", "生成验证码失败", nil)
		return
	}
	OK(c, dto.CaptchaResponse{CaptchaID: id, CaptchaBase64: uri})
}

// Login 处理 POST /api/v1/auth/login：验证码校验 → 密码校验 → 签发令牌 → 记录登录日志。
//
//	@Summary	账号密码登录
//	@Description	校验验证码与账号密码，签发访问/刷新令牌并记录登录日志。连续失败触发账号与来源 IP 锁定。
//	@Tags	认证
//	@Accept	json
//	@Produce	json
//	@Param	request	body	dto.LoginRequest	true	"登录请求（用户名、密码、验证码 ID 与内容）"
//	@Success	200	{object}	dto.LoginResponse	"访问令牌与刷新令牌（统一响应壳 {code,msg,data}）"
//	@Failure	400	{object}	nil	"用户名和密码不能为空 / 验证码不正确（A0211）"
//	@Failure	401	{object}	nil	"用户名或密码错误（A0210）"
//	@Failure	423	{object}	nil	"账户或来源 IP 已被临时锁定（A0210，data 含剩余尝试次数与解锁时间）"
//	@Router	/auth/login [post]
func (h *AuthAPI) Login(c *gin.Context) {
	var req dto.LoginRequest
	if c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.Username) == "" || req.Password == "" {
		BadRequest(c, "用户名和密码不能为空")
		return
	}
	// 验证码先于密码校验：一次性校验失败即拒绝，避免密码被低成本暴破。
	if !h.verifyCaptcha(c, req.CaptchaID, req.CaptchaCode) {
		return
	}
	result, err := h.auth.Login(c.Request.Context(), req,
		service.RequestMeta{IP: ClientIP(c), UserAgent: c.Request.UserAgent(),
			ProtectionExempt: middleware.ProtectionExempt(c)})
	if err != nil {
		var loginErr *service.LoginError
		if errors.As(err, &loginErr) {
			if loginErr.Info.Locked {
				write(c, http.StatusLocked, credentialsCode, lockedMessage(loginErr.Info), loginFailureData(loginErr.Info))
			} else {
				write(c, http.StatusUnauthorized, credentialsCode, "用户名或密码错误", loginFailureData(loginErr.Info))
			}
			return
		}
		if errors.Is(err, service.ErrBadCredentials) {
			write(c, http.StatusUnauthorized, credentialsCode, "用户名或密码错误", nil)
			return
		}
		if errors.Is(err, service.ErrAccountLocked) {
			write(c, http.StatusLocked, credentialsCode, "账户已锁定，请稍后再试", nil)
			return
		}
		Fail(c, err, "登录失败")
		return
	}
	OK(c, result)
}

// lockedMessage 生成锁定提示语：带上剩余解锁时间，前端可直接展示倒计时。
//
// 参数 Parameters:
//   - info (service.LoginFailureInfo): 锁定信息。
//
// 返回 Returns:
//   - message (string): 提示语。
func lockedMessage(info service.LoginFailureInfo) string {
	minutes := info.LockoutMinutes
	if info.RetryAfterSeconds > 0 {
		// 向上取整：剩余 90 秒提示「2 分钟」而不是「1 分钟」。
		minutes = (info.RetryAfterSeconds + 59) / 60
	}
	if minutes > 0 {
		return fmt.Sprintf("登录失败次数过多，账号或来源 IP 已被临时锁定，请 %d 分钟后重试", minutes)
	}
	return "账户已锁定，请稍后再试"
}

func loginFailureData(info service.LoginFailureInfo) gin.H {
	if info.FailedAttempts == 0 && !info.Locked {
		return nil
	}
	data := gin.H{
		"failedAttempts":    info.FailedAttempts,
		"remainingAttempts": info.RemainingAttempts,
		"locked":            info.Locked,
		"lockoutMinutes":    info.LockoutMinutes,
	}
	if info.Locked {
		data["retryAfterSeconds"] = info.RetryAfterSeconds
	}
	return data
}

// Refresh 处理 POST /api/v1/auth/refresh-token：用刷新令牌换取新的访问令牌。
//
// 兼容前端两种调用方式：JSON body 与 query 参数（前端使用 query）。
//
//	@Summary	刷新访问令牌
//	@Description	用刷新令牌换取新的访问/刷新令牌；支持 JSON body 与 query 两种传参。
//	@Tags	认证
//	@Accept	json
//	@Produce	json
//	@Param	request	body	dto.RefreshRequest	false	"刷新令牌（JSON body；也可用 query 参数 refreshToken）"
//	@Param	refreshToken	query	string	false	"刷新令牌（query 传参，前端默认方式）"
//	@Success	200	{object}	dto.LoginResponse	"新的访问令牌与刷新令牌（统一响应壳 {code,msg,data}）"
//	@Failure	401	{object}	nil	"刷新令牌无效 / 用户无效（A0231）"
//	@Router	/auth/refresh-token [post]
func (h *AuthAPI) Refresh(c *gin.Context) {
	var req dto.RefreshRequest
	_ = c.ShouldBindJSON(&req)
	token := strings.TrimSpace(req.RefreshToken)
	if token == "" {
		token = strings.TrimSpace(c.Query("refreshToken"))
	}
	result, err := h.auth.Refresh(token)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidRefreshToken):
			write(c, http.StatusUnauthorized, refreshCode, "刷新令牌无效", nil)
		case errors.Is(err, service.ErrInvalidUser):
			write(c, http.StatusUnauthorized, refreshCode, "用户无效", nil)
		default:
			Fail(c, err, "刷新令牌失败")
		}
		return
	}
	OK(c, result)
}

// Logout 处理 DELETE /api/v1/auth/logout：吊销当前用户全部刷新令牌。
//
// 同时登记当前会话失效标记，使本次 access token 立即失效（TTL 取访问令牌有效期）。
//
//	@Summary	退出登录
//	@Description	吊销当前用户全部刷新令牌，并使当前会话的访问令牌立即失效。
//	@Tags	认证
//	@Produce	json
//	@Security	BearerAuth
//	@Success	200	{object}	nil	"操作成功（统一响应壳 {code,msg,data}）"
//	@Failure	500	{object}	nil	"退出失败"
//	@Router	/auth/logout [delete]
func (h *AuthAPI) Logout(c *gin.Context) {
	meta := service.RequestMeta{IP: ClientIP(c), UserAgent: c.Request.UserAgent()}
	if err := h.auth.Logout(c.Request.Context(), CurrentUser(c), CurrentSessionID(c), meta); err != nil {
		Fail(c, err, "退出失败")
		return
	}
	OK(c, nil)
}

// Me 处理 GET /api/v1/users/me：返回当前用户信息、角色与权限集合。
//
//	@Summary	当前用户信息
//	@Description	返回当前登录用户的资料、角色编码与权限标识集合（前端路由与按钮权限的数据源）。
//	@Tags	认证
//	@Produce	json
//	@Security	BearerAuth
//	@Success	200	{object}	dto.UserInfo	"用户信息、角色与权限集合（统一响应壳 {code,msg,data}）"
//	@Failure	401	{object}	nil	"登录已过期（A0230）"
//	@Router	/users/me [get]
func (h *AuthAPI) Me(c *gin.Context) {
	info, err := h.auth.Me(CurrentUser(c))
	if err != nil {
		Fail(c, err, "查询用户信息失败")
		return
	}
	OK(c, info)
}

// verifyCaptcha 校验登录请求中的验证码，并在失败时直接写出响应。
//
// 返回 Returns:
//   - ok (bool): true 表示校验通过或功能未启用；false 表示已写出错误响应。
func (h *AuthAPI) verifyCaptcha(c *gin.Context, id, code string) bool {
	if !h.captchaCfg.Enabled || h.captcha == nil {
		return true
	}
	if err := h.captcha.Verify(id, code); err != nil {
		// 后端（Redis）暂不可用属于服务侧问题，返回 503 而不是「验证码不正确」。
		status := http.StatusBadRequest
		if errors.Is(err, captcha.ErrUnavailable) {
			status = http.StatusServiceUnavailable
		}
		write(c, status, captchaCode, err.Error(), nil)
		return false
	}
	return true
}

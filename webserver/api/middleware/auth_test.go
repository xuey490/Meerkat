package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/logic"
	"github.com/company/monitor-webserver/internal/model"
	"github.com/company/monitor-webserver/internal/permission"
	"github.com/company/monitor-webserver/internal/service"
	"github.com/company/monitor-webserver/internal/session"
	"github.com/company/monitor-webserver/internal/util"
)

// testJWTSecret 与 authTestService 中的令牌配置保持一致。
const testJWTSecret = "unit-test-secret"

// authTestDB 创建一个 sqlmock 支撑的 gorm.DB：不依赖真实 PostgreSQL，
// 查询语义由各用例自行打桩（评审 P2-1：鉴权中间件需要走真实令牌解析路径）。
func authTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	gormDB, err := gorm.Open(postgres.New(postgres.Config{
		Conn: sqlDB,
	}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm over sqlmock: %v", err)
	}
	return gormDB, mock
}

// authTestService 构造走真实令牌解析/会话失效路径的 AuthService。
func authTestService(t *testing.T) (*service.AuthService, *session.Guard, sqlmock.Sqlmock) {
	t.Helper()
	gormDB, mock := authTestDB(t)
	guard := session.NewGuard(nil)
	auth := service.NewAuthService(
		logic.NewAuthLogic(gormDB),
		permission.New(gormDB),
		service.TokenConfig{Secret: testJWTSecret, AccessSeconds: 900, RefreshDays: 7},
		nil, guard, nil)
	return auth, guard, mock
}

// signTestToken 用测试密钥签发一个 HS256 访问令牌（载荷与登录签发保持同构）。
func signTestToken(sub, sid string, exp time.Time, secret string) string {
	claims := jwt.MapClaims{"sub": sub, "exp": exp.Unix()}
	if sid != "" {
		claims["sid"] = sid
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		panic(err)
	}
	return token
}

// authTestEngine 构造挂了 RequireAuth 的引擎，末端回写上下文中的用户名与会话号。
func authTestEngine(auth *service.AuthService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/api/v1/ping", RequireAuth(auth), func(c *gin.Context) {
		user := c.MustGet(util.ContextUserKey).(*model.SysUser)
		c.JSON(http.StatusOK, gin.H{"username": user.Username, "sid": c.GetString(util.ContextSessionKey)})
	})
	return engine
}

// authTestGet 发起带可选 Authorization 头的请求。
func authTestGet(engine *gin.Engine, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	return recorder
}

// mockUserByID 打桩 UserByID 的查询：返回指定用户行。
func mockUserByID(mock sqlmock.Sqlmock, userID int64, username string, isSuper int) {
	rows := sqlmock.NewRows([]string{"id", "username", "status", "is_super"}).
		AddRow(userID, username, 1, isSuper)
	mock.ExpectQuery(`SELECT \* FROM "sa_system_user"`).WillReturnRows(rows)
}

func TestRequireAuthRejectsMissingOrMalformedHeader(t *testing.T) {
	auth, _, _ := authTestService(t)
	engine := authTestEngine(auth)
	for name, header := range map[string]string{
		"缺失 Authorization": "",
		"非 Bearer 前缀":      "Basic dXNlcjpwYXNz",
		"只有 Bearer 无令牌":    "Bearer ",
		"纯空白令牌":            "Bearer    ",
	} {
		if response := authTestGet(engine, header); response.Code != http.StatusUnauthorized {
			t.Fatalf("%s should be rejected with 401, got %d", name, response.Code)
		} else if !strings.Contains(response.Body.String(), "A0230") {
			t.Fatalf("%s should carry code A0230, got %s", name, response.Body.String())
		}
	}
}

func TestRequireAuthRejectsExpiredAndBadSignatureTokens(t *testing.T) {
	auth, _, _ := authTestService(t)
	engine := authTestEngine(auth)
	// 过期令牌：签名合法但 exp 已过（jwt.Parse 在访问数据库前即拒绝，无需打桩查询）。
	expired := signTestToken("1", "", time.Now().Add(-time.Minute), testJWTSecret)
	if response := authTestGet(engine, "Bearer "+expired); response.Code != http.StatusUnauthorized {
		t.Fatalf("expired token should be rejected, got %d", response.Code)
	}
	// 坏签名：载荷未过期，但用其它密钥签发。
	forged := signTestToken("1", "", time.Now().Add(time.Minute), "another-secret")
	if response := authTestGet(engine, "Bearer "+forged); response.Code != http.StatusUnauthorized {
		t.Fatalf("forged signature should be rejected, got %d", response.Code)
	}
}

func TestRequireAuthAcceptsValidToken(t *testing.T) {
	auth, _, mock := authTestService(t)
	engine := authTestEngine(auth)
	mockUserByID(mock, 7, "tester", 0)
	token := signTestToken("7", "", time.Now().Add(time.Minute), testJWTSecret)
	response := authTestGet(engine, "Bearer "+token)
	if response.Code != http.StatusOK {
		t.Fatalf("valid token should pass, got %d: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"username":"tester"`) {
		t.Fatalf("current user should be written into context, got %s", response.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("user load query missing: %v", err)
	}
}

func TestRequireAuthRejectsRevokedSession(t *testing.T) {
	auth, guard, mock := authTestService(t)
	engine := authTestEngine(auth)
	// 先签发并放行一次（用户加载成功），随后强退该会话：同一令牌应立即失效。
	mockUserByID(mock, 7, "tester", 0)
	token := signTestToken("7", "sess-42", time.Now().Add(time.Minute), testJWTSecret)
	if response := authTestGet(engine, "Bearer "+token); response.Code != http.StatusOK {
		t.Fatalf("token with live session should pass, got %d", response.Code)
	}
	guard.Revoke(t.Context(), "sess-42", time.Minute)
	// 强退后的下一次请求仍会先加载用户（令牌本身未过期），再检查会话标记。
	mockUserByID(mock, 7, "tester", 0)
	if response := authTestGet(engine, "Bearer "+token); response.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session should be rejected even before token expiry, got %d", response.Code)
	} else if !strings.Contains(response.Body.String(), "强制下线") {
		t.Fatalf("revoked session should explain forced logout, got %s", response.Body.String())
	}
}

// permTestEngine 构造挂了 RequirePerm 的引擎：绕过 RequireAuth，直接向上下文注入用户，
// 专注校验权限判定分支（无权限 403 / 超管直通）。
func permTestEngine(perms *permission.Service, user *model.SysUser) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/api/v1/secure", func(c *gin.Context) {
		if user != nil {
			c.Set(util.ContextUserKey, user)
		}
		c.Next()
	}, RequirePerm(perms, "sys:user:create"), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	return engine
}

func permTestGet(engine *gin.Engine) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/secure", nil)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	return recorder
}

func TestRequirePermRejectsUnauthenticatedContext(t *testing.T) {
	gormDB, _ := authTestDB(t)
	engine := permTestEngine(permission.New(gormDB), nil)
	if response := permTestGet(engine); response.Code != http.StatusUnauthorized {
		t.Fatalf("missing user in context should be treated as unauthenticated, got %d", response.Code)
	}
}

func TestRequirePermDeniesWithoutPerm(t *testing.T) {
	gormDB, mock := authTestDB(t)
	// 无个人菜单、无角色 → 权限集合为空 → 403。
	mock.ExpectQuery(`SELECT "menu_id" FROM "sa_system_user_menu"`).
		WillReturnRows(sqlmock.NewRows([]string{"menu_id"}))
	mock.ExpectQuery(`SELECT "role_id" FROM "sa_system_user_role"`).
		WillReturnRows(sqlmock.NewRows([]string{"role_id"}))
	engine := permTestEngine(permission.New(gormDB), &model.SysUser{ID: 7, Username: "tester"})
	response := permTestGet(engine)
	if response.Code != http.StatusForbidden {
		t.Fatalf("user without perm should get 403, got %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), "A0301") || !strings.Contains(response.Body.String(), "权限不足") {
		t.Fatalf("denial should carry code A0301, got %s", response.Body.String())
	}
}

func TestRequirePermAllowsGrantedPerm(t *testing.T) {
	gormDB, mock := authTestDB(t)
	// 个人菜单授予 sys:user:create → 即使无角色也放行（与 Load 的并集语义一致）。
	mock.ExpectQuery(`SELECT "menu_id" FROM "sa_system_user_menu"`).
		WillReturnRows(sqlmock.NewRows([]string{"menu_id"}).AddRow(5))
	mock.ExpectQuery(`SELECT "slug" FROM "sa_system_menu"`).
		WillReturnRows(sqlmock.NewRows([]string{"slug"}).AddRow("sys:user:create"))
	mock.ExpectQuery(`SELECT "role_id" FROM "sa_system_user_role"`).
		WillReturnRows(sqlmock.NewRows([]string{"role_id"}))
	engine := permTestEngine(permission.New(gormDB), &model.SysUser{ID: 7, Username: "tester"})
	if response := permTestGet(engine); response.Code != http.StatusNoContent {
		t.Fatalf("granted perm should pass, got %d: %s", response.Code, response.Body.String())
	}
}

func TestRequirePermSuperAdminBypassesCheck(t *testing.T) {
	gormDB, mock := authTestDB(t)
	// 超管权限加载失败时 Of 降级保留 IsSuper 标记：中间件层面仍应直通（不锁死管理员）。
	mock.ExpectQuery(`SELECT r\.code FROM sa_system_role AS r`).
		WillReturnError(errors.New("db down"))
	engine := permTestEngine(permission.New(gormDB), &model.SysUser{ID: 9, Username: "root", IsSuper: 1})
	if response := permTestGet(engine); response.Code != http.StatusNoContent {
		t.Fatalf("super admin should bypass perm check, got %d: %s", response.Code, response.Body.String())
	}
}

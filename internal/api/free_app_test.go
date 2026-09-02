package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"

	"soft-candy/internal/config"
	"soft-candy/internal/mail"
	"soft-candy/internal/pay"
	"soft-candy/internal/store"
)

func TestFreeAppCreationAndUpdate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.NewMemoryStore()
	srv := NewServer(&config.Config{SiteBaseURL: "http://example.com"}, st, &pay.MockProvider{}, &mail.ConsoleSender{})
	token := enableAdminAuth(t, srv)
	router := gin.New()
	srv.Register(router)

	// 1. 创建价格为 0 的免费产品应成功 (201)
	res := doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps", token, map[string]any{
		"slug": "free-tool", "name": "免费工具", "price": 0,
		"category": "实用工具", "tagline": "完全免费的工具",
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("create free app status=%d body=%s", res.Code, res.Body.String())
	}

	// 验证公开读取到的产品价格为 0
	res = doJSON(t, router, http.MethodGet, "/api/v1/apps/free-tool", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("get app status=%d body=%s", res.Code, res.Body.String())
	}
	var app store.App
	if err := json.Unmarshal(res.Body.Bytes(), &app); err != nil {
		t.Fatalf("decode app: %v", err)
	}
	if app.Price != 0 {
		t.Fatalf("expected price 0, got %f", app.Price)
	}

	// 2. 更新已有产品价格为 0 应成功 (200)
	res = doAuthedJSON(t, router, http.MethodPut, "/api/v1/admin/apps/sujiya", token, map[string]any{
		"slug": "sujiya", "name": "速记鸭", "price": 0,
		"category": "效率工具",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("update sujiya price to 0 status=%d body=%s", res.Code, res.Body.String())
	}

	res = doJSON(t, router, http.MethodGet, "/api/v1/apps/sujiya", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("get sujiya status=%d body=%s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &app); err != nil {
		t.Fatalf("decode sujiya: %v", err)
	}
	if app.Price != 0 {
		t.Fatalf("expected sujiya price 0, got %f", app.Price)
	}

	// 3. 价格小于 0 应返回 422 INVALID_APP
	res = doAuthedJSON(t, router, http.MethodPost, "/api/v1/admin/apps", token, map[string]any{
		"slug": "neg-tool", "name": "负价格工具", "price": -5,
	})
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for negative price, got %d body=%s", res.Code, res.Body.String())
	}
	var errBody struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &errBody)
	if errBody.Error != "INVALID_APP" {
		t.Fatalf("expected INVALID_APP, got %s", errBody.Error)
	}

	// 4. 对价格为 0 的免费产品下单应返回 422 FREE_APP
	res = doJSON(t, router, http.MethodPost, "/api/v1/orders", map[string]any{
		"appSlug": "free-tool",
		"email":   "user@example.com",
		"level":   "pro",
	})
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for ordering free app, got %d body=%s", res.Code, res.Body.String())
	}
	_ = json.Unmarshal(res.Body.Bytes(), &errBody)
	if errBody.Error != "FREE_APP" {
		t.Fatalf("expected FREE_APP error code, got %s (msg: %s)", errBody.Error, errBody.Message)
	}
}

package ops

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

func parseBody(t *testing.T, body string) *httpapi.ObjectBody {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req
	b, appErr := httpapi.BindObjectBody(c)
	if appErr != nil {
		t.Fatalf("BindObjectBody(%s) failed: %v", body, appErr)
	}
	return b
}

func TestLeadInputFromBodyAliases(t *testing.T) {
	b := parseBody(t, `{
		"name":"TEST_线索",
		"contact_name":"张三",
		"contact_phone":"13800000000",
		"note":"首次沟通",
		"source":"walkin",
		"city_id":"c1",
		"agent_id":"a1",
		"stage":"lead",
		"next_follow_up_at":"2026-12-23T09:00:00+08:00"
	}`)
	in, appErr := leadInputFromBody(b)
	if appErr != nil {
		t.Fatalf("leadInputFromBody: %v", appErr)
	}
	if in.MerchantName != "TEST_线索" || in.ContactName == nil || *in.ContactName != "张三" || in.Notes == nil || *in.Notes != "首次沟通" {
		t.Errorf("别名解析异常: %+v", in)
	}
	if in.CityID != "c1" || in.AgentID == nil || *in.AgentID != "a1" || in.Stage == nil || *in.Stage != "lead" {
		t.Errorf("字段解析异常: %+v", in)
	}
	want := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	if in.NextActionAt == nil || !in.NextActionAt.Equal(want) {
		t.Errorf("next_follow_up_at = %v, want %v", in.NextActionAt, want)
	}
}

func TestLeadInputFromBodyTypeErrors(t *testing.T) {
	b := parseBody(t, `{"merchant_name":123}`)
	if _, appErr := leadInputFromBody(b); appErr == nil {
		t.Errorf("merchant_name 非字符串应返回 400")
	}
	b = parseBody(t, `{"merchant_name":"X","next_action_at":"not-a-time"}`)
	if _, appErr := leadInputFromBody(b); appErr == nil {
		t.Errorf("非法时间应返回 400")
	}
}

func TestLeadPatchFromBodyPresence(t *testing.T) {
	b := parseBody(t, `{"name":"新名称","notes":null,"next_follow_up_at":null,"stage":"contacted"}`)
	p, appErr := leadPatchFromBody(b)
	if appErr != nil {
		t.Fatalf("leadPatchFromBody: %v", appErr)
	}
	if !p.SetMerchantName || p.MerchantName != "新名称" {
		t.Errorf("merchant_name 补丁异常")
	}
	if !p.SetNotes || p.Notes != nil {
		t.Errorf("notes=null 应显式置空")
	}
	if !p.SetNextActionAt || p.NextActionAt != nil {
		t.Errorf("next_follow_up_at=null 应显式置空")
	}
	if !p.SetStage || p.Stage != "contacted" {
		t.Errorf("stage 补丁异常")
	}
	if p.SetContactName || p.SetCityID || p.SetOwnerUserID {
		t.Errorf("未提供字段不应设置 Set 标记")
	}
}

func TestTemplateInputFromBodyAliases(t *testing.T) {
	b := parseBody(t, `{"title":"夜宵共创模板","category":"co_creation","body_md":"# 正文","scope_type":"city","city_id":"c1","status":"pending_review"}`)
	in, appErr := templateInputFromBody(b)
	if appErr != nil {
		t.Fatalf("templateInputFromBody: %v", appErr)
	}
	if in.Title != "夜宵共创模板" || in.Category != "co_creation" || in.Content != "# 正文" {
		t.Errorf("模板字段解析异常: %+v", in)
	}
	if in.ScopeType != "city" || in.CityID == nil || *in.CityID != "c1" || in.Status == nil || *in.Status != "pending_review" {
		t.Errorf("模板作用域解析异常: %+v", in)
	}
	b = parseBody(t, `{"title":"T","category":"prep","content":"C"}`)
	in, appErr = templateInputFromBody(b)
	if appErr != nil || in.Content != "C" {
		t.Errorf("content 别名解析异常: %+v err=%v", in, appErr)
	}
}

func TestTrainingInputAndPatchFromBody(t *testing.T) {
	b := parseBody(t, `{"title":"培训一","owner_type":"merchant","owner_id":"m1","assignee_id":"u1","due_at":"2026-12-31T00:00:00Z"}`)
	in, appErr := trainingInputFromBody(b)
	if appErr != nil {
		t.Fatalf("trainingInputFromBody: %v", appErr)
	}
	if in.Title != "培训一" || in.OwnerType != "merchant" || in.OwnerID != "m1" || in.AssigneeUserID == nil || *in.AssigneeUserID != "u1" || in.DueAt == nil {
		t.Errorf("培训输入解析异常: %+v", in)
	}

	b = parseBody(t, `{"status":"completed","feedback":{"summary":"已培训"}}`)
	p, appErr := trainingPatchFromBody(b)
	if appErr != nil {
		t.Fatalf("trainingPatchFromBody: %v", appErr)
	}
	if !p.SetStatus || p.Status != "completed" || !p.SetFeedback || p.Feedback["summary"] != "已培训" {
		t.Errorf("培训补丁解析异常: %+v", p)
	}

	b = parseBody(t, `{"result":{"score":100}}`)
	p, appErr = trainingPatchFromBody(b)
	if appErr != nil || !p.SetFeedback || p.Feedback["score"].(float64) != 100 {
		t.Errorf("result 别名解析异常: %+v err=%v", p, appErr)
	}

	b = parseBody(t, `{"feedback":"not-object"}`)
	if _, appErr := trainingPatchFromBody(b); appErr == nil {
		t.Errorf("feedback 非对象应返回 400")
	}
}

func TestInspectionInputFromBody(t *testing.T) {
	b := parseBody(t, `{
		"merchant_id":"m1",
		"agent_id":"a1",
		"score":85,
		"note":"需整改",
		"findings":[{"item":"卫生","passed":false,"note":"地面"}],
		"media_urls":["https://example.invalid/a.png"],
		"inspected_at":"2026-12-22T08:00:00Z"
	}`)
	in, appErr := inspectionInputFromBody(b)
	if appErr != nil {
		t.Fatalf("inspectionInputFromBody: %v", appErr)
	}
	if in.MerchantID != "m1" || in.Score == nil || *in.Score != 85 || in.Note == nil || *in.Note != "需整改" {
		t.Errorf("巡检输入解析异常: %+v", in)
	}
	if !in.FindingsSet || len(in.Findings) != 1 || in.Findings[0].Item != "卫生" || in.Findings[0].Passed {
		t.Errorf("findings 解析异常: %+v", in.Findings)
	}
	if !in.MediaURLsSet || len(in.MediaURLs) != 1 || in.InspectedAt == nil {
		t.Errorf("media_urls/inspected_at 解析异常: %+v", in)
	}

	b = parseBody(t, `{"merchant_id":"m1","checklist":[{"item":"证照","ok":true}],"attachments":[{"url":"u"}]}`)
	in, appErr = inspectionInputFromBody(b)
	if appErr != nil || in.Checklist == nil || in.Attachments == nil {
		t.Errorf("checklist/attachments 解析异常: %+v err=%v", in, appErr)
	}

	b = parseBody(t, `{"merchant_id":"m1","score":"bad"}`)
	if _, appErr := inspectionInputFromBody(b); appErr == nil {
		t.Errorf("score 非数字应返回 400")
	}
	b = parseBody(t, `{"merchant_id":"m1","findings":"bad"}`)
	if _, appErr := inspectionInputFromBody(b); appErr == nil {
		t.Errorf("findings 非数组应返回 400")
	}
}

func TestTicketInputAndPatchFromBody(t *testing.T) {
	b := parseBody(t, `{"merchant_id":"m1","title":"无法核销","description":"扫码失败","type":"support","priority":"high","assignee_id":"u1","related_booking_id":"b1"}`)
	in, appErr := ticketInputFromBody(b)
	if appErr != nil {
		t.Fatalf("ticketInputFromBody: %v", appErr)
	}
	if in.MerchantID != "m1" || in.Title != "无法核销" || in.Type != "support" || in.Priority != "high" || in.AssigneeUserID == nil || in.RelatedBookingID == nil {
		t.Errorf("工单输入解析异常: %+v", in)
	}
	b = parseBody(t, `{"status":"resolved","resolution":"已处理","assignee_user_id":null,"priority":"urgent"}`)
	p, appErr := ticketPatchFromBody(b)
	if appErr != nil {
		t.Fatalf("ticketPatchFromBody: %v", appErr)
	}
	if !p.SetStatus || p.Status != "resolved" || !p.SetResolution || p.Resolution == nil || *p.Resolution != "已处理" {
		t.Errorf("工单补丁解析异常: %+v", p)
	}
	if !p.SetAssignee || p.AssigneeUserID != nil || !p.SetPriority || p.Priority != "urgent" {
		t.Errorf("工单补丁置空/优先级解析异常: %+v", p)
	}
}

func TestHandlersRequireSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler(nil)
	r := gin.New()
	r.GET("/dashboard", h.GetAgentDashboard)
	r.POST("/admin/templates", h.PostAdminOperatingTemplates)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		path := "/dashboard"
		if method == http.MethodPost {
			path = "/admin/templates"
		}
		req := httptest.NewRequest(method, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s status=%d, want 401", method, path, w.Code)
		}
	}
}

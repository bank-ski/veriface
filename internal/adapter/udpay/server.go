package udpay

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Server 是 UDPay 适配层 HTTP 服务（复刻 C# Program.cs 的路由与中间件链）。
type Server struct {
	Config     Config
	Auth       *Authenticator
	Service    *Service
	StaticRoot string
	Version    string
	Revision   string
}

// rateLimiter 是按远端 IP 的固定窗口限流（复刻 C# PartitionedRateLimiter）。
type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]*rateBucket
}

type rateBucket struct {
	count   int
	resetAt time.Time
}

func newRateLimiter(limit int) *rateLimiter {
	if limit < 1 {
		limit = 1
	}
	return &rateLimiter{limit: limit, window: time.Minute, buckets: map[string]*rateBucket{}}
}

func (l *rateLimiter) allow(peer string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	bucket, ok := l.buckets[peer]
	if !ok || now.After(bucket.resetAt) {
		l.buckets[peer] = &rateBucket{count: 1, resetAt: now.Add(l.window)}
		return true
	}
	if bucket.count >= l.limit {
		return false
	}
	bucket.count++
	return true
}

func (s *Server) handleLive(w http.ResponseWriter, _ *http.Request) {
	body := map[string]any{"status": "live"}
	if s.Version != "" {
		body["version"] = s.Version
	}
	if s.Revision != "" {
		body["revision"] = s.Revision
	}
	writeJSONStatus(w, http.StatusOK, body)
}

func isHealthPath(path string) bool {
	switch path {
	case "/health", "/health/live", "/health/ready",
		"/api/health", "/api/health/live", "/api/health/ready":
		return true
	}
	return false
}

// handleReady 检查数据库可用性，供 K8s readinessProbe 使用；不参与限流。
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.Service == nil || s.Service.DB == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready"})
		return
	}
	sqlDB, err := s.Service.DB.DB()
	if err != nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready"})
		return
	}
	body := map[string]any{"status": "ready"}
	if s.Version != "" {
		body["version"] = s.Version
	}
	writeJSONStatus(w, http.StatusOK, body)
}

// Handler 装配路由与中间件（no-store → 限流 → 静态/业务路由 → JSON 404 兜底）。
func (s *Server) Handler() http.Handler {
	limiter := newRateLimiter(s.Config.RateLimitPerMinute)
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", s.handleLive)
	mux.HandleFunc("GET /health/live", s.handleLive)
	mux.HandleFunc("GET /api/health", s.handleLive)
	mux.HandleFunc("GET /api/health/live", s.handleLive)
	mux.HandleFunc("GET /health/ready", s.handleReady)
	mux.HandleFunc("GET /api/health/ready", s.handleReady)
	mux.HandleFunc("POST /api/v2/identities/documents", s.withError(s.handleDocuments))
	mux.HandleFunc("POST /api/v2/identities/documents/verify", s.withError(s.handleDocumentsVerify))
	mux.HandleFunc("POST /api/v2/identities/documents/preview", s.withError(s.handleDocumentsPreview))
	mux.HandleFunc("POST /api/v2/identities/passport", s.withError(s.handlePassport))
	mux.HandleFunc("POST /api/v2/identities/profile", s.withError(s.authJSON(s.handleProfile)))
	mux.HandleFunc("POST /api/v2/identities/photos", s.withError(s.authJSON(s.handlePhotos)))
	mux.HandleFunc("POST /api/v2/identities/history", s.withError(s.authJSON(s.handleHistoryList)))
	mux.HandleFunc("POST /api/v2/identities/history/detail", s.withError(s.authJSON(s.handleHistoryDetail)))
	mux.HandleFunc("POST /api/v2/identities/documents/unlink", s.withError(s.authJSON(s.handleDocumentsUnlink)))
	mux.HandleFunc("POST /api/v2/identities/face/unlink", s.withError(s.authJSON(s.handleFaceUnlink)))
	mux.HandleFunc("GET /api/v2/identities/sessions/{id}/callback", s.withError(s.authGet(s.handleSessionCallback)))
	mux.HandleFunc("GET /api/v2/identities/sessions/{id}/result", s.withError(s.authGet(s.handleSessionResult)))
	mux.HandleFunc("POST /api/v2/identities/sessions", s.withError(s.authJSON(s.handleCreateSession)))
	mux.HandleFunc("POST /api/v2/identities/session-info", s.withError(s.handleSessionInfo))
	mux.HandleFunc("POST /api/v2/identities/capture", s.withError(s.handleCapture))
	mux.HandleFunc("POST /api/v2/identities/profile/delete", s.withError(s.authJSON(s.handleProfileDelete)))
	// 根模式兜底 JSON 404（复刻 C# MapFallback → NOT_FOUND），且经 mux.ServeHTTP 派发
	// 保证 {id} 等通配 PathValue 正常注入。
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, newRequestID(), NewError("NOT_FOUND"))
	})

	return s.withAccessLog(s.withCors(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := newRequestID()
		w.Header().Set("Cache-Control", "no-store")
		peer, _, _ := net.SplitHostPort(r.RemoteAddr)
		if peer == "" {
			peer = r.RemoteAddr
		}
		if s.Config.RateLimitEnabled && !isHealthPath(r.URL.Path) && !limiter.allow(peer) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)
			if err := json.NewEncoder(w).Encode(errorBody(requestID, "RATE_LIMIT_EXCEEDED",
				errorCatalog["RATE_LIMIT_EXCEEDED"].Message)); err != nil {
				slog.Warn("写限流响应失败", "err", err)
			}
			return
		}
		// 静态托管（/identity/face 采集页构建产物）优先于业务路由与 JSON 404 兜底。
		if s.StaticRoot != "" && s.serveStatic(w, r) {
			return
		}
		mux.ServeHTTP(&requestIDWriter{ResponseWriter: w, id: requestID}, r)
	})))
}

// withAccessLog 记录每次请求的方法、路径与状态码，用于联调定位与观测。
func (s *Server) withAccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		log.Printf("INFO access %s %s -> %d", r.Method, r.URL.Path, recorder.status)
	})
}

// statusRecorder 捕获 WriteHeader 的状态码供访问日志使用。
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// withCors 为 Web 端直连提供跨域支持：仅放行 CORS_ORIGINS 白名单来源，
// 预检 OPTIONS 直接 204；未配置白名单时不注入任何跨域头（纯服务端调用保持原行为）。
// 放行头覆盖 CPay 出站契约（X-API-Key / X-Identity-Operation-ID / Include-Fields / If-Match）。
func (s *Server) withCors(next http.Handler) http.Handler {
	allowed := s.Config.CorsAllowOrigins
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			for _, allowedOrigin := range allowed {
				if allowedOrigin == origin {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Add("Vary", "Origin")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key, X-Identity-Operation-ID, X-Identity-Include-Document-Fields, If-Match")
					w.Header().Set("Access-Control-Max-Age", "600")
					break
				}
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requestIDWriter 携带请求 ID 供错误输出使用。
type requestIDWriter struct {
	http.ResponseWriter
	id string
}

func (w *requestIDWriter) requestID() string { return w.id }

type requestIDCarrier interface{ requestID() string }

func newRequestID() string {
	return "req_" + uuid.NewString()[:26]
}

// withError 统一异常处理（复刻 C# UdpayExceptionHandler：APIError → 目录响应；其余 500）。
func (s *Server) withError(next func(http.ResponseWriter, *http.Request) *APIError) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if apiErr := next(w, r); apiErr != nil {
			requestID := newRequestID()
			if carrier, ok := w.(requestIDCarrier); ok {
				requestID = carrier.requestID()
			}
			if apiErr.Status >= http.StatusInternalServerError {
				slog.Error("适配层接口处理异常", "method", r.Method, "path", r.URL.Path,
					"status", apiErr.Status, "code", apiErr.Code, "request_id", requestID)
			}
			writeError(w, requestID, apiErr)
		}
	}
}

// authJSON 解析 JSON 体 + X-API-Key 鉴权后调用业务函数。
func (s *Server) authJSON(next func(http.ResponseWriter, *http.Request, *AuthenticatedCaller, map[string]any) *APIError) func(http.ResponseWriter, *http.Request) *APIError {
	return func(w http.ResponseWriter, r *http.Request) *APIError {
		caller, apiErr := s.authenticate(w, r)
		if apiErr != nil {
			return apiErr
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil || len(raw) == 0 {
			return NewError("IDENTITY_INVALID")
		}
		var body map[string]any
		if json.Unmarshal(raw, &body) != nil {
			return NewError("IDENTITY_INVALID")
		}
		return next(w, r, caller, body)
	}
}

func (s *Server) authGet(next func(http.ResponseWriter, *http.Request, *AuthenticatedCaller) *APIError) func(http.ResponseWriter, *http.Request) *APIError {
	return func(w http.ResponseWriter, r *http.Request) *APIError {
		caller, apiErr := s.authenticate(w, r)
		if apiErr != nil {
			return apiErr
		}
		return next(w, r, caller)
	}
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (*AuthenticatedCaller, *APIError) {
	caller, apiErr := s.Auth.Authenticate(r.Context(), r.Header.Get("X-API-Key"))
	if apiErr != nil {
		return nil, apiErr
	}
	return caller, nil
}

func bodyString(body map[string]any, key string) string {
	if value, ok := body[key].(string); ok {
		return value
	}
	return ""
}

func writeJSONStatus(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("写响应失败", "err", err, "status", status)
	}
}

// serveStatic 提供静态文件与 SPA 目录回退；未命中返回 false 走 JSON 404。
// /identity/face 是采集页 SPA 入口：页面与其相对资源（audio 提示音等）按该前缀映射到 StaticRoot，
// 使采集页与适配器同源部署，无需独立前端服务。
func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead || s.StaticRoot == "" {
		return false
	}
	const capturePrefix = "/identity/face"
	if r.URL.Path == capturePrefix {
		if info, err := statFile(filepath.Join(s.StaticRoot, "index.html")); err == nil && !info.IsDir() {
			http.ServeFile(w, r, filepath.Join(s.StaticRoot, "index.html"))
			return true
		}
		return false
	}
	trimmed := r.URL.Path
	prefixScoped := false
	if strings.HasPrefix(trimmed, capturePrefix+"/") {
		trimmed = strings.TrimPrefix(trimmed, capturePrefix)
		prefixScoped = true
	}
	clean := filepath.Clean("/" + trimmed)
	target := filepath.Join(s.StaticRoot, clean)
	if info, err := statFile(target); err == nil && !info.IsDir() {
		http.ServeFile(w, r, target)
		return true
	}
	if prefixScoped {
		return false // 采集页前缀下的未知文件不回退到通用静态目录
	}
	if !strings.Contains(filepath.Base(clean), ".") {
		for _, candidate := range []string{
			filepath.Join(s.StaticRoot, clean, "index.html"),
			filepath.Join(s.StaticRoot, clean+".html"),
		} {
			if _, err := statFile(candidate); err == nil {
				http.ServeFile(w, r, candidate)
				return true
			}
		}
	}
	return false
}

// ---------- 端点 ----------

func (s *Server) handleDocuments(w http.ResponseWriter, r *http.Request) *APIError {
	authStart := time.Now()
	caller, apiErr := s.authenticate(w, r)
	if apiErr != nil {
		return apiErr
	}
	authDur := msSince(authStart)
	multipartStart := time.Now()

	form, files, apiErr := parseMultipart(w, r)
	if apiErr != nil {
		return apiErr
	}
	userID, apiErr := ValidateUserID(formValue(form, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	documentType := strings.TrimSpace(formValue(form, "document_type"))
	_, businessType, ok := resolveDocumentType(documentType)
	if !ok {
		return NewError("IDENTITY_INVALID")
	}
	front, frontType, apiErr := readImage(files["front"])
	if apiErr != nil {
		return apiErr
	}
	var back []byte
	var backType string
	if files["back"] != nil {
		back, backType, apiErr = readImage(files["back"])
		if apiErr != nil {
			return apiErr
		}
	} else if !backOptionalDocumentTypes[businessType] {
		return NewError("IDENTITY_DOCUMENT_BACK_REQUIRED")
	}
	multipartDur := msSince(multipartStart)

	var operationID *uuid.UUID
	if opHeader := strings.TrimSpace(r.Header.Get("X-Identity-Operation-ID")); opHeader != "" {
		parsed, err := uuid.Parse(opHeader)
		if err != nil {
			return NewError("IDENTITY_INVALID")
		}
		operationID = &parsed
	}

	var verificationID *uuid.UUID
	if raw := strings.TrimSpace(r.Header.Get("X-Identity-Verification-ID")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return NewError("IDENTITY_VERIFICATION_INVALID")
		}
		verificationID = &parsed
	}

	processingStart := time.Now()
	response, apiErr := s.Service.SaveDocument(r.Context(), caller, userID, documentType,
		front, frontType, back, backType, verificationID, operationID,
		r.Header.Get("X-Identity-Operation-ID"), r.Header.Get("X-Identity-Include-Document-Fields"))
	if apiErr != nil {
		return apiErr
	}
	w.Header().Set("Server-Timing", "auth;dur="+strconv.FormatFloat(authDur, 'f', 1, 64)+
		", multipart;dur="+strconv.FormatFloat(multipartDur, 'f', 1, 64)+
		", processing;dur="+strconv.FormatFloat(msSince(processingStart), 'f', 1, 64))
	writeJSONStatus(w, http.StatusCreated, response)
	return nil
}

// handleDocumentsPreview 对应 idswyft POST /api/v2/identities/documents/preview：
// 只识别不建档，请求不带 user_id，响应始终是 {full_name, document_number, cpf}。
func (s *Server) handleDocumentsPreview(w http.ResponseWriter, r *http.Request) *APIError {
	if _, apiErr := s.authenticate(w, r); apiErr != nil {
		return apiErr
	}
	form, files, apiErr := parseMultipart(w, r)
	if apiErr != nil {
		return apiErr
	}
	documentType := strings.TrimSpace(formValue(form, "document_type"))
	if _, _, ok := resolveDocumentType(documentType); !ok {
		return NewError("IDENTITY_INVALID")
	}
	front, frontType, apiErr := readImage(files["front"])
	if apiErr != nil {
		return apiErr
	}
	var back []byte
	var backType string
	if files["back"] != nil {
		back, backType, apiErr = readImage(files["back"])
		if apiErr != nil {
			return apiErr
		}
	}
	// issuing_country 仍可能出现在请求里（CPay 2428 契约），但 MiniCPM-OCR
	// 直接读图，不需要国家上下文，适配器忽略该字段。
	response, apiErr := s.Service.PreviewDocument(r.Context(), documentType, front, frontType, back, backType)
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

// handleDocumentsVerify 对应 CPay 提交前的只读核验：完成证件判定并签发短期票据，不建档。
func (s *Server) handleDocumentsVerify(w http.ResponseWriter, r *http.Request) *APIError {
	caller, apiErr := s.authenticate(w, r)
	if apiErr != nil {
		return apiErr
	}
	form, files, apiErr := parseMultipart(w, r)
	if apiErr != nil {
		return apiErr
	}
	userID, apiErr := ValidateUserID(formValue(form, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	documentType := strings.TrimSpace(formValue(form, "document_type"))
	if _, _, ok := resolveDocumentType(documentType); !ok {
		return NewError("IDENTITY_INVALID")
	}
	front, frontType, apiErr := readImage(files["front"])
	if apiErr != nil {
		return apiErr
	}
	var back []byte
	var backType string
	if files["back"] != nil {
		back, backType, apiErr = readImage(files["back"])
		if apiErr != nil {
			return apiErr
		}
	}
	response, apiErr := s.Service.VerifyDocument(r.Context(), caller, userID, documentType,
		front, frontType, back, backType)
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

func (s *Server) handlePassport(w http.ResponseWriter, r *http.Request) *APIError {
	caller, apiErr := s.authenticate(w, r)
	if apiErr != nil {
		return apiErr
	}
	form, files, apiErr := parseMultipart(w, r)
	if apiErr != nil {
		return apiErr
	}
	userID, apiErr := ValidateUserID(formValue(form, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	passport, passportType, apiErr := readImage(files["passport"])
	if apiErr != nil {
		return apiErr
	}
	response, apiErr := s.Service.SaveDocument(r.Context(), caller, userID, "passport",
		passport, passportType, nil, "", nil, nil, "", "")
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusCreated, response)
	return nil
}

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller, body map[string]any) *APIError {
	userID, apiErr := ValidateUserID(bodyString(body, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	response, apiErr := s.Service.GetProfile(r.Context(), caller.TenantID, userID)
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

func (s *Server) handlePhotos(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller, body map[string]any) *APIError {
	userID, apiErr := ValidateUserID(bodyString(body, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	response, apiErr := s.Service.GetPhotos(r.Context(), caller.TenantID, userID)
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

func (s *Server) handleHistoryList(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller, body map[string]any) *APIError {
	userID, apiErr := ValidateUserID(bodyString(body, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	response, apiErr := s.Service.GetHistoryList(r.Context(), caller.TenantID, userID, bodyString(body, "before"))
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

func (s *Server) handleHistoryDetail(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller, body map[string]any) *APIError {
	userID, apiErr := ValidateUserID(bodyString(body, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	response, apiErr := s.Service.GetHistoryDetail(r.Context(), caller.TenantID, userID, bodyString(body, "record_id"))
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

func (s *Server) handleDocumentsUnlink(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller, body map[string]any) *APIError {
	userID, apiErr := ValidateUserID(bodyString(body, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	if apiErr := s.Service.UnlinkDocuments(r.Context(), caller.TenantID, userID); apiErr != nil {
		return apiErr
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleFaceUnlink(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller, body map[string]any) *APIError {
	userID, apiErr := ValidateUserID(bodyString(body, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	if apiErr := s.Service.UnlinkFace(r.Context(), caller.TenantID, userID); apiErr != nil {
		return apiErr
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleSessionCallback(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller) *APIError {
	response, apiErr := s.Service.GetSessionCallbackStatus(r.Context(), caller.TenantID, r.PathValue("id"))
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

func (s *Server) handleSessionResult(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller) *APIError {
	response, apiErr := s.Service.GetSessionResult(r.Context(), caller.TenantID, r.PathValue("id"))
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller, body map[string]any) *APIError {
	userID, apiErr := ValidateUserID(bodyString(body, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	response, _, apiErr := s.Service.CreateSession(r.Context(), caller.TenantID, userID,
		strings.TrimSpace(bodyString(body, "mode")),
		bodyString(body, "parent_origin"), bodyString(body, "callback_host"))
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusCreated, response)
	return nil
}

// handleSessionInfo 采集页启动查询：X-Face-Embed-Token 鉴权，无 multipart 体。
func (s *Server) handleSessionInfo(w http.ResponseWriter, r *http.Request) *APIError {
	response, apiErr := s.Service.SessionInfo(r.Context(), r.Header.Get("X-Face-Embed-Token"))
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

func (s *Server) handleCapture(w http.ResponseWriter, r *http.Request) *APIError {
	form, files, apiErr := parseMultipart(w, r)
	if apiErr != nil {
		return apiErr
	}
	// 表单键只允许 liveness_metadata（复刻 C# form.Keys 白名单）。
	for key := range form {
		if key != "liveness_metadata" {
			return NewError("IDENTITY_INVALID")
		}
	}
	selfie, selfieType, apiErr := readImage(files["selfie"])
	if apiErr != nil {
		return apiErr
	}
	var metadata *LivenessMetadata
	if raw := formValue(form, "liveness_metadata"); strings.TrimSpace(raw) != "" {
		metadata = &LivenessMetadata{}
		if json.Unmarshal([]byte(raw), metadata) != nil {
			return NewError("LIVENESS_METADATA_INVALID")
		}
	}
	if apiErr := ValidateLivenessMetadata(metadata); apiErr != nil {
		return apiErr
	}
	response, apiErr := s.Service.Capture(r.Context(), r.Header.Get("X-Face-Embed-Token"),
		selfie, selfieType, metadata)
	if apiErr != nil {
		return apiErr
	}
	writeJSONStatus(w, http.StatusOK, response)
	return nil
}

func (s *Server) handleProfileDelete(w http.ResponseWriter, r *http.Request, caller *AuthenticatedCaller, body map[string]any) *APIError {
	userID, apiErr := ValidateUserID(bodyString(body, "user_id"))
	if apiErr != nil {
		return apiErr
	}
	if apiErr := s.Service.DeleteProfile(r.Context(), caller.TenantID, userID, r.Header.Get("If-Match"), r.Header.Get("X-Identity-Profile-Revision")); apiErr != nil {
		return apiErr
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---------- multipart 辅助 ----------

func parseMultipart(w http.ResponseWriter, r *http.Request) (map[string][]string, map[string]*multipartFile, *APIError) {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		return nil, nil, NewError("IDENTITY_INVALID")
	}
	// 正反面各 10MB，另留 1MB 表单余量。
	r.Body = http.MaxBytesReader(w, r.Body, 2*MaxImageBytes+1<<20)
	if err := r.ParseMultipartForm(MaxImageBytes); err != nil {
		return nil, nil, NewError("IDENTITY_INVALID")
	}
	form := map[string][]string{}
	if r.MultipartForm != nil {
		for key, values := range r.MultipartForm.Value {
			form[key] = values
		}
	}
	files := map[string]*multipartFile{}
	if r.MultipartForm != nil {
		for key, fileHeaders := range r.MultipartForm.File {
			if len(fileHeaders) > 0 {
				files[key] = &multipartFile{header: fileHeaders[0]}
			}
		}
	}
	return form, files, nil
}

func formValue(form map[string][]string, key string) string {
	if values, ok := form[key]; ok && len(values) > 0 {
		return values[0]
	}
	return ""
}

func msSince(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000.0
}

var _ = gorm.ErrRecordNotFound

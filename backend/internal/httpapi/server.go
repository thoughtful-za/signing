package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/thoughtful-za/signing/internal/account"
	"github.com/thoughtful-za/signing/internal/ask"
	"github.com/thoughtful-za/signing/internal/audit"
	"github.com/thoughtful-za/signing/internal/auth"
	"github.com/thoughtful-za/signing/internal/business"
	"github.com/thoughtful-za/signing/internal/clients"
	"github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/limits"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/packages"
	"github.com/thoughtful-za/signing/internal/pdf"
	"github.com/thoughtful-za/signing/internal/security"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
	"github.com/thoughtful-za/signing/internal/templates"
	"github.com/thoughtful-za/signing/internal/validate"
)

type Server struct {
	Cfg        config.Config
	Store      store.Store
	Notify     notify.Notifier
	Auth       *auth.Service
	Business   *business.Service
	Templates  *templates.Service
	Packages   *packages.Service
	Audit      *audit.Logger
	Account    *account.Service
	Signer     signing.HashSigner
	Ask        *ask.Service
	Clients    *clients.Service
	TemplateAI *templates.AIService
	AskLog     *ask.Log
	Security   *security.Service
	// SecurityQueue sends a check to SQS when the queue URL is configured.
	SecurityQueue func(ctx context.Context, businessID, packageID, actorID string) error
	Mux           *http.ServeMux
}

func New(cfg config.Config, st store.Store, n notify.Notifier, signer signing.HashSigner) *Server {
	aud := &audit.Logger{Store: st}
	biz := &business.Service{Store: st, Notify: n, Origin: cfg.PublicOrigin}
	s := &Server{
		Cfg: cfg, Store: st, Notify: n, Signer: signer, Audit: aud, Business: biz,
		Auth:      &auth.Service{Store: st, Notify: n, Cfg: cfg},
		Templates: &templates.Service{Store: st, Business: biz},
		Account:   &account.Service{Store: st, Auth: &auth.Service{Store: st, Notify: n, Cfg: cfg}, Notify: n, Origin: cfg.PublicOrigin},
		Packages:  &packages.Service{Store: st, Audit: aud, Business: biz, Signer: signer, Origin: cfg.PublicOrigin},
		Mux:       http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	// CloudFront sends /api/... from signing.co.za; s.thought.bz sends /v1/... and /health.
	return stripAPIPrefix(s.withSecurity(s.withActivity(s.withRequestCache(s.withSessionRenewal(s.Mux)))))
}

func stripAPIPrefix(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/api" || strings.HasPrefix(path, "/api/") {
			clone := r.Clone(r.Context())
			clone.URL.Path = strings.TrimPrefix(path, "/api")
			if clone.URL.Path == "" {
				clone.URL.Path = "/"
			}
			if clone.URL.RawPath != "" {
				clone.URL.RawPath = strings.TrimPrefix(clone.URL.RawPath, "/api")
				if clone.URL.RawPath == "" {
					clone.URL.RawPath = "/"
				}
			}
			next.ServeHTTP(w, clone)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) routes() {
	m := s.Mux
	m.HandleFunc("GET /v1/public/library.md", s.handlePublicLibraryMarkdown)
	m.HandleFunc("GET /v1/public/lib.md", s.handlePublicLibraryMarkdown)
	m.HandleFunc("POST /v1/public/lib/ask", s.handlePublicLibAsk)
	m.HandleFunc("GET /v1/public/doc/{segment}", s.handlePublicDocOne)
	m.HandleFunc("GET /v1/public/doc/{business}/{template}", s.handlePublicDocTwo)
	m.HandleFunc("GET /v1/public/doc/{segment}/comments", s.handlePublicDocOneListComments)
	m.HandleFunc("POST /v1/public/doc/{segment}/comments", s.handlePublicDocOneCreateComment)
	m.HandleFunc("POST /v1/public/doc/{segment}/comments/{cid}/replies", s.handlePublicDocOneReplyComment)
	m.HandleFunc("GET /v1/public/doc/{business}/{template}/comments", s.handlePublicDocTwoListComments)
	m.HandleFunc("POST /v1/public/doc/{business}/{template}/comments", s.handlePublicDocTwoCreateComment)
	m.HandleFunc("POST /v1/public/doc/{business}/{template}/comments/{cid}/replies", s.handlePublicDocTwoReplyComment)
	m.HandleFunc("POST /v1/public/doc/copy", s.handleCopyPublicDoc)
	m.HandleFunc("POST /v1/internal/library/seed", s.handleInternalLibrarySeed)
	m.HandleFunc("POST /v1/internal/library/merge", s.handleInternalLibraryMerge)
	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	// "/{$}" matches only the root path, so unknown routes still get the 404.
	// signing.co.za/api and /api/ arrive here as "/" after stripAPIPrefix.
	m.HandleFunc("GET /{$}", s.handleRootIndex)
	m.HandleFunc("GET /v1/auth/csrf", s.handleCSRF)
	m.HandleFunc("POST /v1/auth/signup/gate", s.handleSignupGate)
	m.HandleFunc("POST /v1/auth/signup", s.handleSignup)
	m.HandleFunc("POST /v1/auth/otp/email", s.handleSendEmailOTP)
	m.HandleFunc("POST /v1/auth/otp/email/verify", s.handleVerifyEmailOTP)
	m.HandleFunc("POST /v1/auth/otp/whatsapp", s.handleSendWhatsAppOTP)
	m.HandleFunc("POST /v1/auth/otp/whatsapp/verify", s.handleVerifyWhatsAppOTP)
	m.HandleFunc("POST /v1/auth/login", s.handleLogin)
	m.HandleFunc("POST /v1/auth/magic", s.handleMagic)
	m.HandleFunc("POST /v1/auth/magic/consume", s.handleMagicConsume)
	m.HandleFunc("POST /v1/auth/2fa/login", s.handleLogin2FA)
	m.HandleFunc("POST /v1/auth/refresh", s.handleRefresh)
	m.HandleFunc("POST /v1/auth/logout", s.handleLogout)
	m.HandleFunc("POST /v1/limit-feedback", s.handlePersonLimitFeedback)
	m.HandleFunc("POST /v1/auth/logout-all", s.handleLogoutAll)
	m.HandleFunc("GET /v1/auth/me", s.handleMe)
	m.HandleFunc("GET /v1/auth/sessions", s.handleSessions)
	m.HandleFunc("DELETE /v1/auth/sessions/{id}", s.handleRevokeSession)
	m.HandleFunc("POST /v1/auth/2fa/setup", s.handle2FASetup)
	m.HandleFunc("POST /v1/auth/2fa/confirm", s.handle2FAConfirm)
	m.HandleFunc("POST /v1/auth/2fa/disable", s.handle2FADisable)
	m.HandleFunc("POST /v1/auth/password", s.handleSetPassword)
	m.HandleFunc("PATCH /v1/auth/profile", s.handleProfile)
	s.accountRoutes()
	s.clientRoutes()
	s.signedDocumentRoutes()

	m.HandleFunc("GET /v1/businesses", s.handleListBusinesses)
	m.HandleFunc("POST /v1/businesses", s.handleCreateBusiness)
	m.HandleFunc("GET /v1/businesses/{id}", s.handleGetBusiness)
	m.HandleFunc("GET /v1/businesses/{id}/handle-check", s.handleCheckBusinessHandle)
	m.HandleFunc("GET /v1/businesses/{id}/summary", s.handleBusinessSummary)
	m.HandleFunc("PATCH /v1/businesses/{id}", s.handlePatchBusiness)
	m.HandleFunc("GET /v1/businesses/{id}/members", s.handleListMembers)
	m.HandleFunc("POST /v1/businesses/{id}/invites", s.handleInvite)
	m.HandleFunc("POST /v1/invites/{token}/accept", s.handleAcceptInvite)
	m.HandleFunc("POST /v1/businesses/{id}/members/{uid}/pause", s.handlePause)
	m.HandleFunc("POST /v1/businesses/{id}/members/{uid}/remove", s.handleRemove)
	m.HandleFunc("PATCH /v1/businesses/{id}/members/{uid}", s.handlePatchMember)
	m.HandleFunc("POST /v1/businesses/{id}/members/{uid}/specimen/enable", s.handleEnableSpecimen)
	m.HandleFunc("POST /v1/businesses/{id}/members/{uid}/specimen/disable", s.handleDisableSpecimen)
	m.HandleFunc("POST /v1/businesses/{id}/specimen", s.handleCaptureSpecimen)
	m.HandleFunc("GET /v1/businesses/{id}/specimen", s.handleGetSpecimen)
	m.HandleFunc("GET /v1/businesses/{id}/specimen/history", s.handleSpecimenHistory)
	m.HandleFunc("POST /v1/businesses/{id}/specimen/swap", s.handleSwapSpecimen)
	m.HandleFunc("GET /v1/businesses/{id}/specimen/copy-sources", s.handleSpecimenCopySources)
	m.HandleFunc("POST /v1/businesses/{id}/specimen/copy", s.handleCopySpecimen)
	m.HandleFunc("GET /v1/businesses/{id}/title-matcher", s.handleMatcher)
	m.HandleFunc("POST /v1/businesses/{id}/title-matcher/resolve", s.handleResolve)
	m.HandleFunc("GET /v1/businesses/{id}/alerts", s.handleAlerts)

	m.HandleFunc("GET /v1/businesses/{id}/templates", s.handleListTemplates)
	m.HandleFunc("POST /v1/businesses/{id}/templates", s.handleSaveTemplate)
	m.HandleFunc("POST /v1/businesses/{id}/templates/helper", s.handleTemplateHelper)
	m.HandleFunc("POST /v1/businesses/{id}/templates/import", s.handleTemplateImport)
	m.HandleFunc("POST /v1/businesses/{id}/templates/import/uploads", s.handleStartImportUpload)
	m.HandleFunc("PUT /v1/businesses/{id}/templates/import/uploads/{uploadId}/chunks/{index}", s.handlePutImportChunk)
	m.HandleFunc("POST /v1/businesses/{id}/templates/import/uploads/{uploadId}/complete", s.handleCompleteImportUpload)
	m.HandleFunc("DELETE /v1/businesses/{id}/templates/import/uploads/{uploadId}", s.handleDeleteImportUpload)
	m.HandleFunc("GET /v1/businesses/{id}/templates/{tid}", s.handleGetTemplate)
	m.HandleFunc("PUT /v1/businesses/{id}/templates/{tid}", s.handleSaveTemplate)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/archive", s.handleArchiveTemplate)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/publish", s.handlePublishTemplate)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/unpublish", s.handleUnpublishTemplate)
	m.HandleFunc("PATCH /v1/businesses/{id}/templates/{tid}/permalink", s.handleUpdateTemplatePermalink)
	m.HandleFunc("GET /v1/businesses/{id}/templates/{tid}/handle-check", s.handleCheckTemplateHandle)
	m.HandleFunc("GET /v1/businesses/{id}/templates/{tid}/preview", s.handlePreviewTemplate)
	m.HandleFunc("GET /v1/businesses/{id}/templates/{tid}/preview-link", s.handleGetTemplatePreviewLink)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/preview-link", s.handleCreateTemplatePreviewLink)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/preview-link/off", s.handleTurnOffTemplatePreviewLink)
	m.HandleFunc("DELETE /v1/businesses/{id}/templates/{tid}/preview-link", s.handleTurnOffTemplatePreviewLink)
	m.HandleFunc("GET /v1/businesses/{id}/templates/{tid}/versions", s.handleListTemplateVersions)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/versions", s.handleSaveTemplateVersion)
	m.HandleFunc("GET /v1/businesses/{id}/templates/{tid}/versions/{ver}", s.handleGetTemplateVersion)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/versions/{ver}/restore", s.handleRestoreTemplateVersion)
	m.HandleFunc("GET /v1/businesses/{id}/templates/{tid}/comments", s.handleListTemplateComments)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/comments", s.handleCreateTemplateComment)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/comments/{cid}/replies", s.handleReplyTemplateComment)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/comments/{cid}/resolve", s.handleResolveTemplateComment)
	m.HandleFunc("POST /v1/businesses/{id}/templates/{tid}/comments/{cid}/decision", s.handleDecideTemplateSuggestion)
	m.HandleFunc("GET /v1/businesses/{id}/templates/{tid}/audit", s.handleListTemplateAudit)

	m.HandleFunc("GET /v1/businesses/{id}/packages", s.handleListPackages)
	m.HandleFunc("POST /v1/businesses/{id}/packages", s.handleDraftPackage)
	m.HandleFunc("GET /v1/businesses/{id}/packages/{pid}", s.handleGetPackage)
	m.HandleFunc("PATCH /v1/businesses/{id}/packages/{pid}", s.handleUpdateDraftPackage)
	m.HandleFunc("PATCH /v1/businesses/{id}/packages/{pid}/fields", s.handleUpdateDraftFields)
	m.HandleFunc("POST /v1/businesses/{id}/packages/{pid}/send", s.handleSendPackage)
	m.HandleFunc("GET /v1/businesses/{id}/packages/{pid}/duplicate", s.handleDuplicatePreview)
	m.HandleFunc("POST /v1/businesses/{id}/packages/{pid}/duplicate", s.handleDuplicatePackage)
	m.HandleFunc("GET /v1/businesses/{id}/packages/{pid}/duplicate-check", s.handleGetDuplicateCheck)
	m.HandleFunc("POST /v1/businesses/{id}/packages/{pid}/duplicate-check", s.handleConfirmDuplicateCheck)
	m.HandleFunc("POST /v1/businesses/{id}/packages/{pid}/countersign", s.handleCountersign)
	m.HandleFunc("POST /v1/businesses/{id}/packages/{pid}/decline", s.handleDecline)
	m.HandleFunc("GET /v1/businesses/{id}/packages/{pid}/pdf", s.handleDownloadPDF)
	m.HandleFunc("GET /v1/businesses/{id}/packages/{pid}/documents", s.handleListPackageDocuments)
	m.HandleFunc("GET /v1/businesses/{id}/packages/{pid}/documents/{n}/pdf", s.handleDownloadDocumentPDF)
	m.HandleFunc("GET /v1/businesses/{id}/packages/{pid}/documents.zip", s.handleDownloadDocumentsZip)
	m.HandleFunc("GET /v1/businesses/{id}/packages/{pid}/audit", s.handlePackageAudit)
	m.HandleFunc("GET /v1/businesses/{id}/packages/{pid}/review", s.handlePackageReview)
	m.HandleFunc("POST /v1/businesses/{id}/packages/{pid}/delete", s.handleDeletePackage)
	m.HandleFunc("POST /v1/businesses/{id}/packages/{pid}/restore", s.handleRestorePackage)
	m.HandleFunc("GET /v1/businesses/{id}/trash", s.handleTrash)

	m.HandleFunc("GET /v1/sign/{code}", s.handlePublicSign)
	m.HandleFunc("GET /v1/sign/{code}/document.pdf", s.handlePublicDocumentPDF)
	m.HandleFunc("GET /v1/sign/{code}/documents/{n}/pdf", s.handlePublicDocumentPDFByIndex)
	m.HandleFunc("GET /v1/sign/{code}/documents.zip", s.handlePublicDocumentsZip)
	m.HandleFunc("POST /v1/sign/{code}/consent", s.handlePublicConsent)
	m.HandleFunc("POST /v1/sign/{code}/fields", s.handlePublicField)
	m.HandleFunc("POST /v1/sign/{code}/marks", s.handlePublicMark)
	m.HandleFunc("POST /v1/sign/{code}/marks/all", s.handlePublicMarkAll)
	m.HandleFunc("POST /v1/sign/{code}/complete", s.handlePublicComplete)
	m.HandleFunc("POST /v1/sign/{code}/decline", s.handlePublicDecline)
	m.HandleFunc("GET /v1/sign/{code}/preview", s.handleOGPreview)
	m.HandleFunc("GET /v1/template-previews/{token}", s.handlePublicTemplatePreview)
	m.HandleFunc("GET /v1/template-previews/{token}/comments", s.handlePreviewListComments)
	m.HandleFunc("POST /v1/template-previews/{token}/comments", s.handlePreviewCreateComment)
	m.HandleFunc("POST /v1/template-previews/{token}/comments/{cid}/replies", s.handlePreviewReplyComment)

	m.HandleFunc("GET /v1/businesses/{id}/apikeys", s.handleListKeys)
	m.HandleFunc("POST /v1/businesses/{id}/apikeys", s.handleCreateKey)
	m.HandleFunc("POST /v1/businesses/{id}/apikeys/{kid}/revoke", s.handleRevokeKey)
	m.HandleFunc("POST /v1/businesses/{id}/apikeys/{kid}/reactivate", s.handleReactivateKey)
	m.HandleFunc("DELETE /v1/businesses/{id}/apikeys/{kid}", s.handleDeleteKey)
	m.HandleFunc("PATCH /v1/businesses/{id}/apikeys/{kid}", s.handleRenameKey)
	m.HandleFunc("GET /v1/businesses/{id}/webhooks", s.handleListWebhooks)
	m.HandleFunc("POST /v1/businesses/{id}/webhooks", s.handleCreateWebhook)

	m.HandleFunc("POST /v1/seal/hash", s.handleSealHash)
	s.pictureRoutes()
	s.securityRoutes()

	m.HandleFunc("GET /v1/ask", s.handleAskStatus)
	m.HandleFunc("POST /v1/ask", s.handleAsk)
	m.HandleFunc("POST /v1/ask/feedback", s.handleAskFeedback)
	m.HandleFunc("POST /v1/ask/guide-event", s.handleAskGuideEvent)
}

func (s *Server) withSecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; frame-ancestors 'none'")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if !strings.HasPrefix(r.URL.Path, "/v1/sign/") && r.URL.Path != "/v1/hooks/respond" && r.URL.Path != "/v1/internal/library/seed" && r.URL.Path != "/v1/internal/library/merge" && r.URL.Path != "/v1/public/lib/ask" && r.URL.Path != "/v1/internal/whatsapp-inbox/import" && r.URL.Path != "/v1/internal/whatsapp-inbox/names" && r.URL.Path != "/v1/internal/whatsapp-inbox/routine-test" && r.Header.Get("Authorization") == "" {
				if err := s.checkCSRF(r); err != nil {
					writeErr(w, 403, err.Error())
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) checkCSRF(r *http.Request) error {
	if r.Header.Get("Authorization") != "" {
		return nil
	}
	cookie := auth.CookieValue(r, auth.CookieCSRF, s.Cfg.CookieSecure)
	header := r.Header.Get("X-CSRF-Token")
	if cookie == "" || header == "" || cookie != header {
		return errString("CSRF check failed")
	}
	origin := r.Header.Get("Origin")
	if origin != "" && s.Cfg.PublicOrigin != "" && origin != s.Cfg.PublicOrigin && !s.Cfg.LocalMode {
		return errString("origin check failed")
	}
	return nil
}

type errString string

func (e errString) Error() string { return string(e) }

func (s *Server) handleCSRF(w http.ResponseWriter, r *http.Request) {
	tok, _ := crypto.RandomHex(16)
	authCookie := &http.Cookie{Name: cookieName(auth.CookieCSRF, s.Cfg.CookieSecure), Value: tok, Path: "/", Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode}
	http.SetCookie(w, authCookie)
	writeJSON(w, 200, map[string]string{"csrf": tok})
}

func cookieName(name string, secure bool) string {
	if !secure {
		return strings.TrimPrefix(name, "__Host-")
	}
	return name
}

type ctxKey int

const (
	ctxUser ctxKey = iota
	ctxSess
	ctxAPIKey
)

// withRequestCache lets repeated DynamoDB reads of the same item within one
// request share the first read. Any write in the request clears it.
func (s *Server) withRequestCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(store.WithRequestCache(r.Context())))
	})
}

// withSessionRenewal keeps a signed-in browser signed in. On every request
// that carries the refresh cookie it checks the session and, when the
// session is still valid, writes the refresh cookie again with a fresh
// 400-day life. When the access cookie is missing or older than 15 minutes
// it issues a new access token without changing the refresh token, and
// passes that access token to the handler, so the person never sees the
// sign-in page because an access token ran out.
//
// Sessions that are revoked, blocked (account disabled, or signed out by a
// password change or re-enable) or unknown are left alone for the handler.
func (s *Server) withSessionRenewal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			next.ServeHTTP(w, r)
			return
		}
		refresh := auth.CookieValue(r, auth.CookieRefresh, s.Cfg.CookieSecure)
		if refresh == "" {
			next.ServeHTTP(w, r)
			return
		}
		access := auth.CookieValue(r, auth.CookieAccess, s.Cfg.CookieSecure)
		sess, newAccess, cookieRefresh, rotated, err := s.Auth.Renew(r.Context(), refresh, access)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		if blocked, berr := s.Account.SessionBlocked(r.Context(), sess.UserID, sess); berr != nil || blocked {
			next.ServeHTTP(w, r)
			return
		}
		out := auth.Tokens{Refresh: cookieRefresh, Session: sess}
		if rotated {
			out.Access = newAccess
			r = withCookieValue(r, cookieName(auth.CookieAccess, s.Cfg.CookieSecure), newAccess)
		}
		if csrf := auth.CookieValue(r, auth.CookieCSRF, s.Cfg.CookieSecure); csrf != "" {
			out.CSRF = csrf
		}
		auth.SetSessionCookies(w, out, s.Cfg.CookieSecure, !sess.Pending2FA)
		// POST /v1/auth/refresh must see the token the browser sent, so that
		// presenting an already replaced token is still detected as reuse.
		if cookieRefresh != refresh && r.URL.Path != "/v1/auth/refresh" {
			r = withCookieValue(r, cookieName(auth.CookieRefresh, s.Cfg.CookieSecure), cookieRefresh)
		}
		next.ServeHTTP(w, r)
	})
}

// withCookieValue returns a copy of r whose Cookie header carries name=value
// in place of any earlier cookie with that name.
func withCookieValue(r *http.Request, name, value string) *http.Request {
	clone := r.Clone(r.Context())
	var kept []string
	for _, c := range r.Cookies() {
		if c.Name == name || c.Name == strings.TrimPrefix(name, "__Host-") || "__Host-"+c.Name == name {
			continue
		}
		kept = append(kept, c.Name+"="+c.Value)
	}
	kept = append(kept, name+"="+value)
	clone.Header.Set("Cookie", strings.Join(kept, "; "))
	return clone
}

type storageErr struct {
	err error
}

func (e storageErr) Error() string { return e.err.Error() }
func (e storageErr) Unwrap() error { return e.err }

func writeStorageErr(w http.ResponseWriter, err error) {
	log.Printf("storage error: %v", err)
	w.Header().Set("Retry-After", "1")
	writeErr(w, 503, "temporary storage error; please try again")
}

// writeOpErr answers a failed operation: 503 with Retry-After when storage
// failed, otherwise the given client error status.
func writeOpErr(w http.ResponseWriter, status int, err error) {
	if store.IsUnavailable(err) {
		writeStorageErr(w, err)
		return
	}
	if writePlanLimit(w, err) {
		return
	}
	writeErr(w, status, err.Error())
}

func writePlanLimit(w http.ResponseWriter, err error) bool {
	var le *limits.Error
	if errors.As(err, &le) {
		writeErrCode(w, 400, le.Code, le.Msg)
		return true
	}
	return false
}

func writeAuthSendLimit(w http.ResponseWriter, err error) bool {
	var ae *limits.AuthSendError
	if errors.As(err, &ae) {
		w.Header().Set("Retry-After", limits.RetryAfterSeconds(ae.RetryAfter))
		writeErrCode(w, 429, "auth_send_limit", ae.Msg)
		return true
	}
	if store.IsUnavailable(err) {
		writeStorageErr(w, err)
		return true
	}
	return false
}

func (s *Server) peekAuthSend(w http.ResponseWriter, r *http.Request, channel, recipient, accountID string) bool {
	if err := limits.PeekAuthSend(r.Context(), s.Store, clientIP(r), channel, recipient, accountID); err != nil {
		if writeAuthSendLimit(w, err) {
			return false
		}
		writeErr(w, 400, err.Error())
		return false
	}
	return true
}

func (s *Server) guardAuthSend(w http.ResponseWriter, r *http.Request, recipient, accountID string) bool {
	if err := limits.CheckAuthSend(r.Context(), s.Store, clientIP(r), recipient, accountID); err != nil {
		if writeAuthSendLimit(w, err) {
			return false
		}
		writeErr(w, 400, err.Error())
		return false
	}
	return true
}

// writeLookupErr answers a failed record lookup: the given status only when
// the record is missing, 503 when storage failed.
func writeLookupErr(w http.ResponseWriter, err error, status int, msg string) {
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, status, msg)
		return
	}
	writeStorageErr(w, err)
}

// rateLimited answers a failed rate counter: 429 when the limit is passed,
// 503 when the counter could not be read or written.
func rateLimited(w http.ResponseWriter, err error, retryAfter, msg string) {
	if !errors.Is(err, store.ErrConflict) {
		writeStorageErr(w, err)
		return
	}
	if retryAfter != "" {
		w.Header().Set("Retry-After", retryAfter)
	}
	writeErr(w, 429, msg)
}

// authFailure marks a storage failure from session checks so it is answered
// with 503 instead of 401.
func authFailure(err error) error {
	if store.IsUnavailable(err) {
		return storageErr{err: err}
	}
	return err
}

type apiRateError struct{ msg string }

func (e apiRateError) Error() string { return e.msg }

type atomicWindowCounter interface {
	IncrWindowCounter(ctx context.Context, key string, expiresAt time.Time, limit int) (int, error)
}

func (s *Server) takeAPIKeyCall(r *http.Request, k store.APIKey) error {
	// Today every business shares the default 200/min cap, so avoid an extra
	// GetBusiness read on every API request. When per-business overrides are
	// added, read or cache them here.
	maxPerMin := limits.Defaults().APICallsPerMinute
	var err error
	if ac, ok := s.Store.(atomicWindowCounter); ok {
		now := time.Now().UTC()
		bucket := now.Format("200601021504")
		_, err = ac.IncrWindowCounter(r.Context(), "api:"+k.BusinessID+":"+bucket, now.Add(2*time.Minute), maxPerMin)
	} else {
		_, err = s.Store.IncrRate(r.Context(), "api:"+k.BusinessID, time.Minute, maxPerMin)
	}
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrConflict) {
		return apiRateError{msg: limits.ErrAPIRate(maxPerMin).Error()}
	}
	return storageErr{err: err}
}

func (s *Server) current(r *http.Request) (store.User, store.Session, *store.APIKey, error) {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		raw := strings.TrimPrefix(h, "Bearer ")
		raw = strings.TrimPrefix(raw, "sk_")
		k, err := s.Store.GetAPIKeyByHash(r.Context(), crypto.SHA256Hex(raw))
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return store.User{}, store.Session{}, nil, errString("invalid API key")
			}
			return store.User{}, store.Session{}, nil, storageErr{err: err}
		}
		if k.Revoked {
			return store.User{}, store.Session{}, nil, errString("invalid API key")
		}
		u, err := s.Store.GetUser(r.Context(), k.UserID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return store.User{}, store.Session{}, nil, errString("invalid API key")
			}
			return store.User{}, store.Session{}, nil, storageErr{err: err}
		}
		blocked, berr := s.Account.IsDisabled(r.Context(), u.ID)
		if berr != nil {
			return store.User{}, store.Session{}, nil, storageErr{err: berr}
		}
		if blocked {
			return store.User{}, store.Session{}, nil, errString("invalid API key")
		}
		if err := s.takeAPIKeyCall(r, k); err != nil {
			return store.User{}, store.Session{}, nil, err
		}
		markKeyUsed(r, &k)
		return u, store.Session{}, &k, nil
	}
	access := auth.CookieValue(r, auth.CookieAccess, s.Cfg.CookieSecure)
	u, sess, err := s.Auth.UserFromAccess(r.Context(), access)
	if err != nil {
		refresh := auth.CookieValue(r, auth.CookieRefresh, s.Cfg.CookieSecure)
		if refresh == "" || store.IsUnavailable(err) {
			return store.User{}, store.Session{}, nil, authFailure(err)
		}
		// Renew without replacing the refresh token, so a repeat can never
		// look like token theft. The renewal middleware normally does this
		// first and writes the new access cookie.
		rs, _, _, _, rerr := s.Auth.Renew(r.Context(), refresh, "")
		if rerr != nil {
			return store.User{}, store.Session{}, nil, authFailure(rerr)
		}
		u, err = s.Store.GetUser(r.Context(), rs.UserID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return u, rs, nil, err
			}
			return store.User{}, store.Session{}, nil, storageErr{err: err}
		}
		sess = rs
	}
	blocked, berr := s.Account.SessionBlocked(r.Context(), u.ID, sess)
	if berr != nil {
		return store.User{}, store.Session{}, nil, storageErr{err: berr}
	}
	if blocked {
		return store.User{}, store.Session{}, nil, errString("not signed in")
	}
	return u, sess, nil, nil
}

// requireUserAllowPending2FA loads the signed-in browser user. By default it
// refuses API keys with 403 session_required, so personal account and session
// routes, and any new route that uses requireUser, never act as the key owner.
// Only business routes (memberOf) and GET /v1/businesses opt in to keys with
// requireUserOrKey, and they limit a key to its own business.
func (s *Server) requireUserAllowPending2FA(w http.ResponseWriter, r *http.Request) (store.User, store.Session, *store.APIKey, bool) {
	u, sess, key, ok := s.requireUserOrKey(w, r)
	if !ok {
		return u, sess, key, false
	}
	if key != nil {
		writeErrCode(w, 403, "session_required", "this needs a signed-in session on the Signing.co.za website, not an API key")
		return store.User{}, store.Session{}, nil, false
	}
	return u, sess, nil, true
}

// requireUserOrKey is like requireUserAllowPending2FA but also accepts an API
// key. Callers must keep the key inside its own business.
func (s *Server) requireUserOrKey(w http.ResponseWriter, r *http.Request) (store.User, store.Session, *store.APIKey, bool) {
	u, sess, key, err := s.current(r)
	if err != nil {
		var se storageErr
		if errors.As(err, &se) {
			writeStorageErr(w, se.err)
			return store.User{}, store.Session{}, nil, false
		}
		var rl apiRateError
		if errors.As(err, &rl) {
			w.Header().Set("Retry-After", "60")
			writeErrCode(w, 429, "api_rate_limit", rl.Error())
			return store.User{}, store.Session{}, nil, false
		}
		writeErr(w, 401, "sign in to continue")
		return store.User{}, store.Session{}, nil, false
	}
	if key == nil && !sess.Pending2FA {
		markSeen(r, u.ID)
	}
	return u, sess, key, true
}

func (s *Server) requireUser(w http.ResponseWriter, r *http.Request, verified bool) (store.User, store.Session, *store.APIKey, bool) {
	u, sess, key, ok := s.requireUserAllowPending2FA(w, r)
	if !ok {
		return store.User{}, store.Session{}, nil, false
	}
	return s.checkSessionGates(w, u, sess, key, verified)
}

func (s *Server) checkSessionGates(w http.ResponseWriter, u store.User, sess store.Session, key *store.APIKey, verified bool) (store.User, store.Session, *store.APIKey, bool) {
	if key == nil && sess.Pending2FA {
		writeErrCode(w, 403, "2fa_pending", "enter your authenticator code")
		return store.User{}, store.Session{}, nil, false
	}
	if key == nil && verified {
		if err := auth.DashboardAllowed(u, sess); err != nil {
			writeErr(w, 403, err.Error())
			return store.User{}, store.Session{}, nil, false
		}
	}
	return u, sess, key, true
}

func (s *Server) memberOf(w http.ResponseWriter, r *http.Request, businessID string) (store.User, store.Member, store.Business, bool) {
	u, sess, key, ok := s.requireUserOrKey(w, r)
	if ok && key == nil {
		u, sess, key, ok = s.checkSessionGates(w, u, sess, key, true)
	}
	if !ok {
		return store.User{}, store.Member{}, store.Business{}, false
	}
	if key != nil && key.BusinessID != businessID {
		writeErr(w, 403, "this API key is scoped to another business")
		return store.User{}, store.Member{}, store.Business{}, false
	}
	m, b, err := s.Business.Accessible(r.Context(), u, businessID)
	if err != nil {
		writeBizErr(w, 403, err)
		return store.User{}, store.Member{}, store.Business{}, false
	}
	if key != nil {
		if business.Needs2FA(key.Role, m.SpecimenEnabled, b.Require2FAAll) && !u.TOTPEnabled {
			writeErrCode(w, 403, "2fa_required", "enable 2FA to access this business")
			return store.User{}, store.Member{}, store.Business{}, false
		}
		m.Role = key.Role
		m.Title = key.Title
	}
	return u, m, b, true
}

func clientIP(r *http.Request) string {
	if x := r.Header.Get("X-Forwarded-For"); x != "" {
		return strings.TrimSpace(strings.Split(x, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func readJSON(r *http.Request, dest any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(dest)
}

func jsonDecodeLimit(r *http.Request, dest any, n int64) error {
	return json.NewDecoder(io.LimitReader(r.Body, n)).Decode(dest)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeErrCode(w http.ResponseWriter, status int, code, msg string) {
	out := map[string]string{"error": msg}
	if code != "" {
		out["code"] = code
	}
	writeJSON(w, status, out)
}

func writeBizErr(w http.ResponseWriter, status int, err error) {
	if store.IsUnavailable(err) {
		writeStorageErr(w, err)
		return
	}
	if errors.Is(err, business.Err2FARequired) {
		writeErrCode(w, status, "2fa_required", err.Error())
		return
	}
	if writePlanLimit(w, err) {
		return
	}
	writeErr(w, status, err.Error())
}

func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, u store.User) {
	s.issueSessionWith(w, r, u, nil)
}

func (s *Server) issueSessionWith(w http.ResponseWriter, r *http.Request, u store.User, extra map[string]any) {
	s.issueSessionMethod(w, r, u, extra, "")
}

// deviceContext reads the browser's random device id cookie, if the website set one.
func deviceContext(r *http.Request) context.Context {
	if c, err := r.Cookie(auth.DeviceCookie); err == nil && auth.ValidDeviceID(c.Value) {
		return auth.WithDeviceID(r.Context(), c.Value)
	}
	return r.Context()
}

// previousSessionID returns the session this browser still holds, if any.
func (s *Server) previousSessionID(r *http.Request, userID string) string {
	if access := auth.CookieValue(r, auth.CookieAccess, s.Cfg.CookieSecure); access != "" {
		if _, sess, err := s.Auth.UserFromAccess(r.Context(), access); sess.ID != "" && sess.UserID == userID && !sess.Revoked {
			_ = err
			return sess.ID
		}
	}
	if refresh := auth.CookieValue(r, auth.CookieRefresh, s.Cfg.CookieSecure); refresh != "" {
		if sess, err := s.Store.GetSessionByRefreshHash(r.Context(), crypto.SHA256Hex(refresh)); err == nil && sess.UserID == userID && !sess.Revoked {
			return sess.ID
		}
	}
	return ""
}

// replaceEarlierBrowserSessions ends this browser's earlier sessions once the new sign-in is complete.
func (s *Server) replaceEarlierBrowserSessions(r *http.Request, sess store.Session, prevID string) {
	if _, err := s.Auth.ReplaceEarlierSessions(r.Context(), sess, prevID); err != nil {
		log.Printf("could not end earlier sessions of this browser: %v", err)
	}
}

func (s *Server) issueSessionMethod(w http.ResponseWriter, r *http.Request, u store.User, extra map[string]any, method string) {
	pending := u.TOTPEnabled
	prevID := s.previousSessionID(r, u.ID)
	ctx := deviceContext(r)
	if pending {
		ctx = auth.WithReplaces(ctx, prevID)
	}
	tok, err := s.Auth.CreateSessionWithMethod(ctx, u, clientIP(r), r.UserAgent(), pending, method)
	if err != nil {
		writeErr(w, 500, "could not start a session")
		return
	}
	auth.SetAuthCookies(w, tok, s.Cfg.CookieSecure)
	s.replaceEarlierBrowserSessions(r, tok.Session, prevID)
	out := map[string]any{
		"user": publicUser(u), "pending2fa": pending, "needsVerification": !u.FullyVerified(), "csrf": tok.CSRF,
	}
	for k, v := range extra {
		out[k] = v
	}
	writeJSON(w, 200, out)
}

func publicUser(u store.User) map[string]any {
	return map[string]any{
		"id": u.ID, "fullName": u.FullName, "email": u.Email, "phone": u.Phone,
		"emailVerified": u.EmailVerified, "phoneVerified": u.PhoneVerified, "totpEnabled": u.TOTPEnabled,
	}
}

func (s *Server) handleSignupGate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if err := s.Auth.CheckSignupCode(r.Context(), clientIP(r), in.Code); err != nil {
		writeOpErr(w, 403, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	var in auth.SignupInput
	var raw struct {
		FullName    string `json:"fullName"`
		Email       string `json:"email"`
		CountryCode string `json:"countryCode"`
		LocalNumber string `json:"localNumber"`
		Password    string `json:"password"`
	}
	if err := readJSON(r, &raw); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	in = auth.SignupInput{FullName: raw.FullName, Email: raw.Email, CountryCode: raw.CountryCode, LocalNumber: raw.LocalNumber, Password: raw.Password}
	u, err := s.Auth.StartSignup(r.Context(), in)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	if blocked, berr := s.Account.IsDisabled(r.Context(), u.ID); berr != nil {
		writeStorageErr(w, berr)
		return
	} else if blocked {
		writeErr(w, 400, "an account with this email already exists")
		return
	}
	var emailErr, waErr error
	ip := clientIP(r)
	if err := limits.PeekAuthSend(r.Context(), s.Store, ip, "email", u.Email, u.ID); err != nil {
		emailErr = err
	} else {
		emailErr = s.Auth.SendEmailOTP(r.Context(), u.Email)
		if emailErr == nil {
			limits.RecordAuthSend(r.Context(), s.Store, ip, "email", u.Email, u.ID)
		}
	}
	if err := limits.PeekAuthSend(r.Context(), s.Store, ip, "whatsapp", u.Phone, u.ID); err != nil {
		waErr = err
	} else {
		waErr = s.Auth.SendWhatsAppOTP(r.Context(), u.Phone)
		if waErr == nil {
			limits.RecordAuthSend(r.Context(), s.Store, ip, "whatsapp", u.Phone, u.ID)
		}
	}
	if emailErr != nil {
		log.Printf("signup email otp send failed for user %s: %v", u.ID, emailErr)
	}
	if waErr != nil {
		log.Printf("signup whatsapp otp send failed for user %s: %v", u.ID, waErr)
	}
	extra := map[string]any{
		"emailSent":     emailErr == nil,
		"whatsappSent":  waErr == nil,
		"whatsappError": whatsappErrorText(waErr),
	}
	var emailLimitErr *limits.AuthSendError
	if errors.As(emailErr, &emailLimitErr) {
		extra["emailError"] = emailLimitErr.Error()
	}
	s.issueSessionMethod(w, r, u, extra, auth.SignInSignup)
}

func whatsappErrorText(err error) string {
	if err == nil {
		return ""
	}
	var ae *limits.AuthSendError
	if errors.As(err, &ae) {
		return ae.Error()
	}
	return notify.UserMessage(err)
}

func (s *Server) handleSendEmailOTP(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, false)
	if !ok {
		return
	}
	if !s.peekAuthSend(w, r, "email", u.Email, u.ID) {
		return
	}
	if err := s.Auth.SendEmailOTP(r.Context(), u.Email); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	limits.RecordAuthSend(r.Context(), s.Store, clientIP(r), "email", u.Email, u.ID)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleVerifyEmailOTP(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, false)
	if !ok {
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if err := s.Auth.VerifyOTP(r.Context(), "email", u.Email, in.Code); err != nil {
		writeOpErr(w, 400, err)
		return
	}
	u, err := s.Auth.MarkEmailVerified(r.Context(), u.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"user": publicUser(u)})
}

func (s *Server) handleSendWhatsAppOTP(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, false)
	if !ok {
		return
	}
	var in struct {
		CountryCode string `json:"countryCode"`
		LocalNumber string `json:"localNumber"`
	}
	_ = readJSON(r, &in)
	phone := u.Phone
	if in.LocalNumber != "" {
		p, err := validate.PhoneE164(in.CountryCode, in.LocalNumber)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		phone = p
	}
	if !s.peekAuthSend(w, r, "whatsapp", phone, u.ID) {
		return
	}
	// Send first; only store a corrected number once WhatsApp accepted the code,
	// so a failed delivery to a mistyped number does not replace the saved one.
	otpCtx := r.Context()
	if store.KnownContactName(u.FullName) != "" {
		otpCtx = notify.WithContactName(otpCtx, phone, store.KnownContactName(u.FullName))
	}
	if err := s.Auth.SendWhatsAppOTP(otpCtx, phone); err != nil {
		log.Printf("whatsapp otp resend failed for user %s: %v", u.ID, err)
		writeJSON(w, 502, map[string]any{"error": notify.UserMessage(err), "whatsappSent": false, "phone": u.Phone})
		return
	}
	limits.RecordAuthSend(r.Context(), s.Store, clientIP(r), "whatsapp", phone, u.ID)
	if phone != u.Phone {
		u.Phone = phone
		u.PhoneVerified = false
		if err := s.Store.PutUser(r.Context(), u); err != nil {
			writeErr(w, 500, "could not save the new phone number")
			return
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "whatsappSent": true, "phone": phone, "user": publicUser(u)})
}

func (s *Server) handleVerifyWhatsAppOTP(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, false)
	if !ok {
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if err := s.Auth.VerifyOTP(r.Context(), "whatsapp", u.Phone, in.Code); err != nil {
		writeOpErr(w, 400, err)
		return
	}
	u, err := s.Auth.MarkPhoneVerified(r.Context(), u.ID, u.Phone)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.syncWhatsAppContactName(r.Context(), u.Phone)
	writeJSON(w, 200, map[string]any{"user": publicUser(u)})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	u, err := s.Auth.LoginPassword(r.Context(), in.Email, in.Password)
	if err != nil {
		writeOpErr(w, 401, err)
		return
	}
	if blocked, berr := s.Account.IsDisabled(r.Context(), u.ID); berr != nil {
		writeStorageErr(w, berr)
		return
	} else if blocked {
		s.disabledLoginResponse(w, r, u)
		return
	}
	s.issueSessionMethod(w, r, u, nil, auth.SignInPassword)
}

func (s *Server) handleMagic(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	accountID := ""
	email, emailOK := validate.Email(in.Email)
	if emailOK == nil {
		u, err := s.Store.GetUserByEmail(r.Context(), email)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeStorageErr(w, err)
			return
		}
		if err == nil {
			accountID = u.ID
		}
		if !s.guardAuthSend(w, r, email, accountID) {
			return
		}
		if err == nil {
			blocked, berr := s.Account.IsDisabled(r.Context(), u.ID)
			if berr != nil {
				writeStorageErr(w, berr)
				return
			}
			if blocked {
				// Same response as always. The owner gets a re-enable link instead of a sign-in link.
				s.Account.SendReenableLink(r.Context(), email)
				writeJSON(w, 200, map[string]bool{"ok": true})
				return
			}
		}
	} else if !s.guardAuthSend(w, r, strings.ToLower(strings.TrimSpace(in.Email)), "") {
		return
	}
	if err := s.Auth.IssueMagicLink(r.Context(), in.Email, s.Cfg.PublicOrigin); store.IsUnavailable(err) {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleMagicConsume(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	u, err := s.Auth.ConsumeMagic(r.Context(), in.Token)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	if blocked, berr := s.Account.IsDisabled(r.Context(), u.ID); berr != nil {
		writeStorageErr(w, berr)
		return
	} else if blocked {
		// Opening the emailed sign-in link proves control of the inbox, so hand
		// back a re-enable token for the re-enable screen.
		tok, terr := s.Account.IssueReenableToken(r.Context(), u)
		if terr != nil {
			writeErr(w, 500, "could not prepare the link to turn your account back on")
			return
		}
		writeJSON(w, 403, map[string]any{
			"error": "This account is disabled. You can turn it back on.", "code": "account_disabled",
			"reenableToken": tok, "needs2fa": u.TOTPEnabled,
		})
		return
	}
	s.issueSessionMethod(w, r, u, nil, auth.SignInEmailLink)
}

func (s *Server) handleLogin2FA(w http.ResponseWriter, r *http.Request) {
	u, sess, _, ok := s.requireUserAllowPending2FA(w, r)
	if !ok {
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if blocked, berr := s.Account.SessionBlocked(r.Context(), u.ID, sess); berr != nil {
		writeStorageErr(w, berr)
		return
	} else if blocked {
		writeErr(w, 401, "sign in to continue")
		return
	}
	if err := s.Auth.VerifyTOTP(r.Context(), u, in.Code); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.Auth.Complete2FA(r.Context(), sess); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	sess.Pending2FA = false
	s.replaceEarlierBrowserSessions(r, sess, sess.ReplacesID)
	// The sign-in is now complete, so the browser keeps it until logout.
	if refresh := auth.CookieValue(r, auth.CookieRefresh, s.Cfg.CookieSecure); refresh != "" {
		sess.Pending2FA = false
		out := auth.Tokens{Refresh: refresh, CSRF: auth.CookieValue(r, auth.CookieCSRF, s.Cfg.CookieSecure), Session: sess}
		auth.SetSessionCookies(w, out, s.Cfg.CookieSecure, true)
	}
	writeJSON(w, 200, map[string]any{"user": publicUser(u)})
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	refresh := auth.CookieValue(r, auth.CookieRefresh, s.Cfg.CookieSecure)
	if refresh != "" {
		sess, serr := s.Store.GetSessionByRefreshHash(r.Context(), crypto.SHA256Hex(refresh))
		if serr != nil && !errors.Is(serr, store.ErrNotFound) {
			writeStorageErr(w, serr)
			return
		}
		if serr == nil {
			blocked, berr := s.Account.SessionBlocked(r.Context(), sess.UserID, sess)
			if berr != nil {
				writeStorageErr(w, berr)
				return
			}
			if blocked {
				auth.ClearAuthCookies(w, s.Cfg.CookieSecure)
				writeErr(w, 401, "session expired")
				return
			}
		}
	}
	tok, err := s.Auth.Refresh(r.Context(), refresh)
	if store.IsUnavailable(err) {
		// Keep the cookies: the session may be fine once storage answers again.
		writeStorageErr(w, err)
		return
	}
	if err != nil {
		auth.ClearAuthCookies(w, s.Cfg.CookieSecure)
		writeErr(w, 401, err.Error())
		return
	}
	auth.SetAuthCookies(w, tok, s.Cfg.CookieSecure)
	writeJSON(w, 200, map[string]any{"csrf": tok.CSRF})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	_, sess, key, ok := s.requireUserOrKey(w, r)
	if key != nil {
		writeErrCode(w, 403, "session_required", "this needs a signed-in session on the Signing.co.za website, not an API key")
		return
	}
	if ok {
		_ = s.Auth.Logout(r.Context(), sess)
	}
	auth.ClearAuthCookies(w, s.Cfg.CookieSecure)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleLogoutAll(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, false)
	if !ok {
		return
	}
	_ = s.Auth.LogoutAll(r.Context(), u.ID)
	auth.ClearAuthCookies(w, s.Cfg.CookieSecure)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u, sess, _, ok := s.requireUserAllowPending2FA(w, r)
	if !ok {
		return
	}
	var memberships []store.Member
	if !sess.Pending2FA {
		var merr error
		memberships, merr = s.Store.ListMemberships(r.Context(), u.ID)
		if merr != nil {
			writeStorageErr(w, merr)
			return
		}
	}
	out := map[string]any{
		"user": publicUser(u), "pending2fa": sess.Pending2FA, "needsVerification": !u.FullyVerified(),
		"memberships": memberships,
	}
	if !sess.Pending2FA {
		out["hasPassword"] = u.PasswordHash != ""
		out["passwordProof"] = proofNeeded(u, sess, time.Now().UTC())
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	u, current, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	list, err := s.Store.ListSessionsByUser(r.Context(), u.ID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	if list == nil {
		list = []store.Session{}
	}
	views, groups := groupSessions(list, current.ID)
	writeJSON(w, 200, map[string]any{"sessions": views, "groups": groups, "currentSessionId": current.ID})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	sess, err := s.Store.GetSession(r.Context(), r.PathValue("id"))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return
	}
	if err != nil || sess.UserID != u.ID {
		writeErr(w, 404, "session not found")
		return
	}
	_ = s.Auth.Logout(r.Context(), sess)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handle2FASetup(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	secret, url, err := s.Auth.SetupTOTP(r.Context(), u)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"secret": secret, "otpauth": url})
}

func (s *Server) handle2FAConfirm(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	_ = readJSON(r, &in)
	codes, err := s.Auth.ConfirmTOTP(r.Context(), u, in.Code)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"recoveryCodes": codes})
}

func (s *Server) handle2FADisable(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	_ = readJSON(r, &in)
	if err := s.Auth.DisableTOTP(r.Context(), u, in.Code); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleSetPassword(w http.ResponseWriter, r *http.Request) {
	u, sess, key, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	if key != nil {
		writeErrCode(w, 403, "session_required", "use the Signing.co.za website to change your password, not an API key")
		return
	}
	var in struct {
		Password        string `json:"password"`
		CurrentPassword string `json:"currentPassword"`
		Code            string `json:"code"`
		Forgot          bool   `json:"forgot"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if err := validate.Password(in.Password); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if in.Password == "" {
		writeErr(w, 400, "password is required")
		return
	}
	if perr := s.checkProof(r.Context(), "password", u, sess, in.CurrentPassword, in.Code, in.Forgot); perr != nil {
		status := 400
		if perr.code == "too_many_tries" {
			status = 429
		}
		writeErrCode(w, status, perr.code, perr.Error())
		return
	}
	if err := s.Auth.SetPassword(r.Context(), u, in.Password); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ended, err := s.Auth.LogoutOthers(r.Context(), u.ID, sess.ID)
	if err != nil {
		log.Printf("password changed for user %s but other sessions could not all be ended: %v", u.ID, err)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "otherSessionsEnded": ended})
}

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	var in struct {
		FullName string `json:"fullName"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	name, err := validate.FullName(in.FullName)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// Reload so a change made elsewhere since this request started is kept.
	fresh, err := s.Store.GetUser(r.Context(), u.ID)
	if err != nil {
		writeErr(w, 500, "could not save your name, try again")
		return
	}
	now := time.Now().UTC()
	fresh.FullName = name
	fresh.UpdatedAt = now
	if err := s.Store.PutUser(r.Context(), fresh); err != nil {
		writeErr(w, 500, "could not save your name, try again")
		return
	}
	// Each business keeps its own copy of the member's name (Team tab, Specimen,
	// and the name printed for a business signature made later). Bring every copy
	// up to date, including paused or removed memberships. Saving the same name
	// again repairs any copy that an earlier failed save missed.
	members, err := s.Store.ListMemberships(r.Context(), fresh.ID)
	if err != nil {
		writeErr(w, 500, "your name was saved, but not yet in every business. Save again.")
		return
	}
	for _, m := range members {
		if m.Name == name {
			continue
		}
		m.Name = name
		m.UpdatedAt = now
		if err := s.Store.PutMember(r.Context(), m); err != nil {
			writeErr(w, 500, "your name was saved, but not yet in every business. Save again.")
			return
		}
	}
	s.syncWhatsAppContactName(r.Context(), fresh.Phone)
	writeJSON(w, 200, map[string]any{"user": publicUser(fresh)})
}

func (s *Server) handleListBusinesses(w http.ResponseWriter, r *http.Request) {
	u, sess, key, ok := s.requireUserOrKey(w, r)
	if !ok {
		return
	}
	if key == nil {
		if _, _, _, ok = s.checkSessionGates(w, u, sess, nil, true); !ok {
			return
		}
	} else {
		// An API key sees only its own business, and only while it could open it.
		if _, _, _, ok := s.memberOf(w, r, key.BusinessID); !ok {
			return
		}
		b, err := s.Store.GetBusiness(r.Context(), key.BusinessID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeStorageErr(w, err)
			return
		}
		if err != nil {
			writeErr(w, 403, "this API key's business is not available")
			return
		}
		writeJSON(w, 200, map[string]any{"businesses": []store.Business{b}})
		return
	}
	list, err := s.Store.ListBusinessesForUser(r.Context(), u.ID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	if list == nil {
		list = []store.Business{}
	}
	writeJSON(w, 200, map[string]any{"businesses": list})
}

func (s *Server) handleCreateBusiness(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, true)
	if !ok {
		return
	}
	var in business.CreateInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	b, m, err := s.Business.Create(r.Context(), u, in)
	if err != nil {
		writeBizErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"business": b, "member": m})
}

func (s *Server) handleGetBusiness(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	writeJSON(w, 200, map[string]any{"business": b, "member": m})
}

func (s *Server) handlePatchBusiness(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	var patch store.Business
	if err := json.Unmarshal(raw, &patch); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	var rawMap map[string]json.RawMessage
	_ = json.Unmarshal(raw, &rawMap)
	if _, hasHandle := rawMap["handle"]; hasHandle && m.Role == store.RoleAdmin {
		name := patch.Name
		if name == "" {
			name = b.Name
		}
		check := b
		check.Name = name
		next := strings.ToLower(strings.TrimSpace(patch.Handle))
		if next != "" && next != strings.ToLower(b.Handle) {
			if err := s.Business.PrecheckHandle(r.Context(), check, next); err != nil {
				writeErr(w, 400, err.Error())
				return
			}
		}
	}
	out, err := s.Business.Update(r.Context(), m, b, patch)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if _, hasHandle := rawMap["handle"]; hasHandle {
		out, err = s.Business.SetHandle(r.Context(), m, out, patch.Handle)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	writeJSON(w, 200, map[string]any{"business": out})
}

// memberListItem is one row of the team list. It keeps every field a member
// already had and adds two yes/no flags saying whether a signature and
// initials are saved. Image keys, images and links are never included.
type memberListItem struct {
	store.Member
	SpecimenSignatureSaved bool `json:"specimenSignatureSaved"`
	SpecimenInitialsSaved  bool `json:"specimenInitialsSaved"`
	// TwoFactorEnabled says whether the person has turned on 2FA, so an Admin
	// can see before changing a role whether Admin, Manager or Filer would be refused.
	TwoFactorEnabled bool `json:"twoFactorEnabled"`
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request) {
	_, _, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	list, specs, lerr := s.Store.ListMembersWithSpecimens(r.Context(), r.PathValue("id"))
	if lerr != nil {
		writeStorageErr(w, lerr)
		return
	}
	var out []memberListItem
	if list != nil {
		out = make([]memberListItem, 0, len(list))
	}
	for _, m := range list {
		sp := specs[m.UserID]
		item := memberListItem{
			Member:                 m,
			SpecimenSignatureSaved: sp.SignatureKey != "",
			SpecimenInitialsSaved:  sp.InitialsKey != "",
		}
		if usr, err := s.Store.GetUser(r.Context(), m.UserID); err == nil {
			item.TwoFactorEnabled = usr.TOTPEnabled
		} else if !errors.Is(err, store.ErrNotFound) {
			writeStorageErr(w, err)
			return
		}
		out = append(out, item)
	}
	writeJSON(w, 200, map[string]any{"members": out})
}

func (s *Server) handleInvite(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		Email string `json:"email"`
		Name  string `json:"name"`
		Title string `json:"title"`
		Role  string `json:"role"`
	}
	_ = readJSON(r, &in)
	inv, token, err := s.Business.Invite(r.Context(), m, in.Email, in.Name, in.Title, in.Role)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"invite": inv, "token": token})
}

func (s *Server) handleAcceptInvite(w http.ResponseWriter, r *http.Request) {
	u, _, _, ok := s.requireUser(w, r, false)
	if !ok {
		return
	}
	var in struct {
		Title string `json:"title"`
	}
	_ = readJSON(r, &in)
	mem, err := s.Business.AcceptInvite(r.Context(), u, r.PathValue("token"), in.Title)
	if err != nil {
		writeBizErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"member": mem})
}

func (s *Server) targetMember(w http.ResponseWriter, r *http.Request) (store.Member, store.Member, bool) {
	_, actor, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return store.Member{}, store.Member{}, false
	}
	target, err := s.Store.GetMember(r.Context(), r.PathValue("id"), r.PathValue("uid"))
	if err != nil {
		writeLookupErr(w, err, 404, "member not found")
		return store.Member{}, store.Member{}, false
	}
	return actor, target, true
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	actor, target, ok := s.targetMember(w, r)
	if !ok {
		return
	}
	if err := s.Business.Pause(r.Context(), actor, target); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleRemove(w http.ResponseWriter, r *http.Request) {
	actor, target, ok := s.targetMember(w, r)
	if !ok {
		return
	}
	if err := s.Business.Remove(r.Context(), actor, target); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handlePatchMember(w http.ResponseWriter, r *http.Request) {
	u, actor, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	target, err := s.Store.GetMember(r.Context(), r.PathValue("id"), r.PathValue("uid"))
	if err != nil {
		writeLookupErr(w, err, 404, "member not found")
		return
	}
	var in struct {
		Role  string `json:"role"`
		Title string `json:"title"`
	}
	_ = readJSON(r, &in)
	if in.Role != "" {
		// Only an Admin may change a role. For an API key, both the role stored on
		// the key and the owner's own role in the business must be Admin, so a key
		// made by someone who was later moved out of the Admin role cannot change roles.
		ownerRole := actor.Role
		owner, err := s.Store.GetMember(r.Context(), r.PathValue("id"), u.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeStorageErr(w, err)
			return
		}
		if err == nil {
			ownerRole = owner.Role
		} else {
			ownerRole = ""
		}
		if actor.Role != store.RoleAdmin || ownerRole != store.RoleAdmin {
			writeErr(w, 403, "only an Admin can change roles")
			return
		}
		if target.Status == store.MemberRemoved {
			writeErr(w, 400, "this person is no longer on the team, so their role cannot be changed")
			return
		}
		if err := s.Business.ChangeRole(r.Context(), actor, target, in.Role); err != nil {
			writeBizErr(w, 400, err)
			return
		}
	}
	if in.Title != "" {
		// Only an Admin may change a job title. For an API key this is the
		// owner's own role in the business, not the role stored on the key.
		ownerRole := actor.Role
		owner, err := s.Store.GetMember(r.Context(), r.PathValue("id"), u.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeStorageErr(w, err)
			return
		}
		if err == nil {
			ownerRole = owner.Role
		} else {
			ownerRole = ""
		}
		if ownerRole != store.RoleAdmin {
			writeErr(w, 403, "only an Admin can change a job title")
			return
		}
		// Permission was already checked above, so the service skips its own role check.
		if err := s.Business.ChangeTitle(r.Context(), actor, target, in.Title, true); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleEnableSpecimen(w http.ResponseWriter, r *http.Request) {
	actor, target, ok := s.targetMember(w, r)
	if !ok {
		return
	}
	if err := s.Business.EnableSpecimen(r.Context(), actor, target); err != nil {
		writeBizErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleDisableSpecimen(w http.ResponseWriter, r *http.Request) {
	actor, target, ok := s.targetMember(w, r)
	if !ok {
		return
	}
	if err := s.Business.DisableSpecimen(r.Context(), actor, target); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleCaptureSpecimen(w http.ResponseWriter, r *http.Request) {
	u, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		Method       string `json:"method"`
		SignaturePNG string `json:"signaturePng"`
		InitialsPNG  string `json:"initialsPng"`
		// Part is optional. Empty keeps the original behaviour: a new version with
		// the signature (required) and the initials as sent. "signature" or
		// "initials" replaces only that image and keeps the other one as stored.
		Part string `json:"part"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	part := strings.ToLower(strings.TrimSpace(in.Part))
	if part != "" && part != business.SpecimenPartSignature && part != business.SpecimenPartInitials {
		writeErr(w, 400, "part must be signature or initials")
		return
	}
	if part != "" {
		s.handleCaptureSpecimenPart(w, r, u, m, in.Method, part, in.SignaturePNG, in.InitialsPNG)
		return
	}
	sigBytes, _, _, err := pdf.DecodePNGDataURL(in.SignaturePNG)
	if err != nil {
		writeErr(w, 400, "signaturePng: "+err.Error())
		return
	}
	ts := specimenStamp()
	sigKey := "specimens/" + m.BusinessID + "/" + m.UserID + "/sig-" + ts + ".png"
	if err := s.Store.PutBlob(r.Context(), store.Blob{Key: sigKey, ContentType: "image/png", Bytes: sigBytes}); err != nil {
		writeErr(w, 500, "could not save specimen signature")
		return
	}
	iniKey := ""
	if strings.TrimSpace(in.InitialsPNG) != "" {
		iniBytes, _, _, err := pdf.DecodePNGDataURL(in.InitialsPNG)
		if err != nil {
			writeErr(w, 400, "initialsPng: "+err.Error())
			return
		}
		iniKey = "specimens/" + m.BusinessID + "/" + m.UserID + "/ini-" + ts + ".png"
		if err := s.Store.PutBlob(r.Context(), store.Blob{Key: iniKey, ContentType: "image/png", Bytes: iniBytes}); err != nil {
			writeErr(w, 500, "could not save specimen initials")
			return
		}
	}
	spec, err := s.Business.CaptureSpecimen(r.Context(), u, m, in.Method, sigKey, iniKey)
	if err != nil {
		writeBizErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"specimen": spec})
}

// specimenStamp makes a unique suffix for stored Specimen image keys, so two
// saves in the same second never write to the same key.
func specimenStamp() string {
	suffix, err := crypto.RandomHex(4)
	if err != nil {
		suffix = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return time.Now().UTC().Format("20060102150405") + "-" + suffix
}

func (s *Server) handleCaptureSpecimenPart(w http.ResponseWriter, r *http.Request, u store.User, m store.Member, method, part, signaturePNG, initialsPNG string) {
	dataURL, field := signaturePNG, "signaturePng"
	if part == business.SpecimenPartInitials {
		dataURL, field = initialsPNG, "initialsPng"
	}
	if strings.TrimSpace(dataURL) == "" {
		writeErr(w, 400, field+": the "+part+" image is missing; draw it or upload an image")
		return
	}
	raw, _, _, err := pdf.DecodePNGDataURL(dataURL)
	if err != nil {
		writeErr(w, 400, field+": "+err.Error())
		return
	}
	if pdf.IsBlankMark(raw) {
		writeErr(w, 400, field+": "+pdf.BlankSpecimenMessage(part))
		return
	}
	prefix := "sig-"
	if part == business.SpecimenPartInitials {
		prefix = "ini-"
	}
	key := "specimens/" + m.BusinessID + "/" + m.UserID + "/" + prefix + specimenStamp() + ".png"
	if err := s.Store.PutBlob(r.Context(), store.Blob{Key: key, ContentType: "image/png", Bytes: raw}); err != nil {
		writeErr(w, 500, "could not save specimen "+part)
		return
	}
	spec, err := s.Business.CaptureSpecimenPart(r.Context(), u, m, method, part, key)
	if err != nil {
		if errors.Is(err, business.ErrSpecimenConflict) {
			writeErrCode(w, 409, "specimen_conflict", err.Error())
			return
		}
		writeBizErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"specimen": spec})
}

// specimenImages loads the signature and initials images for stored keys.
// specimenImages loads the signature and initials images for stored keys. A
// missing image is left empty; any other storage failure is returned.
func (s *Server) specimenImages(r *http.Request, sigKey, iniKey string) (sig, ini string, copied bool, err error) {
	var sigRaw, iniRaw []byte
	if sigKey != "" {
		if b, berr := s.Store.GetBlob(r.Context(), sigKey); berr == nil {
			sigRaw = b.Bytes
			sig = pdf.SpecimenImageDataURL(b.Bytes)
		} else if !errors.Is(berr, store.ErrNotFound) {
			return "", "", false, berr
		}
	}
	if iniKey != "" {
		if b, berr := s.Store.GetBlob(r.Context(), iniKey); berr == nil {
			iniRaw = b.Bytes
			ini = pdf.SpecimenImageDataURL(b.Bytes)
		} else if !errors.Is(berr, store.ErrNotFound) {
			return "", "", false, berr
		}
	}
	return sig, ini, pdf.SpecimenImagesSame(sigRaw, iniRaw), nil
}

// handleGetSpecimen returns the caller's own current Specimen with both images.
// initialsCopiedFromSignature is true when the stored initials are the same
// picture as the signature, which happened when the earlier page saved one
// drawing as both.
func (s *Server) handleGetSpecimen(w http.ResponseWriter, r *http.Request) {
	u, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	// role, userId and totpEnabled let the Specimen page show the right notice
	// when the Specimen is not enabled, and let an Admin enable their own.
	out := map[string]any{
		"specimenEnabled":             m.SpecimenEnabled,
		"role":                        m.Role,
		"userId":                      m.UserID,
		"totpEnabled":                 u.TOTPEnabled,
		"activeVersion":               0,
		"signaturePng":                "",
		"initialsPng":                 "",
		"initialsCopiedFromSignature": false,
	}
	if spec, err := s.Store.GetSpecimen(r.Context(), m.BusinessID, m.UserID); err == nil {
		sig, ini, copied, ierr := s.specimenImages(r, spec.SignatureKey, spec.InitialsKey)
		if ierr != nil {
			writeStorageErr(w, ierr)
			return
		}
		out["activeVersion"] = spec.ActiveVersion
		out["signaturePng"] = sig
		out["initialsPng"] = ini
		out["initialsCopiedFromSignature"] = copied
		out["updatedAt"] = spec.UpdatedAt
	} else if !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleSpecimenHistory(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	vers, verr := s.Store.ListSpecimenVersions(r.Context(), m.BusinessID, m.UserID)
	if verr != nil {
		writeStorageErr(w, verr)
		return
	}
	active := 0
	if spec, err := s.Store.GetSpecimen(r.Context(), m.BusinessID, m.UserID); err == nil {
		active = spec.ActiveVersion
	} else if !errors.Is(err, store.ErrNotFound) {
		writeStorageErr(w, err)
		return
	}
	// Each entry keeps every stored field and adds both images for display.
	rows := make([]map[string]any, 0, len(vers))
	for _, v := range vers {
		sig, ini, copied, ierr := s.specimenImages(r, v.SignatureKey, v.InitialsKey)
		if ierr != nil {
			writeStorageErr(w, ierr)
			return
		}
		rows = append(rows, map[string]any{
			"businessId":                  v.BusinessID,
			"userId":                      v.UserID,
			"version":                     v.Version,
			"signatureKey":                v.SignatureKey,
			"initialsKey":                 v.InitialsKey,
			"actorId":                     v.ActorID,
			"actorName":                   v.ActorName,
			"action":                      v.Action,
			"restoredVersion":             v.RestoredVersion,
			"createdAt":                   v.CreatedAt,
			"signaturePng":                sig,
			"initialsPng":                 ini,
			"initialsCopiedFromSignature": copied,
		})
	}
	writeJSON(w, 200, map[string]any{"versions": rows, "activeVersion": active})
}

func (s *Server) handleSwapSpecimen(w http.ResponseWriter, r *http.Request) {
	u, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		Version   int    `json:"version"`
		CreatedAt string `json:"createdAt"`
	}
	_ = readJSON(r, &in)
	spec, err := s.Business.SwapSpecimen(r.Context(), u, m, in.Version, in.CreatedAt)
	if err != nil {
		writeBizErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"specimen": spec})
}

func (s *Server) handleMatcher(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	view, err := s.Business.Matcher(r.Context(), m)
	if err != nil {
		writeErr(w, 403, err.Error())
		return
	}
	writeJSON(w, 200, view)
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		UserID        string `json:"userId"`
		PersonTitle   string `json:"personTitle"`
		TemplateID    string `json:"templateId"`
		TemplateTitle string `json:"templateTitle"`
		Kind          string `json:"kind"`
	}
	_ = readJSON(r, &in)
	if err := s.Business.ResolveMismatch(r.Context(), m, in.UserID, in.PersonTitle, in.TemplateID, in.TemplateTitle, in.Kind); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	_, _, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	alerts, err := s.Store.ListTitleAlerts(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	if alerts == nil {
		alerts = []store.TitleAlert{}
	}
	writeJSON(w, 200, map[string]any{"alerts": alerts})
}

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	all, err := s.Store.ListTemplates(r.Context(), m.BusinessID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	out := []store.Template{}
	for _, t := range all {
		if business.CanUseTemplate(m, t) || m.Role == store.RoleAdmin || m.Role == store.RoleManager {
			out = append(out, t)
		}
	}
	// Lambda responses are limited to 6 MB. When many long templates would pass
	// that, the list leaves out the HTML and marks each template so the app
	// loads the full template when it is opened.
	if b, err := json.Marshal(out); err == nil && len(b) > listTemplatesHTMLLimit {
		for i := range out {
			out[i].HeaderHTML = ""
			out[i].BodyHTML = ""
			out[i].FooterHTML = ""
			out[i].HTMLOmitted = true
		}
	}
	for i := range out {
		out[i].SaveAsDraft = false
		s.enrichTemplateMeta(r.Context(), &out[i])
	}
	writeJSON(w, 200, map[string]any{"templates": out})
}

// listTemplatesHTMLLimit is the largest template list sent with full HTML.
const listTemplatesHTMLLimit = 4_500_000

func (s *Server) handleSaveTemplate(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var t store.Template
	// A long imported template can be several MB once JSON escapes <, > and &.
	if err := readJSONLimit(r, &t, 5<<20); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if tid := r.PathValue("tid"); tid != "" {
		t.ID = tid
	}
	saved, err := s.Templates.Save(r.Context(), m, b, t)
	if err != nil {
		writeTemplateLimitErr(w, err)
		return
	}
	saved.SaveAsDraft = false
	missing := pdf.TemplateMissingBlockCodes(saved.HeaderHTML, saved.BodyHTML, saved.FooterHTML, saved.Fields)
	warnings := pdf.TemplateBlockCodeWarnings(saved.Name, missing)
	if warnings == nil {
		warnings = []string{}
	}
	picPrefix := "/api/v1/businesses/" + m.BusinessID + "/pictures/"
	saved.HeaderHTML = pdf.RewritePictureSrc(saved.HeaderHTML, picPrefix)
	saved.BodyHTML = pdf.RewritePictureSrc(saved.BodyHTML, picPrefix)
	saved.FooterHTML = pdf.RewritePictureSrc(saved.FooterHTML, picPrefix)
	writeJSON(w, 200, map[string]any{"template": saved, "warnings": warnings})
}

func (s *Server) handleGetTemplate(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return
	}
	missing := pdf.TemplateMissingBlockCodes(t.HeaderHTML, t.BodyHTML, t.FooterHTML, t.Fields)
	warnings := pdf.TemplateBlockCodeWarnings(t.Name, missing)
	if warnings == nil {
		warnings = []string{}
	}
	s.enrichTemplateMeta(r.Context(), &t)
	picPrefix := "/api/v1/businesses/" + m.BusinessID + "/pictures/"
	t.HeaderHTML = pdf.RewritePictureSrc(t.HeaderHTML, picPrefix)
	t.BodyHTML = pdf.RewritePictureSrc(t.BodyHTML, picPrefix)
	t.FooterHTML = pdf.RewritePictureSrc(t.FooterHTML, picPrefix)
	writeJSON(w, 200, map[string]any{"template": t, "warnings": warnings})
}

func (s *Server) handlePublishTemplate(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	saved, problems, err := s.Templates.Publish(r.Context(), m, b, r.PathValue("tid"))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if len(problems) > 0 {
		writeJSON(w, 400, map[string]any{
			"error":    "This template is not ready to publish.",
			"code":     "publish_check",
			"problems": problems,
		})
		return
	}
	saved.SaveAsDraft = false
	picPrefix := "/api/v1/businesses/" + m.BusinessID + "/pictures/"
	saved.HeaderHTML = pdf.RewritePictureSrc(saved.HeaderHTML, picPrefix)
	saved.BodyHTML = pdf.RewritePictureSrc(saved.BodyHTML, picPrefix)
	saved.FooterHTML = pdf.RewritePictureSrc(saved.FooterHTML, picPrefix)
	writeJSON(w, 200, map[string]any{"template": saved})
}

func (s *Server) handleUnpublishTemplate(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	saved, err := s.Templates.Unpublish(r.Context(), m, r.PathValue("tid"))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	saved.SaveAsDraft = false
	picPrefix := "/api/v1/businesses/" + m.BusinessID + "/pictures/"
	saved.HeaderHTML = pdf.RewritePictureSrc(saved.HeaderHTML, picPrefix)
	saved.BodyHTML = pdf.RewritePictureSrc(saved.BodyHTML, picPrefix)
	saved.FooterHTML = pdf.RewritePictureSrc(saved.FooterHTML, picPrefix)
	writeJSON(w, 200, map[string]any{"template": saved})
}

func (s *Server) handleArchiveTemplate(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.Templates.Archive(r.Context(), m, r.PathValue("tid")); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handlePreviewTemplate(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	t, err := s.Store.GetTemplate(r.Context(), m.BusinessID, r.PathValue("tid"))
	if err != nil {
		writeLookupErr(w, err, 404, "template not found")
		return
	}
	pdfBytes, err := s.Templates.Preview(r.Context(), t)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	_, _ = w.Write(pdfBytes)
}

func (s *Server) handleListPackages(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	list, err := s.Packages.VisiblePackages(r.Context(), m, false)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	if list == nil {
		list = []store.Package{}
	}
	writeJSON(w, 200, map[string]any{"packages": list})
}

func (s *Server) handleDraftPackage(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		s.idempotentDraft(w, r, m, b, key)
		return
	}
	var in packages.DraftInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	p, auto, err := s.Packages.Draft(r.Context(), m, b, in)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	s.syncPackageToClients(r.Context(), p)
	writeJSON(w, 200, map[string]any{"package": p, "autoSign": auto})
}

func (s *Server) loadVisiblePackage(w http.ResponseWriter, r *http.Request) (store.Member, store.Package, bool) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return store.Member{}, store.Package{}, false
	}
	p, err := s.Store.GetPackage(r.Context(), m.BusinessID, r.PathValue("pid"))
	if err != nil {
		writeLookupErr(w, err, 404, "document not found")
		return store.Member{}, store.Package{}, false
	}
	var tmpls []store.Template
	if business.PackageViewNeedsTemplates(m, p) {
		var terr error
		tmpls, terr = s.Store.ListTemplates(r.Context(), m.BusinessID)
		if terr != nil {
			writeStorageErr(w, terr)
			return store.Member{}, store.Package{}, false
		}
	}
	check := p
	if p.DeletedAt != nil {
		check.DeletedAt = nil
	}
	if p.DeletedAt != nil && store.PackageFullySigned(p) {
		p.DeletedAt = nil
	}
	if !business.CanViewPackage(m, check, tmpls) {
		writeErr(w, 403, "you cannot view this document")
		return store.Member{}, store.Package{}, false
	}
	return m, p, true
}

func (s *Server) handleUpdateDraftPackage(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		Clients     []packages.ClientInput `json:"clients"`
		ClientName  string                 `json:"clientName"`
		ClientEmail string                 `json:"clientEmail"`
		ClientPhone string                 `json:"clientPhone"`
		PIN         string                 `json:"pin"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	p, err := s.Packages.UpdateDraftClients(r.Context(), m, r.PathValue("pid"), in.Clients, in.ClientName, in.ClientEmail, in.ClientPhone, in.PIN)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"package": p})
}

func (s *Server) handleUpdateDraftFields(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		Fields map[string]packages.DraftFieldInput `json:"fields"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, "invalid request")
		return
	}
	if in.Fields == nil {
		in.Fields = map[string]packages.DraftFieldInput{}
	}
	p, auto, err := s.Packages.UpdateDraftFields(r.Context(), m, r.PathValue("pid"), in.Fields)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"package": p, "autoSign": auto})
}

func (s *Server) handleGetPackage(w http.ResponseWriter, r *http.Request) {
	m, p, ok := s.loadVisiblePackage(w, r)
	if !ok {
		return
	}
	if !audit.IsViaAPI(r.Context()) {
		s.Packages.RecordView(r.Context(), m, p, "viewed_dashboard", clientIP(r), r.UserAgent())
	}
	writeJSON(w, 200, map[string]any{"package": p})
}

func (s *Server) handleSendPackage(w http.ResponseWriter, r *http.Request) {
	_, m, b, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		ClientIndex int `json:"clientIndex"`
	}
	_ = readJSON(r, &in)
	wasDraft := false
	if cur, gerr := s.Store.GetPackage(r.Context(), m.BusinessID, r.PathValue("pid")); gerr == nil && cur.Status == store.PkgDraft {
		wasDraft = true
	}
	p, err := s.Packages.SendClient(r.Context(), m, b, r.PathValue("pid"), in.ClientIndex)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	if wasDraft {
		p = s.securityService().AfterSend(r.Context(), m, b, p)
	}
	s.syncPackageToClients(r.Context(), p)
	type sendLinkView struct {
		Index     int       `json:"index"`
		Role      string    `json:"role,omitempty"`
		Name      string    `json:"name"`
		ShortCode string    `json:"shortCode"`
		Link      string    `json:"link"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	clients := p.EffectiveClients()
	links := make([]sendLinkView, 0, len(clients))
	for i, c := range clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		links = append(links, sendLinkView{
			Index:     idx,
			Role:      c.Role,
			Name:      c.Name,
			ShortCode: c.ShortCode,
			Link:      "https://signing.co.za/s/" + c.ShortCode,
			ExpiresAt: c.ExpiresAt,
		})
	}
	writeJSON(w, 200, map[string]any{
		"package": p,
		"link":    "https://signing.co.za/s/" + p.ShortCode,
		"links":   links,
	})
}

func (s *Server) handleCountersign(w http.ResponseWriter, r *http.Request) {
	u, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	// An API key signs as its owner is today: the owner's current job title,
	// role and Specimen setting, not the title stored on the key.
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		owner, err := s.Store.GetMember(r.Context(), m.BusinessID, m.UserID)
		if err != nil {
			writeLookupErr(w, err, 403, "the owner of this API key is not a member of this business")
			return
		}
		m.Title, m.Role, m.SpecimenEnabled, m.Status = owner.Title, owner.Role, owner.SpecimenEnabled, owner.Status
	}
	p, err := s.Packages.Countersign(r.Context(), m, u, r.PathValue("pid"))
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	s.syncPackageToClients(r.Context(), p)
	writeJSON(w, 200, map[string]any{"package": p})
}

func (s *Server) handleDecline(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	_ = readJSON(r, &in)
	// Decline follows the send rules: the creator, an Admin or a Manager.
	// Packages.Decline checks that, so a Manager can decline any package they may send.
	if err := s.Packages.Decline(r.Context(), m, r.PathValue("pid"), in.Reason); err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// WaitingPDFFilename is the download name of the copy made while the client
// has signed and the business has not signed yet.
const WaitingPDFFilename = "not-final-waiting-for-company-signature.pdf"

// wantsOriginalPDF reports whether the caller asked for the document exactly
// as it was sent (?original=1).
func wantsOriginalPDF(r *http.Request) bool {
	v := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("original")))
	return v == "1" || v == "true" || v == "yes"
}

func (s *Server) handleDownloadPDF(w http.ResponseWriter, r *http.Request) {
	m, p, ok := s.loadVisiblePackage(w, r)
	if !ok {
		return
	}
	if !wantsOriginalPDF(r) && packages.WaitingForCompany(p) && p.SnapshotKey != "" {
		// Made on request, never stored, and no audit line, so the finished
		// PDF and the signing record stay exactly as they would have been.
		data, err := s.Packages.WaitingCopyPDF(r.Context(), p)
		if err != nil {
			writeOpErr(w, 404, err)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `inline; filename="`+WaitingPDFFilename+`"`)
		w.Header().Set("X-Signing-Pdf-Kind", packages.PDFKindWaiting)
		if len(p.DocumentPDFs) > 0 {
			w.Header().Set("X-Signing-Pdf-Scope", "combined")
		}
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
		return
	}
	s.Packages.RecordView(r.Context(), m, p, "downloaded", clientIP(r), r.UserAgent())
	key := p.SignedPDFKey
	kind := packages.PDFKindSigned
	if key == "" || wantsOriginalPDF(r) {
		key = p.PDFKey
		kind = packages.PDFKindSent
	}
	blob, err := s.Store.GetBlob(r.Context(), key)
	if err != nil {
		writeLookupErr(w, err, 404, "pdf not ready")
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("X-Signing-Pdf-Kind", kind)
	if len(p.DocumentPDFs) > 0 {
		w.Header().Set("X-Signing-Pdf-Scope", "combined")
	}
	_, _ = w.Write(blob.Bytes)
}

func wantsAttachmentDisposition(r *http.Request) bool {
	v := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("download")))
	return v == "1" || v == "true" || v == "yes"
}

func contentDispositionHeader(r *http.Request, filename string) string {
	disp := "inline"
	if wantsAttachmentDisposition(r) {
		disp = "attachment"
	}
	return disp + `; filename="` + filename + `"`
}

func parseDocIndex(raw string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 {
		return 0, false
	}
	return n - 1, true
}

func writeDocPDFErr(w http.ResponseWriter, err error) {
	if store.IsUnavailable(err) {
		writeStorageErr(w, err)
		return
	}
	if errors.Is(err, packages.ErrDocumentNotFound) {
		writeErr(w, 404, err.Error())
		return
	}
	if errors.Is(err, packages.ErrCombinedPDFOnly) {
		writeJSON(w, 409, map[string]string{
			"error": err.Error(),
			"code":  "combined_pdf_only",
		})
		return
	}
	writeOpErr(w, 400, err)
}

func (s *Server) handleListPackageDocuments(w http.ResponseWriter, r *http.Request) {
	_, p, ok := s.loadVisiblePackage(w, r)
	if !ok {
		return
	}
	docs, split, kind, err := s.Packages.ListPackageDocuments(r.Context(), p)
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	type docItem struct {
		packages.DocumentPDFSummary
		PDFPath string `json:"pdfPath"`
	}
	items := make([]docItem, len(docs))
	for i, d := range docs {
		path := fmt.Sprintf("/v1/businesses/%s/packages/%s/documents/%d/pdf", p.BusinessID, p.ID, d.Index)
		if !split && len(docs) >= 2 {
			path = fmt.Sprintf("/v1/businesses/%s/packages/%s/pdf", p.BusinessID, p.ID)
		}
		items[i] = docItem{DocumentPDFSummary: d, PDFPath: path}
	}
	writeJSON(w, 200, map[string]any{
		"separateDocumentPdfs": split,
		"kind":                 kind,
		"zipPath":              fmt.Sprintf("/v1/businesses/%s/packages/%s/documents.zip", p.BusinessID, p.ID),
		"documents":            items,
	})
}

func (s *Server) handleDownloadDocumentPDF(w http.ResponseWriter, r *http.Request) {
	m, p, ok := s.loadVisiblePackage(w, r)
	if !ok {
		return
	}
	docIdx, valid := parseDocIndex(r.PathValue("n"))
	if !valid {
		writeErr(w, 404, packages.ErrDocumentNotFound.Error())
		return
	}
	data, kind, filename, err := s.Packages.DocumentPDFForPackage(r.Context(), p, docIdx, wantsOriginalPDF(r))
	if err != nil {
		writeDocPDFErr(w, err)
		return
	}
	if kind != packages.PDFKindWaiting {
		s.Packages.RecordView(r.Context(), m, p, "downloaded", clientIP(r), r.UserAgent())
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", contentDispositionHeader(r, filename))
	w.Header().Set("X-Signing-Pdf-Kind", kind)
	w.Header().Set("X-Signing-Pdf-Scope", "document")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleDownloadDocumentsZip(w http.ResponseWriter, r *http.Request) {
	m, p, ok := s.loadVisiblePackage(w, r)
	if !ok {
		return
	}
	data, kind, filename, err := s.Packages.BuildDocumentsZip(r.Context(), p, wantsOriginalPDF(r))
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	if kind != packages.PDFKindWaiting {
		s.Packages.RecordView(r.Context(), m, p, "downloaded", clientIP(r), r.UserAgent())
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("X-Signing-Pdf-Kind", kind)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handlePackageAudit(w http.ResponseWriter, r *http.Request) {
	_, p, ok := s.loadVisiblePackage(w, r)
	if !ok {
		return
	}
	events, err := s.Store.ListAudit(r.Context(), p.ID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	if events == nil {
		events = []store.AuditEvent{}
	}
	writeJSON(w, 200, map[string]any{"events": events})
}

func (s *Server) handleDeletePackage(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.Packages.SoftDelete(r.Context(), m, r.PathValue("pid")); err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleRestorePackage(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.Packages.Restore(r.Context(), m, r.PathValue("pid")); err != nil {
		writeOpErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleTrash(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	list, err := s.Packages.VisiblePackages(r.Context(), m, true)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	trash := []store.Package{}
	for _, p := range list {
		if store.PackageInTrash(p) {
			trash = append(trash, p)
		}
	}
	writeJSON(w, 200, map[string]any{"packages": trash})
}

func signingPIN(r *http.Request, bodyPIN string) string {
	if h := r.Header.Get("X-Signing-Pin"); h != "" {
		return h
	}
	return bodyPIN
}

func writePublicSignErr(w http.ResponseWriter, err error) {
	if store.IsUnavailable(err) {
		writeStorageErr(w, err)
		return
	}
	if errors.Is(err, packages.ErrLegacyPackage) {
		writeJSON(w, 410, map[string]string{
			"error": "This signing link was made with an older version of Signing.co.za. Please ask the sender to send you a new link.",
			"code":  "legacy_package",
		})
		return
	}
	writeErr(w, 400, err.Error())
}

type publicDocumentView struct {
	Index                     int           `json:"index"`
	TemplateID                string        `json:"templateId"`
	Name                      string        `json:"name"`
	HeaderHTML                string        `json:"headerHtml"`
	BodyHTML                  string        `json:"bodyHtml"`
	FooterHTML                string        `json:"footerHtml"`
	Fields                    []store.Field `json:"fields"`
	ClientCount               int           `json:"clientCount,omitempty"`
	ClientRoles               []string      `json:"clientRoles,omitempty"`
	RequireInitialsEveryPage  bool          `json:"requireInitialsEveryPage"`
	InitialsCorner            string        `json:"initialsCorner"`
	ExcludeFinalSignaturePage bool          `json:"excludeFinalSignaturePage"`
	Filename                  string        `json:"filename,omitempty"`
	PDFHash                   string        `json:"pdfHash,omitempty"`
	SignedHash                string        `json:"signedHash,omitempty"`
	SignedPDFAvailable        bool          `json:"signedPdfAvailable,omitempty"`
}

// publicTemplateView is the legacy "templates" entry. It carries the same
// document content as "documents" and no business, storage or routing details.
type publicTemplateView struct {
	ID                        string        `json:"id"`
	Name                      string        `json:"name"`
	Kind                      string        `json:"kind"`
	HeaderHTML                string        `json:"headerHtml"`
	BodyHTML                  string        `json:"bodyHtml"`
	FooterHTML                string        `json:"footerHtml"`
	Fields                    []store.Field `json:"fields"`
	ClientCount               int           `json:"clientCount,omitempty"`
	ClientRoles               []string      `json:"clientRoles,omitempty"`
	RequireInitialsEveryPage  bool          `json:"requireInitialsEveryPage"`
	InitialsCorner            string        `json:"initialsCorner"`
	ExcludeFinalSignaturePage bool          `json:"excludeFinalSignaturePage"`
}

type publicMarkView struct {
	FieldID     string    `json:"fieldId"`
	Kind        string    `json:"kind"`
	Method      string    `json:"method"`
	ClientIndex int       `json:"clientIndex,omitempty"`
	SignerName  string    `json:"signerName,omitempty"`
	AppliedAt   time.Time `json:"appliedAt"`
	ImagePNG    string    `json:"imagePng,omitempty"`
	Bulk        bool      `json:"bulk"`
}

type publicClientSummary struct {
	Index       int        `json:"index"`
	Role        string     `json:"role,omitempty"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
	DeclinedAt  *time.Time `json:"declinedAt,omitempty"`
}

type publicCurrentClient struct {
	Index       int        `json:"index"`
	Role        string     `json:"role,omitempty"`
	Name        string     `json:"name"`
	Consented   bool       `json:"consented"`
	OpenedAt    *time.Time `json:"openedAt,omitempty"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
	DeclinedAt  *time.Time `json:"declinedAt,omitempty"`
}

// publicPackageView is the only package information a signer sees through their
// link. It leaves out client emails and phones, other clients' links and PINs,
// who created the package, internal storage keys, and business signing details.
type publicPackageView struct {
	ID                   string                `json:"id"`
	Name                 string                `json:"name"`
	Status               string                `json:"status"`
	ShortCode            string                `json:"shortCode"`
	ExpiresAt            time.Time             `json:"expiresAt"`
	ClientName           string                `json:"clientName"`
	PINProtected         bool                  `json:"pinProtected,omitempty"`
	Consented            bool                  `json:"consented"`
	RedirectURL          string                `json:"redirectUrl"`
	Message              string                `json:"message"`
	DeclineReason        string                `json:"declineReason,omitempty"`
	DeclinedBy           string                `json:"declinedBy,omitempty"`
	DeletedAt            *time.Time            `json:"deletedAt,omitempty"`
	SignedPDF            bool                  `json:"signedPdfAvailable,omitempty"`
	SeparateDocumentPDFs bool                  `json:"separateDocumentPdfs,omitempty"`
	Clients              []publicClientSummary `json:"clients,omitempty"`
}

func publicClientsOf(p store.Package) []publicClientSummary {
	clients := p.EffectiveClients()
	out := make([]publicClientSummary, 0, len(clients))
	for i, c := range clients {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		st := "waiting"
		if c.DeclinedAt != nil {
			st = "declined"
		} else if c.CompletedAt != nil {
			st = "signed"
		} else if c.OpenedAt != nil {
			st = "opened"
		}
		out = append(out, publicClientSummary{
			Index:       idx,
			Role:        c.Role,
			Name:        c.Name,
			Status:      st,
			CompletedAt: c.CompletedAt,
			DeclinedAt:  c.DeclinedAt,
		})
	}
	return out
}

func publicPackage(p store.Package) publicPackageView {
	signedAvail := p.Status == store.PkgSigned && p.SignedPDFKey != ""
	if !signedAvail && p.Status == store.PkgSigned && len(p.DocumentPDFs) > 0 {
		signedAvail = true
		for _, d := range p.DocumentPDFs {
			if d.SignedPDFKey == "" {
				signedAvail = false
				break
			}
		}
	}
	if p.DeletedAt != nil && store.PackageFullySigned(p) {
		p.DeletedAt = nil
	}
	return publicPackageView{
		ID: p.ID, Name: p.Name, Status: p.Status, ShortCode: p.ShortCode, ExpiresAt: p.ExpiresAt,
		ClientName: p.ClientName, PINProtected: p.PINProtected || p.PINHash != "", Consented: p.Consented,
		RedirectURL: p.RedirectURL, Message: p.Message, DeclineReason: p.DeclineReason, DeclinedBy: p.DeclinedBy,
		DeletedAt: p.DeletedAt, SignedPDF: signedAvail,
		SeparateDocumentPDFs: len(p.DocumentPDFs) > 0,
		Clients:              publicClientsOf(p),
	}
}

func publicPackageForClient(p store.Package, c store.PackageClient) publicPackageView {
	v := publicPackage(p)
	if c.ShortCode != "" {
		v.ShortCode = c.ShortCode
	}
	if !c.ExpiresAt.IsZero() {
		v.ExpiresAt = c.ExpiresAt
	}
	if c.Name != "" {
		v.ClientName = c.Name
	}
	v.PINProtected = c.PINProtected || c.PINHash != ""
	v.Consented = c.Consented
	return v
}

func isPersonalFieldType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "idpassport", "phone", "email":
		return true
	}
	return false
}

func maskPersonalValue(val string) string {
	r := []rune(strings.TrimSpace(val))
	if len(r) == 0 {
		return ""
	}
	if len(r) <= 4 {
		return "Filled in"
	}
	return "••••••" + string(r[len(r)-3:])
}

func (s *Server) handlePublicSign(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.IncrRate(r.Context(), "sign:"+clientIP(r), time.Minute, s.Cfg.RateSignLimit); err != nil {
		rateLimited(w, err, "", "too many requests")
		return
	}
	pin := signingPIN(r, "")
	p, snap, err := s.Packages.PublicOpen(r.Context(), r.PathValue("code"), pin, clientIP(r), r.UserAgent())
	if err != nil {
		writePublicSignErr(w, err)
		return
	}
	code := r.PathValue("code")
	if pin != "" {
		s.setSigningPINCookie(w, code)
	}
	currentClient, currentIdx, _ := p.ClientByCode(code)
	if currentIdx <= 0 {
		currentIdx = 1
	}
	docSummaries, _, _, _ := s.Packages.ListPackageDocuments(r.Context(), p)
	docs := make([]publicDocumentView, 0, len(snap.Documents))
	tmpls := make([]publicTemplateView, 0, len(snap.Documents))
	fieldDefByID := map[string]store.Field{}
	for i, d := range snap.Documents {
		if !d.IncludesClient(currentIdx) {
			continue
		}
		picPrefix := "/api/v1/sign/" + code + "/pictures/"
		cleanHeader := pdf.RewritePictureSrc(pdf.SanitizeHTML(d.HeaderHTML), picPrefix)
		cleanBody := pdf.RewritePictureSrc(pdf.SanitizeHTML(d.BodyHTML), picPrefix)
		cleanFooter := pdf.RewritePictureSrc(pdf.SanitizeHTML(d.FooterHTML), picPrefix)
		fields := d.Fields
		if fields == nil {
			fields = []store.Field{}
		}
		for _, f := range fields {
			fieldDefByID[f.ID] = f
		}
		dv := publicDocumentView{
			Index:                     i + 1,
			TemplateID:                d.TemplateID,
			Name:                      d.Name,
			HeaderHTML:                cleanHeader,
			BodyHTML:                  cleanBody,
			FooterHTML:                cleanFooter,
			Fields:                    fields,
			ClientCount:               d.EffectiveClientCount(),
			ClientRoles:               d.ClientRoles,
			RequireInitialsEveryPage:  d.RequireInitialsEveryPage,
			InitialsCorner:            d.InitialsCorner,
			ExcludeFinalSignaturePage: d.ExcludeFinalSignaturePage,
		}
		if i < len(docSummaries) {
			dv.Filename = docSummaries[i].Filename
			dv.PDFHash = docSummaries[i].PDFHash
			dv.SignedHash = docSummaries[i].SignedHash
			dv.SignedPDFAvailable = docSummaries[i].SignedPDFAvailable
		}
		docs = append(docs, dv)
		tmpls = append(tmpls, publicTemplateView{
			ID:                        d.TemplateID,
			Name:                      d.Name,
			Kind:                      d.Kind,
			HeaderHTML:                cleanHeader,
			BodyHTML:                  cleanBody,
			FooterHTML:                cleanFooter,
			Fields:                    fields,
			ClientCount:               d.EffectiveClientCount(),
			ClientRoles:               d.ClientRoles,
			RequireInitialsEveryPage:  d.RequireInitialsEveryPage,
			InitialsCorner:            d.InitialsCorner,
			ExcludeFinalSignaturePage: d.ExcludeFinalSignaturePage,
		})
	}
	values := make(map[string]store.FieldValue, len(p.Fields))
	var maskedFields []string
	for fid, fv := range p.Fields {
		if f, ok := fieldDefByID[fid]; ok {
			fIdx := store.PartyClientIndex(f.Party)
			if fIdx >= 1 && fIdx != currentIdx && isPersonalFieldType(f.Type) && strings.TrimSpace(fv.Value) != "" {
				masked := fv
				masked.Value = maskPersonalValue(fv.Value)
				values[fid] = masked
				maskedFields = append(maskedFields, fid)
				continue
			}
		}
		values[fid] = fv
	}
	marks := make([]publicMarkView, 0, len(p.Marks))
	for _, m := range p.Marks {
		imgPNG := ""
		if m.ImageKey != "" {
			if blob, berr := s.Store.GetBlob(r.Context(), m.ImageKey); berr == nil && len(blob.Bytes) > 0 {
				imgPNG = "data:image/png;base64," + base64.StdEncoding.EncodeToString(blob.Bytes)
			} else if berr != nil && !errors.Is(berr, store.ErrNotFound) {
				writeStorageErr(w, berr)
				return
			}
		}
		marks = append(marks, publicMarkView{
			FieldID:     m.FieldID,
			Kind:        m.Kind,
			Method:      m.Method,
			ClientIndex: m.ClientIndex,
			SignerName:  m.SignerName,
			AppliedAt:   m.AppliedAt,
			ImagePNG:    imgPNG,
			Bulk:        m.Bulk,
		})
	}
	biz, berr := s.Store.GetBusiness(r.Context(), p.BusinessID)
	if berr != nil && !errors.Is(berr, store.ErrNotFound) {
		writeStorageErr(w, berr)
		return
	}
	resp := map[string]any{
		"package":   publicPackageForClient(p, currentClient),
		"templates": tmpls,
		"documents": docs,
		"values":    values,
		"marks":     marks,
		"clients":   publicClientsOf(p),
		"currentClient": publicCurrentClient{
			Index:       currentIdx,
			Role:        currentClient.Role,
			Name:        currentClient.Name,
			Consented:   currentClient.Consented,
			OpenedAt:    currentClient.OpenedAt,
			CompletedAt: currentClient.CompletedAt,
			DeclinedAt:  currentClient.DeclinedAt,
		},
		"business": map[string]any{"name": biz.Name, "brandColor": biz.BrandColor, "hasLogo": strings.TrimSpace(biz.LogoKey) != ""},
		// packageBlockLookup: header, footer and body codes may use a block
		// from another agreement of the package, as the PDF does.
		"packageBlockLookup": pdf.PackageHeaderFooterFor(snap.RendererVersion),
	}
	if len(maskedFields) > 0 {
		resp["maskedFields"] = maskedFields
	}
	writeJSON(w, 200, resp)
}

func (s *Server) handlePublicDocumentPDF(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.IncrRate(r.Context(), "sign:"+clientIP(r), time.Minute, s.Cfg.RateSignLimit); err != nil {
		rateLimited(w, err, "", "too many requests")
		return
	}
	pin := signingPIN(r, "")
	pdfBytes, kind, err := s.Packages.PublicDocumentPDFChoice(r.Context(), r.PathValue("code"), pin, clientIP(r), r.UserAgent(), wantsOriginalPDF(r))
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	switch kind {
	case packages.PDFKindSigned:
		w.Header().Set("Content-Disposition", `inline; filename="signed-document.pdf"`)
	case packages.PDFKindWaiting:
		w.Header().Set("Content-Disposition", `inline; filename="`+WaitingPDFFilename+`"`)
	default:
		w.Header().Set("Content-Disposition", `inline; filename="document.pdf"`)
	}
	w.Header().Set("X-Signing-Pdf-Kind", kind)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(pdfBytes)
}

func (s *Server) handlePublicDocumentPDFByIndex(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.IncrRate(r.Context(), "sign:"+clientIP(r), time.Minute, s.Cfg.RateSignLimit); err != nil {
		rateLimited(w, err, "", "too many requests")
		return
	}
	docIdx, valid := parseDocIndex(r.PathValue("n"))
	if !valid {
		writeErr(w, 404, packages.ErrDocumentNotFound.Error())
		return
	}
	pin := signingPIN(r, "")
	pdfBytes, kind, filename, err := s.Packages.PublicDocumentPDFByIndex(r.Context(), r.PathValue("code"), pin, clientIP(r), r.UserAgent(), docIdx, wantsOriginalPDF(r))
	if err != nil {
		writeDocPDFErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", contentDispositionHeader(r, filename))
	w.Header().Set("X-Signing-Pdf-Kind", kind)
	w.Header().Set("X-Signing-Pdf-Scope", "document")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(pdfBytes)
}

func (s *Server) handlePublicDocumentsZip(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.IncrRate(r.Context(), "sign:"+clientIP(r), time.Minute, s.Cfg.RateSignLimit); err != nil {
		rateLimited(w, err, "", "too many requests")
		return
	}
	pin := signingPIN(r, "")
	zipBytes, kind, filename, err := s.Packages.PublicDocumentsZip(r.Context(), r.PathValue("code"), pin, clientIP(r), r.UserAgent(), wantsOriginalPDF(r))
	if err != nil {
		writeOpErr(w, 400, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("X-Signing-Pdf-Kind", kind)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(zipBytes)
}

func (s *Server) handlePublicConsent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PIN string `json:"pin"`
	}
	_ = readJSON(r, &in)
	if err := s.Packages.Consent(r.Context(), r.PathValue("code"), signingPIN(r, in.PIN), clientIP(r), r.UserAgent()); err != nil {
		writePublicSignErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handlePublicField(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FieldID string `json:"fieldId"`
		Value   string `json:"value"`
		PIN     string `json:"pin"`
	}
	_ = readJSON(r, &in)
	if err := s.Packages.FillField(r.Context(), r.PathValue("code"), signingPIN(r, in.PIN), in.FieldID, in.Value, clientIP(r), r.UserAgent()); err != nil {
		writePublicSignErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handlePublicMark(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FieldID  string `json:"fieldId"`
		Kind     string `json:"kind"`
		Method   string `json:"method"`
		ImagePNG string `json:"imagePng"`
		ImageKey string `json:"imageKey"`
		PIN      string `json:"pin"`
	}
	_ = readJSON(r, &in)
	if strings.TrimSpace(in.ImageKey) != "" {
		writeErr(w, 400, "client-supplied imageKey is not allowed; send imagePng")
		return
	}
	if err := s.Packages.ApplyMark(r.Context(), r.PathValue("code"), signingPIN(r, in.PIN), in.FieldID, in.Kind, in.Method, in.ImagePNG, clientIP(r), r.UserAgent(), false); err != nil {
		writePublicSignErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handlePublicMarkAll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind     string `json:"kind"`
		Method   string `json:"method"`
		ImagePNG string `json:"imagePng"`
		ImageKey string `json:"imageKey"`
		PIN      string `json:"pin"`
	}
	_ = readJSON(r, &in)
	if strings.TrimSpace(in.ImageKey) != "" {
		writeErr(w, 400, "client-supplied imageKey is not allowed; send imagePng")
		return
	}
	if err := s.Packages.ApplyAll(r.Context(), r.PathValue("code"), signingPIN(r, in.PIN), in.Kind, in.Method, in.ImagePNG, clientIP(r), r.UserAgent()); err != nil {
		writePublicSignErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handlePublicComplete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PIN string `json:"pin"`
	}
	_ = readJSON(r, &in)
	code := r.PathValue("code")
	p, err := s.Packages.CompleteClient(r.Context(), code, signingPIN(r, in.PIN), clientIP(r), r.UserAgent())
	if err != nil {
		writePublicSignErr(w, err)
		return
	}
	s.syncPackageToClients(r.Context(), p)
	c, _, _ := p.ClientByCode(code)
	writeJSON(w, 200, map[string]any{"package": publicPackageForClient(p, c), "message": "Signed. Thank you"})
}

func (s *Server) handlePublicDecline(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
		PIN    string `json:"pin"`
	}
	_ = readJSON(r, &in)
	code := r.PathValue("code")
	p, err := s.Packages.ClientDecline(r.Context(), code, signingPIN(r, in.PIN), in.Reason, clientIP(r), r.UserAgent())
	if err != nil {
		writePublicSignErr(w, err)
		return
	}
	s.syncPackageToClients(r.Context(), p)
	c, _, _ := p.ClientByCode(code)
	writeJSON(w, 200, map[string]any{"ok": true, "package": publicPackageForClient(p, c)})
}

func (s *Server) handleOGPreview(w http.ResponseWriter, r *http.Request) {
	p, err := s.Store.GetPackageByCode(r.Context(), r.PathValue("code"))
	if err != nil {
		writeLookupErr(w, err, 404, "not found")
		return
	}
	biz, berr := s.Store.GetBusiness(r.Context(), p.BusinessID)
	if berr != nil && !errors.Is(berr, store.ErrNotFound) {
		writeStorageErr(w, berr)
		return
	}
	writeJSON(w, 200, map[string]string{
		"title":       biz.Name + ": Document ready to sign on Signing.co.za",
		"description": "A document is ready for you to read and sign.",
	})
}

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if m.Role != store.RoleAdmin {
		writeErr(w, 403, "only an Admin can manage webhooks")
		return
	}
	list, err := s.Store.ListWebhooks(r.Context(), m.BusinessID)
	if err != nil {
		writeStorageErr(w, err)
		return
	}
	if list == nil {
		list = []store.Webhook{}
	}
	writeJSON(w, 200, map[string]any{"webhooks": list})
}

func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	_, m, _, ok := s.memberOf(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if m.Role != store.RoleAdmin {
		writeErr(w, 403, "only an Admin can manage webhooks")
		return
	}
	var in struct {
		URL    string   `json:"url"`
		Events []string `json:"events"`
	}
	_ = readJSON(r, &in)
	id, _ := crypto.RandomHex(8)
	secret, _ := crypto.RandomHex(16)
	wh := store.Webhook{ID: id, BusinessID: m.BusinessID, URL: in.URL, Secret: secret, Events: in.Events, CreatedAt: time.Now().UTC()}
	_ = s.Store.PutWebhook(r.Context(), wh)
	writeJSON(w, 200, map[string]any{"webhook": wh, "secret": secret})
}
func (s *Server) handleSealHash(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.IncrRate(r.Context(), "seal:"+clientIP(r), time.Minute, s.Cfg.RateSealLimit); err != nil {
		rateLimited(w, err, "", "too many requests")
		return
	}
	var in struct {
		Hash string `json:"hash"`
	}
	if err := readJSON(r, &in); err != nil || len(in.Hash) != 64 {
		writeErr(w, 400, "provide a 32-byte SHA-256 hash as hex")
		return
	}
	var digest [32]byte
	for i := 0; i < 32; i++ {
		var b byte
		for j := 0; j < 2; j++ {
			c := in.Hash[i*2+j]
			b <<= 4
			switch {
			case c >= '0' && c <= '9':
				b |= c - '0'
			case c >= 'a' && c <= 'f':
				b |= c - 'a' + 10
			case c >= 'A' && c <= 'F':
				b |= c - 'A' + 10
			}
		}
		digest[i] = b
	}
	sig, err := s.Signer.SignHash(r.Context(), digest)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"signature": crypto.SHA256Hex(string(sig))})
}

// silence unused import if context helpers expand later
var _ = context.Background

// rootIndex is the JSON shown at the API root to clients, curl and AI agents.
type rootIndex struct {
	Service           string `json:"service"`
	Status            string `json:"status"`
	Health            string `json:"health"`
	Docs              string `json:"docs"`
	DocsMarkdown      string `json:"docs_markdown"`
	OpenAPI           string `json:"openapi"`
	UserGuide         string `json:"user_guide"`
	UserGuideMarkdown string `json:"user_guide_markdown"`
	LLMs              string `json:"llms"`
}

// handleRootIndex answers GET and HEAD on the API root (s.thought.bz/ and
// signing.co.za/api/). A browser visit is sent to the API docs; everything
// else gets a small JSON index of the health check and documentation.
func (s *Server) handleRootIndex(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html") {
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "https://signing.co.za/docs", http.StatusFound)
		return
	}
	writeJSON(w, http.StatusOK, rootIndex{
		Service:           "Signing.co.za REST API",
		Status:            "ok",
		Health:            "https://s.thought.bz/health",
		Docs:              "https://signing.co.za/docs",
		DocsMarkdown:      "https://signing.co.za/docs.md",
		OpenAPI:           "https://signing.co.za/openapi.json",
		UserGuide:         "https://signing.co.za/help",
		UserGuideMarkdown: "https://signing.co.za/help.md",
		LLMs:              "https://signing.co.za/llms.txt",
	})
}

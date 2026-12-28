package store

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrConflict       = errors.New("conflict")
	ErrAuditImmutable = errors.New("audit events are append-only")
)

// Store is the persistence boundary for the signing platform.
type Store interface {
	PutUser(ctx context.Context, u User) error
	GetUser(ctx context.Context, id string) (User, error)
	GetUserByEmail(ctx context.Context, email string) (User, error)

	PutSession(ctx context.Context, s Session) error
	GetSession(ctx context.Context, id string) (Session, error)
	GetSessionByAccessHash(ctx context.Context, hash string) (Session, error)
	GetSessionByRefreshHash(ctx context.Context, hash string) (Session, error)
	GetSessionByPrevRefreshHash(ctx context.Context, hash string) (Session, error)
	ListSessionsByUser(ctx context.Context, userID string) ([]Session, error)
	ListUserSessionsAll(ctx context.Context, userID string) ([]Session, error)
	TouchUserSeen(ctx context.Context, userID string, at time.Time) error
	GetUserSeen(ctx context.Context, userID string) (time.Time, error)
	TouchAPIKeyUsed(ctx context.Context, businessID, keyID string, at time.Time) error
	ListAPIKeyUses(ctx context.Context, businessID string) (map[string]time.Time, error)
	RevokeSessionFamily(ctx context.Context, familyID string) error
	// CompareAndSwapSession writes next only if the stored session record is
	// still exactly prev. It returns false (and no error) when another write,
	// such as a logout, changed the record first. A session that is already
	// revoked is never written back as active.
	CompareAndSwapSession(ctx context.Context, prev, next Session) (bool, error)

	PutOTP(ctx context.Context, o OTP) error
	GetOTP(ctx context.Context, purpose, target string) (OTP, error)
	// CompareAndSwapOTP writes next only if the stored record still has revision
	// expectRev. expectRev 0 with exists false means "create only if absent".
	// It returns false (and no error) when another writer won the race.
	CompareAndSwapOTP(ctx context.Context, next OTP, expectRev int64, exists bool) (bool, error)

	PutMagic(ctx context.Context, m MagicLink) error
	GetMagic(ctx context.Context, tokenHash string) (MagicLink, error)

	IncrRate(ctx context.Context, key string, window time.Duration, limit int) (int, error)
	// PeekRate returns the count in the current window without adding to it.
	PeekRate(ctx context.Context, key string) (int, error)

	PutBusiness(ctx context.Context, b Business) error
	GetBusiness(ctx context.Context, id string) (Business, error)
	ListBusinessesForUser(ctx context.Context, userID string) ([]Business, error)

	PutMember(ctx context.Context, m Member) error
	GetMember(ctx context.Context, businessID, userID string) (Member, error)
	ListMembers(ctx context.Context, businessID string) ([]Member, error)
	// ListMembersWithSpecimens returns the business members and, from the same
	// read, each member's stored Specimen keyed by user ID. It is used by the
	// team list so it can say whether a Specimen is saved without one read per member.
	ListMembersWithSpecimens(ctx context.Context, businessID string) ([]Member, map[string]Specimen, error)
	ListMemberships(ctx context.Context, userID string) ([]Member, error)

	PutInvite(ctx context.Context, inv Invite) error
	GetInvite(ctx context.Context, id string) (Invite, error)
	GetInviteByTokenHash(ctx context.Context, hash string) (Invite, error)
	ListInvites(ctx context.Context, businessID string) ([]Invite, error)

	PutSpecimen(ctx context.Context, s Specimen) error
	GetSpecimen(ctx context.Context, businessID, userID string) (Specimen, error)
	// CompareAndSwapSpecimen writes next only if the stored Specimen still equals
	// prev (prev == nil means no Specimen is stored yet). It returns false, nil
	// when another write landed first, so the caller can reload and retry.
	CompareAndSwapSpecimen(ctx context.Context, next Specimen, prev *Specimen) (bool, error)
	PutSpecimenVersion(ctx context.Context, v SpecimenVersion) error
	ListSpecimenVersions(ctx context.Context, businessID, userID string) ([]SpecimenVersion, error)

	PutTemplate(ctx context.Context, t Template) error
	GetTemplate(ctx context.Context, businessID, id string) (Template, error)
	ListTemplates(ctx context.Context, businessID string) ([]Template, error)

	PutPackage(ctx context.Context, p Package) error
	GetPackage(ctx context.Context, businessID, id string) (Package, error)
	GetPackageByCode(ctx context.Context, code string) (Package, error)
	ListPackages(ctx context.Context, businessID string) ([]Package, error)
	// ListSignerIndex returns packages indexed for one verified identity key,
	// such as SIGNEREMAIL#a@example.co.za. Lookups use this index, not a table scan.
	ListSignerIndex(ctx context.Context, pk string) ([]SignerIndexEntry, error)
	GetSignerBackfillState(ctx context.Context) (SignerBackfillState, error)
	PutSignerBackfillState(ctx context.Context, st SignerBackfillState) error
	// BackfillSignerIndex copies lookup rows for packages signed before the
	// index existed. It is run once, not on every history request.
	BackfillSignerIndex(ctx context.Context) error

	AppendAudit(ctx context.Context, e AuditEvent) error
	ListAudit(ctx context.Context, packageID string) ([]AuditEvent, error)
	LastAudit(ctx context.Context, packageID string) (AuditEvent, error)

	PutAPIKey(ctx context.Context, k APIKey) error
	GetAPIKeyByHash(ctx context.Context, hash string) (APIKey, error)
	ListAPIKeys(ctx context.Context, businessID string) ([]APIKey, error)

	PutWebhook(ctx context.Context, w Webhook) error
	ListWebhooks(ctx context.Context, businessID string) ([]Webhook, error)
	GetWebhook(ctx context.Context, businessID, id string) (Webhook, error)
	DeleteWebhook(ctx context.Context, businessID, id string) error

	PutTitleAlert(ctx context.Context, a TitleAlert) error
	ListTitleAlerts(ctx context.Context, businessID string) ([]TitleAlert, error)
	ClearTitleAlerts(ctx context.Context, businessID string) error
	GetTitleAlertState(ctx context.Context, businessID string) (TitleAlertState, bool, error)
	CompareAndSwapTitleAlertState(ctx context.Context, next TitleAlertState, expectRev int64, exists bool) (bool, error)

	PutClient(ctx context.Context, c Client) error
	CompareAndSwapClient(ctx context.Context, next Client, expectRev int64, exists bool) (bool, error)
	GetClient(ctx context.Context, businessID, clientID string) (Client, error)
	ListClientsPage(ctx context.Context, businessID string, limit int, cursor string) (ClientPage, error)
	FindClientsByEmail(ctx context.Context, businessID, emailNorm string) ([]Client, error)
	FindClientsByPhone(ctx context.Context, businessID, phoneNorm string) ([]Client, error)
	ListRemovedClients(ctx context.Context, businessID string) ([]Client, error)
	ListHiddenClients(ctx context.Context, businessID string) ([]Client, error)
	AppendClientHistory(ctx context.Context, e ClientHistoryEvent) error
	ListClientHistory(ctx context.Context, businessID, clientID string, limit int) ([]ClientHistoryEvent, error)
	PutClientMerge(ctx context.Context, snap ClientMergeSnapshot) error
	GetClientMerge(ctx context.Context, businessID, mergeID string) (ClientMergeSnapshot, error)
	ListClientMerges(ctx context.Context, businessID string) ([]ClientMergeSnapshot, error)
	RedactClientHistory(ctx context.Context, businessID, clientID string) error
	GetClientSyncState(ctx context.Context, businessID string) (ClientSyncState, bool, error)
	PutClientSyncState(ctx context.Context, st ClientSyncState) error
	GetClientTidyReport(ctx context.Context, businessID string) (ClientTidyReport, bool, error)
	CompareAndSwapClientTidyReport(ctx context.Context, next ClientTidyReport, expectRev int64, exists bool) (bool, error)
	GetClientsAIConsent(ctx context.Context, businessID string) (ClientsAIConsent, bool, error)
	PutClientsAIConsent(ctx context.Context, c ClientsAIConsent) error

	PutBlob(ctx context.Context, b Blob) error
	GetBlob(ctx context.Context, key string) (Blob, error)
	DeleteBlob(ctx context.Context, key string) error

	PutImportUpload(ctx context.Context, u ImportUpload) error
	GetImportUpload(ctx context.Context, businessID, uploadID string) (ImportUpload, error)
	ListImportUploads(ctx context.Context, businessID string) ([]ImportUpload, error)
	DeleteImportUpload(ctx context.Context, businessID, uploadID string) error

	RecordFeatureRequest(ctx context.Context, surface, summary string, at time.Time) error
	RecordLimitAnswer(ctx context.Context, businessID, limit, answer string, at time.Time) error
	ListFeatureRequests(ctx context.Context) ([]FeatureRequest, error)

	PutSecuritySettings(ctx context.Context, s SecuritySettings) error
	GetSecuritySettings(ctx context.Context, businessID string) (SecuritySettings, error)
	PutSecurityCheck(ctx context.Context, c SecurityCheck) error
	GetSecurityCheck(ctx context.Context, businessID, id string) (SecurityCheck, error)
	ListSecurityChecks(ctx context.Context, businessID string) ([]SecurityCheck, error)
	DeleteSecurityCheck(ctx context.Context, businessID, id string) error
	PutSecurityAlert(ctx context.Context, a SecurityAlert) error
	GetSecurityAlert(ctx context.Context, id string) (SecurityAlert, error)
	ListSecurityAlerts(ctx context.Context, businessID string) ([]SecurityAlert, error)
	PutSecurityPause(ctx context.Context, p SecurityPause) error
	ListSecurityPauses(ctx context.Context, businessID string) ([]SecurityPause, error)
	DeleteSecurityPause(ctx context.Context, businessID, id string) error
	PutSecurityPing(ctx context.Context, p SecurityPing) error
	GetSecurityPing(ctx context.Context, phone string) (SecurityPing, error)
	PutSecuritySnippetToken(ctx context.Context, t SecuritySnippetToken) error
	GetSecuritySnippetToken(ctx context.Context, tokenHash string) (SecuritySnippetToken, error)
}

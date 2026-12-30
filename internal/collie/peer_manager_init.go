package collie

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

func newPeerManager(sp *Super, db *sql.DB, secrets *SecretStore) *PeerManager {
	var roDB *sql.DB
	if sp != nil && sp.roDB != nil && (db == nil || db == sp.db) {
		roDB = sp.roDB
	}
	pm := &PeerManager{
		sp:               sp,
		db:               db,
		roDB:             roDB,
		secrets:          secrets,
		enabled:          true,
		cardMode:         "advise",
		invites:          map[string]*peerInviteRecord{},
		pendingTokens:    map[string]peerPendingToken{},
		peerBuckets:      map[string]*tokenBucket{},
		autoSendLimiters: map[string]*peerAutoSendLimiter{},
		globalBucket:     newTokenBucket(30.0/60.0, 20),
		pairAcceptBucket: newTokenBucket(peerPairAcceptRatePerMin/60.0, peerPairAcceptBurst),
		peerRatePerMin:   12,
		peerBurst:        10,
		foldWindow:       time.Minute,
		nowFn:            time.Now,
		pollWaiters:      map[string]*pollWaiter{},
		lastPollAt:       map[string]time.Time{},
		lastPollDBSync:   map[string]time.Time{},
		clientPollOnline: map[string]bool{},
		pollers:          map[string]*peerPoller{},
		pollWaitSec:      peerPollDefaultWaitSec,
		authFailStates:   map[string]*peerAuthFailState{},
	}
	pm.initIdentity()
	return pm
}

func (pm *PeerManager) readDB() *sql.DB {
	if pm == nil {
		return nil
	}
	if pm.roDB != nil {
		return pm.roDB
	}
	if pm.sp != nil && pm.sp.roDB != nil && (pm.db == nil || pm.db == pm.sp.db) {
		return pm.sp.roDB
	}
	return pm.db
}

func (pm *PeerManager) now() time.Time {
	if pm != nil && pm.nowFn != nil {
		return pm.nowFn()
	}
	return time.Now()
}

func (pm *PeerManager) initIdentity() {
	if pm == nil || pm.db == nil {
		pm.hubID = newHubID()
		pm.hubName = defaultHubDisplayName()
		pm.hubNameConfirmed = false
		pm.hubBio = ""
		pm.enabled = true
		pm.cardSecret = newPeerInviteCodeSecret()
		pm.cardMode = "advise"
		return
	}
	var id string
	if pm.db.QueryRow(`SELECT v FROM kv WHERE k='hub_id'`).Scan(&id) == nil && strings.TrimSpace(id) != "" {
		pm.hubID = strings.TrimSpace(id)
	} else {
		pm.hubID = newHubID()
		_, _ = pm.db.Exec(`INSERT INTO kv(k,v) VALUES('hub_id',?) ON CONFLICT(k) DO NOTHING`, pm.hubID)
		// Re-read in case of concurrent init.
		var persisted string
		if pm.db.QueryRow(`SELECT v FROM kv WHERE k='hub_id'`).Scan(&persisted) == nil && strings.TrimSpace(persisted) != "" {
			pm.hubID = strings.TrimSpace(persisted)
		}
	}
	var name string
	nameFound := pm.db.QueryRow(`SELECT v FROM kv WHERE k='peer_hub_name'`).Scan(&name) == nil && strings.TrimSpace(name) != ""
	if nameFound {
		pm.hubName = strings.TrimSpace(name)
	} else {
		pm.hubName = defaultHubDisplayName()
	}
	// The confirmation marker distinguishes a user-saved name from the
	// auto-generated seed. Legacy databases have peer_hub_name but no marker:
	// that key is only ever written by an explicit settings save (UI/CLI), so
	// a pre-existing persisted name is treated as confirmed and never
	// overwritten or re-flagged.
	var confirmed string
	markerFound := pm.db.QueryRow(`SELECT v FROM kv WHERE k='peer_hub_name_confirmed'`).Scan(&confirmed) == nil
	switch {
	case markerFound:
		pm.hubNameConfirmed = confirmed == "1" || strings.EqualFold(strings.TrimSpace(confirmed), "true")
	case nameFound:
		pm.hubNameConfirmed = true
	default:
		pm.hubNameConfirmed = false
	}
	// Silently upgrade an unconfirmed legacy `<prefix>的边牧` default name
	// persisted in kv while keeping hubNameConfirmed=false. Confirmed names
	// (including legacy pre-marker rows treated as confirmed above) are never
	// modified.
	if nameFound && !pm.hubNameConfirmed {
		if migrated, ok := migrateLegacyDefaultHubName(pm.hubName); ok {
			pm.hubName = migrated
			_, _ = pm.db.Exec(`INSERT INTO kv(k,v) VALUES('peer_hub_name',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, pm.hubName)
		}
	}
	// The optional one-line bio is stored verbatim (normalized on write); an
	// absent key simply means the card shows the placeholder.
	var bio string
	if pm.db.QueryRow(`SELECT v FROM kv WHERE k='peer_hub_bio'`).Scan(&bio) == nil {
		pm.hubBio = normalizePeerBio(bio)
	}
	var en string
	if pm.db.QueryRow(`SELECT v FROM kv WHERE k='peer_enabled'`).Scan(&en) == nil {
		pm.enabled = en != "0" && !strings.EqualFold(strings.TrimSpace(en), "false")
	} else {
		pm.enabled = true
	}
	var secret string
	if pm.db.QueryRow(`SELECT v FROM kv WHERE k='peer_card_secret'`).Scan(&secret) == nil && strings.TrimSpace(secret) != "" {
		pm.cardSecret = strings.TrimSpace(secret)
	} else {
		pm.cardSecret = newPeerInviteCodeSecret()
		_, _ = pm.db.Exec(`INSERT INTO kv(k,v) VALUES('peer_card_secret',?) ON CONFLICT(k) DO NOTHING`, pm.cardSecret)
		var persisted string
		if pm.db.QueryRow(`SELECT v FROM kv WHERE k='peer_card_secret'`).Scan(&persisted) == nil && strings.TrimSpace(persisted) != "" {
			pm.cardSecret = strings.TrimSpace(persisted)
		}
	}
	var cm string
	if pm.db.QueryRow(`SELECT v FROM kv WHERE k='peer_card_mode'`).Scan(&cm) == nil {
		if norm, ok := normalizePeerMode(cm); ok {
			pm.cardMode = norm
		}
	}
	if pm.cardMode == "" {
		pm.cardMode = "advise"
	}
}

func newHubID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "hub_" + hex.EncodeToString(b)
}

func newPeerToken() string {
	b := make([]byte, 32) // 256-bit
	_, _ = rand.Read(b)
	return peerTokenPrefix + hex.EncodeToString(b)
}

func newPeerMsgID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return "pm_" + hex.EncodeToString(b)
}

func newPeerInviteCodeSecret() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func isValidPeerTokenFormat(tok string) bool {
	if !strings.HasPrefix(tok, peerTokenPrefix) || len(tok) < 36 || len(tok) > 160 {
		return false
	}
	for _, r := range tok[len(peerTokenPrefix):] {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// peerHubNameMaxRunes is the single source of truth for the business-card
// display name length cap: the web input uses maxlength="40", the CLI
// `peer config --name` validates against it, and UpdateSettingsFull keeps
// the defensive rune cap for direct API callers.
const peerHubNameMaxRunes = 40

// peerBioMaxRunes caps the hub's optional one-line self intro (Collie 名片
// bio). The web input uses maxlength="80", the CLI `peer config --bio`
// validates against it, and normalizePeerBio applies the defensive cap.
const peerBioMaxRunes = 80

// peerNoteMaxRunes caps the local one-line remark attached to each peer.
// The web inline inputs use maxlength="120", `collie peer note` and the
// approve/PATCH handlers validate against it.
const peerNoteMaxRunes = 120

// normalizeOneLineText trims outer whitespace, collapses every internal run of
// whitespace (including newlines/tabs) to a single space, and truncates to
// maxRunes. It is shared by the hub bio and per-peer note so wire/DB values
// stay single-line and bounded.
func normalizeOneLineText(raw string, maxRunes int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f' {
			if !prevSpace {
				b.WriteRune(' ')
			}
			prevSpace = true
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return capRunes(strings.TrimSpace(b.String()), maxRunes)
}

func normalizePeerBio(raw string) string  { return normalizeOneLineText(raw, peerBioMaxRunes) }
func normalizePeerNote(raw string) string { return normalizeOneLineText(raw, peerNoteMaxRunes) }

// validatePeerNoteLength returns a Chinese user-facing error when raw exceeds
// the note rune cap; empty notes are always valid (they clear the remark).
func validatePeerNoteLength(raw string) error {
	if n := len([]rune(strings.TrimSpace(raw))); n > peerNoteMaxRunes {
		return fmt.Errorf("备注最长 %d 个字符（当前 %d 个 rune）", peerNoteMaxRunes, n)
	}
	return nil
}

// validatePeerBioLength returns a Chinese user-facing error when raw exceeds
// the hub bio rune cap; empty bios are always valid (they clear the card line).
func validatePeerBioLength(raw string) error {
	if n := len([]rune(strings.TrimSpace(raw))); n > peerBioMaxRunes {
		return fmt.Errorf("一句话简介最长 %d 个字符（当前 %d 个 rune）", peerBioMaxRunes, n)
	}
	return nil
}

func normalizePeerMode(mode string) (string, bool) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		return "advise", true
	}
	switch m {
	case "notify", "advise", "propose":
		return m, true
	default:
		return "", false
	}
}

func peerModeLabel(mode string) string {
	switch mode {
	case "notify":
		return "只留便签，不唤醒 Collie"
	case "propose":
		return "协查并可提议执行"
	default:
		return "只读协查与知会"
	}
}

func peerModeShortLabel(mode string) string {
	switch mode {
	case "notify":
		return "只留便签"
	case "propose":
		return "查完给方案"
	default:
		return "只读协查"
	}
}

func canonicalPeerKind(kind string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "ask":
		return "ask", true
	case "assist", "handoff":
		return "assist", true
	case "fyi":
		return "fyi", true
	case "reply":
		return "reply", true
	case "ack":
		return "ack", true
	default:
		return "", false
	}
}

func peerKindLabel(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "assist", "handoff":
		return "协助"
	case "fyi":
		return "知会"
	case "reply":
		return "回信"
	case "ack":
		return "回执"
	default:
		return "协查"
	}
}

func peerOutboundActionWord(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "ask":
		return "已发协查给"
	case "assist", "handoff":
		return "已发协助给"
	case "fyi":
		return "已发知会给"
	case "reply":
		return "已回信给"
	case "ack":
		return "已发回执给"
	default:
		return "已发给"
	}
}

// joinPeerNameBeforeCN separates a peer display name from a following Chinese
// verb/noun with a space when the name ends in an ASCII letter or digit (e.g.
// "林晓的 Collie 回执", "Alice 发来协查"), keeping CJK endings compact.
func joinPeerNameBeforeCN(name, suffix string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return suffix
	}
	if last, _ := utf8.DecodeLastRuneInString(name); isASCIIAlnum(last) {
		return name + " " + suffix
	}
	return name + suffix
}

// joinCNBeforePeerName separates a Chinese outbound verb from a following peer
// display name with a space when the name starts with an ASCII letter or digit
// (e.g. "已发知会给 Alice"), keeping CJK starts compact ("已发知会给林晓的 Collie").
func joinCNBeforePeerName(prefix, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return prefix
	}
	if first, _ := utf8.DecodeRuneInString(name); isASCIIAlnum(first) {
		return prefix + " " + name
	}
	return prefix + name
}

func formatPeerInboundSummary(peerName, kind, subject string) string {
	return fmt.Sprintf("%s：%s", joinPeerNameBeforeCN(peerName, "发来"+peerKindLabel(kind)), subject)
}

func formatPeerAckSummary(peerName, subject string) string {
	return fmt.Sprintf("%s：%s", joinPeerNameBeforeCN(peerName, "回执"), orStr(subject, "已收到"))
}

func formatPeerOutboundReceipt(kind, peerName, subject string, queuedOffline bool) string {
	return formatPeerOutboundReceiptWithOptions(kind, peerName, subject, queuedOffline, false)
}

func formatPeerOutboundReceiptWithOptions(kind, peerName, subject string, queuedOffline, autoApproved bool) string {
	actionWord := peerOutboundActionWord(kind)
	receiptSub := subject
	if strings.EqualFold(strings.TrimSpace(kind), "ack") {
		receiptSub = orStr(receiptSub, "已收到")
	}
	head := joinCNBeforePeerName(actionWord, peerName)
	switch {
	case autoApproved && queuedOffline:
		return fmt.Sprintf("%s（免确认直发 · 已暂存，待上线送达）：%s", head, receiptSub)
	case autoApproved:
		return fmt.Sprintf("%s（免确认直发）：%s", head, receiptSub)
	case queuedOffline:
		return fmt.Sprintf("%s（已暂存，待上线送达）：%s", head, receiptSub)
	default:
		return fmt.Sprintf("%s：%s", head, receiptSub)
	}
}

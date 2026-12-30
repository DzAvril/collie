package collie

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

func (s *Server) superRoutes(mux *http.ServeMux) {
	api := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.auth(h)) }
	api("GET /api/super", s.superSnapshot)
	api("GET /api/super/events", s.superEvents)
	api("POST /api/super/say", s.superSay)
	api("POST /api/super/resend", s.superResend)
	api("POST /api/super/ask-reply", s.superAskReply)
	api("POST /api/super/reply", s.superReply)
	api("POST /api/super/react", s.superReact)
	api("POST /api/super/dismiss", s.superDismiss)
	api("POST /api/super/dismiss-all", s.superDismissAll)
	api("GET /api/super/pins", s.superPins)
	api("POST /api/super/pin", s.superPin)
	api("GET "+topicListPath, s.superTopicList)
	api("GET /api/super/topics/view", s.superTopicView)
	api("POST "+topicOrganizePath, s.superTopicOrganize)
	api("POST "+topicClosePath, s.superTopicClose)
	api("POST "+topicUpdatePath, s.superTopicUpdate)
	api("POST /api/super/topics/pin", s.superTopicPin)
	api("GET /api/super/today", s.superToday)
	api("GET /api/stats/human-inputs", s.superHumanInputStats)
	api("POST /api/chat/read", s.superMarkRead)
	api("POST /api/chat/delete", s.superDeleteChat)
	api("POST /api/chat/clap", s.superClap)
	api("POST /api/chat/downvote", s.superDownvote)
	api("POST /api/super/spawn", s.superSpawn)
	api("POST /api/super/send", s.superSend)
	api("POST /api/super/queue/cancel", s.superQueueCancel)
	api("POST /api/super/report", s.superReport)
	api("POST /api/super/subscribe", s.superSubscribe)
	api("POST /api/super/stop", s.superStop)
	api("POST /api/super/answer", s.superAnswer)
	api("GET /api/super/show/{id}", s.superShow)
	api("GET /api/super/worker/{name}", s.superWorker)
	api("GET /api/super/list", s.superList)
	api("GET /api/super/triggers", s.superTriggers)
	api("GET /api/super/timers", s.superTimers)
	api("POST /api/super/timers", s.superAddTimer)
	api("PATCH /api/super/timers/{id}", s.superUpdateTimer)
	api("POST /api/super/timers/{id}/delete", s.superDeleteTimer)
	api("POST /api/super/timers/{id}/run", s.superRunTimer)
	api("GET /api/super/settings", s.superSettings)
	api("PATCH /api/super/settings", s.superPatchSettings)
	api("POST /api/super/settings", s.superSaveSettings)
	api("POST /api/super/seen", s.superSeen)
	api("POST /api/super/typing", s.superTyping)
	api("GET /api/super/lark", s.superLark)
	api("GET /api/super/earlier", s.superEarlier)
	api("GET /api/super/search", s.superSearch)
	api("GET /api/super/notebook", s.superNotebook)
	api("GET /api/super/memory", s.superMemory)
	api("GET /api/super/memory/file", s.superMemoryFile)
	api("GET /api/super/memory/done", s.superMemoryDone)
	api("GET /api/super/memory/search", s.superMemorySearch)
	api("POST /api/super/memory", s.superSaveMemory)
	api("POST /api/super/memory/task-state", s.superMemoryTaskState)
	api("GET /api/memory/export", s.memoryExport)
	api("POST /api/memory/import", s.memoryImport)
	api("POST /api/super/dream", s.superDream)
	api("POST /api/super/handover", s.superHandover)
	api("POST /api/super/router/restart", s.superRestartRouter)
	api("POST /api/super/router/nudge", s.superNudgeRouter)
	api("GET /api/super/engines", s.superRouterEngines)
	api("POST /api/super/router/engine", s.superSwitchRouterEngine)
	api("POST /api/super/router/engine/cancel", s.superCancelSwitchRouterEngine)
	api("POST /api/super/router/recover", s.superRecoverRouter)
	api("GET /api/super/onboarding", s.superOnboarding)
	api("POST /api/super/onboarding/detect", s.superOnboardingDetect)
	api("GET /api/super/integrations", s.superIntegrations)
	api("POST /api/super/integrations/{kind}", s.superSaveIntegration)
	api("POST /api/super/integrations/{kind}/test", s.superTestIntegration)
	api("POST /api/super/integrations/{kind}/sample", s.superSampleIntegration)
	api("GET /api/super/integrations/{kind}/probe", s.superProbeIntegration)
	api("POST /api/super/integrations/{kind}/probe", s.superProbeIntegration)
	api("POST /api/super/integrations/feishu/pair", s.superFeishuPair)
	api("POST /api/super/integrations/feishu/onboard", s.superFeishuOnboardStart)
	api("GET /api/super/integrations/feishu/onboard", s.superFeishuOnboardStatus)
	api("DELETE /api/super/integrations/feishu/onboard", s.superFeishuOnboardCancel)
	api("POST /api/super/integrations/feishu/reply", s.superFeishuReply)
	api("POST /api/super/integrations/wechat/onboard", s.superWeChatOnboardStart)
	api("GET /api/super/integrations/wechat/onboard", s.superWeChatOnboardStatus)
	api("DELETE /api/super/integrations/wechat/onboard", s.superWeChatOnboardCancel)
	api("POST /api/super/integrations/{kind}/comment", s.superForgeComment)
	api("POST /api/super/approvals/consume", s.superConsumeApproval)
	api("POST /api/super/notify/test", s.superTestNotify)
	s.localPluginRoutes(mux)
	mux.HandleFunc("POST /hooks/{source}", s.webhook)
}

// ---------------------------------------------------------------- shared HTTP helpers

func writeJSONETag(w http.ResponseWriter, r *http.Request, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		writeJSON(w, 200, v)
		return
	}
	etag := jsonContentETag(b)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if etagMatches(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(b)
	w.Write([]byte{'\n'})
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil {
		return true
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(dst); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
		return false
	}
	return true
}

func (s *Server) hookKey() string {
	h := sha256.Sum256([]byte("collie-hooks:" + s.token))
	return hex.EncodeToString(h[:12])
}

const machineAuto = "auto"

func isAutoMachine(v string) bool {
	return strings.EqualFold(strings.TrimSpace(v), machineAuto)
}

// machineByName accepts a machine id, its display name ("" or "hub" = the
// hub's own machine), or "auto" (select the least loaded eligible machine).
func (s *Server) machineByName(n string) string {
	n = strings.TrimSpace(n)
	if n == "" || n == "hub" || n == "local" {
		return ""
	}
	if isAutoMachine(n) {
		return machineAuto
	}
	for _, m := range s.herdr.Machines() {
		if m.ID == n || strings.EqualFold(m.Name, n) || (strings.TrimSpace(m.Alias) != "" && strings.EqualFold(strings.TrimSpace(m.Alias), n)) {
			return m.ID
		}
	}
	return n
}

// modelNameRe: model ids and effort names go onto a command line as one argument.
var modelNameRe = regexp.MustCompile(`^[A-Za-z0-9._:/@\[\]=,-]{0,120}$`)

func (sp *Super) settingsSnapshotLocked() Settings {
	st := sp.st.Settings
	st.RouterArgs = slices.Clone(st.RouterArgs)
	st.RouterFallbackOn = slices.Clone(st.RouterFallbackOn)
	st.EngineOverrides = cloneEngineOverrides(st.EngineOverrides)
	st.EngineDefaultEfforts = maps.Clone(st.EngineDefaultEfforts)
	st.EngineMaxConcurrent = maps.Clone(st.EngineMaxConcurrent)
	st.MorningBrief, st.WeeklyReview, st.StaleFollow, st.ProactiveCheckin = st.effectiveRoutines()
	st.AutoUpdate = newBool(st.autoUpdateEnabled())
	st.PluginSafeAutoUpdate = newBool(st.pluginSafeAutoUpdateEnabled())
	st.DelegateDecisionEnabled = newBool(st.delegateDecisionEnabled())
	st.DelegateDecisionLabel = newString(st.delegateDecisionLabel())
	return st
}

// ---------------------------------------------------------------- snapshot

type routerView struct {
	Alive  bool   `json:"alive"`
	Status string `json:"status"`
	PaneID string `json:"pane_id,omitempty"`
	Kind   string `json:"kind"`
	// QuotaKind is the resolved /api/quota agent kind backing the active router
	// session (e.g. a standalone plugin ID or shared provider/gateway kind even
	// when Kind reflects a native detect_as process kind).
	QuotaKind string `json:"quota_kind,omitempty"`
	// How full its context is (percent), and when it rotates to a fresh session.
	Context  int `json:"context,omitempty"`
	RotateAt int `json:"rotate_at"`
	// Exact token usage behind Context, for the header popover.
	ContextUsed   int  `json:"context_used,omitempty"`
	ContextWindow int  `json:"context_window,omitempty"`
	Handover      bool `json:"handover,omitempty"`
	Dreaming      bool `json:"dreaming,omitempty"`
	// It has already replied this turn, and is only wrapping up (memory…).
	Replied bool `json:"replied,omitempty"`
	// QueuedChat is true when at least one human chat message is queued (or just
	// delivered and awaiting router pickup) independently of the active turn.
	QueuedChat bool `json:"queued_chat,omitempty"`
	// TurnKind distinguishes human-chat turns ("chat") from background worker/timer/system turns ("background").
	TurnKind string `json:"turn_kind,omitempty"`
	// ThinkingTopics lists active normalized topic keys and root entry IDs for
	// the router's current chat turn or queued human chat. Nil (omitted) when
	// idle; non-nil (possibly empty []) while chat thinking/queued so topic views
	// can hide #super-working for unrelated topics or untagged general messages.
	ThinkingTopics *[]string `json:"thinking_topics,omitempty"`
	// Activity is "retrying" only while the router is silently retrying a failed
	// human chat turn; normal thinking copy rotates client-side. Never persisted
	// to Entries or pushed to Feishu.
	Activity string `json:"activity,omitempty"`
	// TurnStartedAt and LastProgressAt expose the active router turn start and
	// watchRouter's latest progressHash screen-change timestamp; Health classifies
	// the active turn into "active" | "slow" | "stuck" using StallMinutes.
	TurnStartedAt  *time.Time `json:"turn_started_at,omitempty"`
	LastProgressAt *time.Time `json:"last_progress_at,omitempty"`
	StallMinutes   int        `json:"stall_minutes,omitempty"`
	Health         string     `json:"health,omitempty"`
	Nudged         bool       `json:"nudged,omitempty"`
	// SilentAck is an ephemeral signal broadcast for ~15s after a human chat
	// turn settles cleanly without a Collie reply, letting live clients play
	// the brief in-place "Noted" transition.
	SilentAck *routerSilentAckState `json:"silent_ack,omitempty"`
	// The model and effort it runs with ("" = the agent's own default), and
	// whether the settings have changed since it started.
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Pending bool   `json:"pending,omitempty"`
	// Error is the classified last router launch/turn failure for the Style A
	// onboarding fail state; nil once the router is healthy or a switch/restart
	// clears it.
	Error *RouterErrorView `json:"error,omitempty"`
	// FallbackActive is true while the router is temporarily running on the
	// configured fallback after deterministic quota exhaustion; PrimaryKind and
	// PrimaryModel retain the user's original preference so the header can offer
	// a one-click return once quota resets.
	FallbackActive bool   `json:"fallback_active,omitempty"`
	FallbackReason string `json:"fallback_reason,omitempty"`
	PrimaryKind    string `json:"primary_kind,omitempty"`
	PrimaryModel   string `json:"primary_model,omitempty"`
	// PendingSwitch is non-nil while a cross-engine switch is queued behind an
	// active router turn and will automatically hand over once the turn settles.
	PendingSwitch *PendingEngineSwitchView `json:"pending_switch,omitempty"`
}

type routerSilentAckState struct {
	Seq     uint64    `json:"seq"`
	Entries []string  `json:"entries,omitempty"`
	At      time.Time `json:"at"`
}

const routerSilentAckTTL = 15 * time.Second

type superView struct {
	ChatRevision   int        `json:"chat_revision,omitempty"`
	DeletedEntries []string   `json:"deleted_entries,omitempty"`
	Router         routerView `json:"router"`
	Earlier        bool       `json:"earlier,omitempty"` // older chat than Entries: /api/super/earlier
	// Pending: active Collie --opt and hot (<24h, unscheduled) --check messages in chat:main.
	Pending []PendingItem `json:"pending"`
	// Todos: open --check cards parked in the notebook (aged >=24h or with a future reminder).
	Todos []PendingItem `json:"todos,omitempty"`
	// PinnedTopics: topic titles/keys manually pinned by the human, preserving pin order.
	PinnedTopics []string `json:"pinned_topics"`
	// WaitingTimers: earliest next_run per topic for active one-shot main-chat timers.
	WaitingTimers []WaitingTimerView `json:"waiting_timers,omitempty"`
	// MsgStates maps entry_id -> live lifecycle state (queued | processing | missed)
	// for unclosed active human chat:main messages. Replied messages are omitted.
	MsgStates map[string]MsgStateView `json:"msg_states,omitempty"`
	// LastReadEntryID: persisted main-chat timeline divider watermark shared across devices.
	LastReadEntryID string `json:"last_read_entry_id,omitempty"`
	// TopicReadFloor: baseline watermark below which topics without an explicit cursor are read.
	TopicReadFloor        string `json:"topic_read_floor,omitempty"`
	EndedWorkersTotal     int    `json:"ended_workers_total,omitempty"`
	EndedWorkersOmitted   int    `json:"ended_workers_omitted,omitempty"`
	EndedWorkersTruncated bool   `json:"ended_workers_truncated,omitempty"`
	Queued                int    `json:"queued"`
	// QueuedRouter: those waiting for Collie itself, not for a worker.
	QueuedRouter int  `json:"queued_router"`
	Paused       bool `json:"paused"`
	// Follow: the next time Collie set itself to look at something again.
	Follow *followView `json:"follow,omitempty"`
	// TimersCount: total number of enabled scheduled timers for sidebar overview.
	TimersCount int `json:"timers_count,omitempty"`
	// IntegrationsSummary: live counts of connected/error integrations for sidebar & UI badges.
	IntegrationsSummary *IntegrationsSummary `json:"integrations_summary,omitempty"`
	// PeersSummary: live counts of paired peer hubs for UI card & SSE updates.
	PeersSummary *PeersSummary `json:"peers_summary,omitempty"`
	// PluginsSummary: cached counts of local plugins for sidebar & UI badges.
	PluginsSummary *LocalPluginsSummary `json:"plugins_summary,omitempty"`
	// PairedBrowsers: count of paired phone/browser devices (used to suppress desktop-only mobile connect nudges).
	PairedBrowsers int `json:"paired_browsers,omitempty"`
	// NotifyConfigured: true when a legacy webhook or Lark notification channel is configured.
	NotifyConfigured bool `json:"notify_configured,omitempty"`
	// PendingUpdate surfaces an active queued/pre-downloading/restarting Hub update.
	PendingUpdate *PendingUpdateView `json:"pending_update,omitempty"`
	// UpdateError surfaces a brief failure notice when a manual queued update fails pre-download/rename.
	UpdateError *UpdateErrorView `json:"update_error,omitempty"`
	// TasksSig is a lightweight signature (count + mtime hash) of memory/tasks/*.md
	// so live clients refresh the notebook automatically on background task edits.
	TasksSig string `json:"tasks_sig,omitempty"`
	// DelegateDecision carries cross-device preference for the single
	// decision-bar delegate button (enabled flag + optional custom copy).
	DelegateDecision *DelegateDecisionPrefView `json:"delegate_decision,omitempty"`
	// Kept at the end of superView so the SSE broadcaster can splice or omit
	// rarely-changing heavy collections in O(1) without a second json.Marshal
	// pass while keeping fullJSON byte-for-byte identical to json.Marshal(sv).
	Pinned                    []PinnedItem            `json:"pinned"`
	PinnedUnchanged           bool                    `json:"pinned_unchanged,omitempty"`
	Workers                   []*Worker               `json:"workers"`
	WorkersUnchanged          bool                    `json:"workers_unchanged,omitempty"`
	WorkersPatch              []*Worker               `json:"workers_patch,omitempty"`
	Entries                   []*Entry                `json:"entries"`
	EntriesUnchanged          bool                    `json:"entries_unchanged,omitempty"`
	Topics                    []SuperTopicView        `json:"topics,omitempty"`
	TopicsUnchanged           bool                    `json:"topics_unchanged,omitempty"`
	TopicsPatch               []SuperTopicView        `json:"topics_patch,omitempty"`
	Threads                   []SuperTopicView        `json:"threads,omitempty"`
	ThreadsUnchanged          bool                    `json:"threads_unchanged,omitempty"`
	EndedWorkerIndex          []EndedWorkerIndexEntry `json:"ended_worker_index,omitempty"`
	EndedWorkerIndexUnchanged bool                    `json:"ended_worker_index_unchanged,omitempty"`
	// TopicReadCursors: per-topic read cursors (topicKey | rootID -> last_read_entry_id).
	TopicReadCursors          map[string]string `json:"topic_read_cursors,omitempty"`
	TopicReadCursorsUnchanged bool              `json:"topic_read_cursors_unchanged,omitempty"`
	// UIPrefs carries Hub-synced whitelisted appearance & copy preferences
	// (coat palette, thinking phrase style/custom list, delegate button copy).
	UIPrefs          *UIPrefsView `json:"ui_prefs,omitempty"`
	UIPrefsUnchanged bool         `json:"ui_prefs_unchanged,omitempty"`
}

type DelegateDecisionPrefView struct {
	Enabled bool   `json:"enabled"`
	Label   string `json:"label,omitempty"`
}

type followView struct {
	Next     time.Time `json:"next"`
	NextText string    `json:"next_text"` // what it will look at then
}

// EndedWorkerIndexEntry carries minimal metadata for ended workers within the
// 12h snapshot window that fall beyond superDefaultEndedWorkersCap (capped at
// superDefaultEndedWorkerIndexCap on default /api/super and SSE; ?workers=all
// returns all workers). Redundant constant fields (ended=true, session_key
// derivable from (machine, session)) are omitted and timestamps use Unix
// seconds to keep first-frame payloads compact while retaining full sidebar
// session filtering, task search, inline worker chips, and memory crew links.
type EndedWorkerIndexEntry struct {
	Name      string `json:"name"`
	Label     string `json:"label,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Machine   string `json:"machine,omitempty"`
	Status    string `json:"status"`
	Stopped   bool   `json:"stopped,omitempty"`
	Aborted   bool   `json:"aborted,omitempty"`
	Session   string `json:"session,omitempty"`
	CreatedBy string `json:"created_by,omitempty"`
	CreatedAt int64  `json:"created_at,omitempty"`
	EndedAt   int64  `json:"ended_at,omitempty"`
	Topic     string `json:"topic,omitempty"`
}

func unixSecOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	u := t.Unix()
	if u <= 0 {
		return 0
	}
	return u
}

func endedWorkerIndexEntry(cp *Worker) EndedWorkerIndexEntry {
	return EndedWorkerIndexEntry{
		Name:      cp.Name,
		Label:     cp.Label,
		Kind:      cp.Kind,
		Machine:   cp.Machine,
		Status:    cp.Status,
		Stopped:   cp.Stopped,
		Aborted:   isWorkerAborted(cp),
		Session:   cp.Session,
		CreatedBy: cp.CreatedBy,
		CreatedAt: unixSecOrZero(cp.CreatedAt),
		EndedAt:   unixSecOrZero(cp.EndedAt),
		Topic:     cp.Topic,
	}
}

const (
	// Ended workers stay in superView for 12h so sidebar/thread links keep their
	// short task summaries without shipping multi-kilobyte historical prompts or
	// final reports on every SSE tick. Default /api/super + SSE caps ended
	// workers to the 15 most recently active within the 12h window (plus up to
	// 120 compact index entries in EndedWorkerIndex); callers can opt in to all
	// ended workers via GET /api/super?workers=all, and full unslimmed details
	// always remain in store and `/api/super/worker/{name}` / `collie show`.
	superDefaultEndedWorkersCap     = 15
	superDefaultEndedWorkerIndexCap = 120
	activeWorkerTaskMaxRunes        = 400
	activeWorkerLastReportMaxRunes  = 240
	activeWorkerLastErrorMaxRunes   = 320
	activeWorkerNoteMaxRunes        = 240
	endedWorkerTaskMaxRunes         = 400
	endedWorkerOldTaskMaxRunes      = 120
	endedWorkerOldTaskAge           = time.Hour
	endedWorkerLastReportMaxRunes   = 160
	endedWorkerNoteMaxRunes         = 160
)

func clipWorkerSummaryRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || len(s) <= maxRunes || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	n := 0
	for i := range s {
		if n == maxRunes {
			return strings.TrimRight(s[:i], " \t\r\n") + "…"
		}
		n++
	}
	return s
}

func normalizeWorkerViewMeta(cp *Worker) {
	if cp == nil {
		return
	}
	model, effort, run := resolveWorkerEffectiveRun(cp)
	cp.Model = model
	cp.Effort = effort
	cp.Run = run
}

func endedWorkerRefTime(cp *Worker) time.Time {
	if cp == nil {
		return time.Time{}
	}
	ref := cp.ReportAt
	if cp.EndedAt.After(ref) {
		ref = cp.EndedAt
	}
	if cp.IdleSince != nil && cp.IdleSince.After(ref) {
		ref = *cp.IdleSince
	}
	if cp.CreatedAt.After(ref) {
		ref = cp.CreatedAt
	}
	return ref
}

func isEndedWorkerView(cp *Worker) bool {
	return cp != nil && (cp.Ended || cp.Status == "gone" || cp.Status == "stopped")
}

func slimActiveWorkerView(cp *Worker) {
	if cp == nil || isEndedWorkerView(cp) {
		return
	}
	if task := clipWorkerSummaryRunes(cp.Task, activeWorkerTaskMaxRunes); task != cp.Task {
		cp.Task = task
		cp.TaskClipped = true
	}
	if rep := clipWorkerSummaryRunes(cp.LastReport, activeWorkerLastReportMaxRunes); rep != cp.LastReport {
		cp.LastReport = rep
		cp.LastReportClipped = true
	}
	if errTxt := clipWorkerSummaryRunes(cp.LastError, activeWorkerLastErrorMaxRunes); errTxt != cp.LastError {
		cp.LastError = errTxt
		cp.LastErrorClipped = true
	}
	if note := clipWorkerSummaryRunes(cp.Note, activeWorkerNoteMaxRunes); note != cp.Note {
		cp.Note = note
		cp.NoteClipped = true
	}
}

func slimEndedWorkerView(cp *Worker, now time.Time) {
	if !isEndedWorkerView(cp) {
		return
	}
	taskMax := endedWorkerTaskMaxRunes
	if ref := endedWorkerRefTime(cp); !ref.IsZero() && now.Sub(ref) > endedWorkerOldTaskAge {
		taskMax = endedWorkerOldTaskMaxRunes
	}
	if task := clipWorkerSummaryRunes(cp.Task, taskMax); task != cp.Task {
		cp.Task = task
		cp.TaskClipped = true
	}
	if rep := clipWorkerSummaryRunes(cp.LastReport, endedWorkerLastReportMaxRunes); rep != cp.LastReport {
		cp.LastReport = rep
		cp.LastReportClipped = true
	}
	if errTxt := clipWorkerSummaryRunes(cp.LastError, endedWorkerLastReportMaxRunes); errTxt != cp.LastError {
		cp.LastError = errTxt
		cp.LastErrorClipped = true
	}
	if note := clipWorkerSummaryRunes(cp.Note, endedWorkerNoteMaxRunes); note != cp.Note {
		cp.Note = note
		cp.NoteClipped = true
	}
	cp.WorkspaceHistory = nil
}

type superExternalSummaries struct {
	integrations    IntegrationsSummary
	hasIntegrations bool
	peers           PeersSummary
	hasPeers        bool
	plugins         LocalPluginsSummary
	hasPlugins      bool
	pairedBrowsers  int
}

func (s *Server) collectSuperExternalSummaries() superExternalSummaries {
	var ext superExternalSummaries
	if s == nil {
		return ext
	}
	if sp := s.sup; sp != nil {
		if sp.plugins != nil {
			ext.plugins = sp.plugins.Summary()
			ext.hasPlugins = true
		}
		if sp.peers != nil {
			ext.peers = sp.peers.Summary()
			ext.hasPeers = true
		}
		if sp.integrations != nil {
			ext.integrations = sp.integrations.Summary()
			ext.hasIntegrations = true
		}
	}
	if s.auths != nil {
		ext.pairedBrowsers = s.auths.pairedBrowserCount()
	}
	return ext
}

type superStateOpts struct {
	allWorkers  bool
	hasTasksSig bool
	tasksSig    string
	hasExt      bool
	ext         superExternalSummaries
	now         time.Time
	liveDigest  [16]byte
	outStateRev *superStateRev
	outBcastRev *superBroadcasterRev
}

func (s *Server) superState(ctx context.Context) superView {
	return s.superStateWithOpts(ctx, superStateOpts{})
}

func (s *Server) superStateWithOpts(ctx context.Context, opts superStateOpts) superView {
	at := s.sup.now()
	live, byPane, _, _ := s.sup.liveSnapshot(ctx)
	return s.superStateFromLive(ctx, live, workerLiveSnapshot{at: at, byPane: byPane}, opts, nil)
}

func (s *Server) superStateWithLive(live map[string]liveAgent) superView {
	byPane := make(map[string]liveAgent, len(live))
	for _, a := range live {
		if a.Pane != "" {
			byPane[a.Pane] = a
		}
	}
	return s.superStateFromLive(context.Background(), live, workerLiveSnapshot{byPane: byPane}, superStateOpts{}, nil)
}

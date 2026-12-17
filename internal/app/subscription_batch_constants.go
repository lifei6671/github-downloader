package app

import "time"

// HistoryAction is a command applied to a specific preview revision.
type HistoryAction string

const (
	HistoryStop    HistoryAction = "stop"
	HistoryPause   HistoryAction = "pause"
	HistoryResume  HistoryAction = "resume"
	HistoryApprove HistoryAction = "approve"
	HistoryChoose  HistoryAction = "choose"
)

// HistoryStatus values are persisted in subscription_scan_jobs.
type HistoryStatus string

const (
	HistoryPreview  HistoryStatus = "preview"
	HistoryReady    HistoryStatus = "ready"
	HistoryWaiting  HistoryStatus = "waiting"
	HistoryPaused   HistoryStatus = "paused"
	HistoryConflict HistoryStatus = "conflict"
	HistoryFinished HistoryStatus = "finished"
	HistoryStopped  HistoryStatus = "stopped"
)

// SubscriptionReason values are also localization keys.
type SubscriptionReason string

const (
	SubscriptionChecking            SubscriptionReason = "sub_checking"
	SubscriptionIdentityError       SubscriptionReason = "sub_identity"
	SubscriptionPageError           SubscriptionReason = "sub_page_error"
	SubscriptionOversize            SubscriptionReason = "sub_oversize"
	SubscriptionScanning            SubscriptionReason = "sub_scanning"
	SubscriptionNoRelease           SubscriptionReason = "sub_no_release"
	SubscriptionPartial             SubscriptionReason = "sub_partial"
	SubscriptionRollback            SubscriptionReason = "sub_rollback"
	SubscriptionPreviewBackfill     SubscriptionReason = "sub_preview_backfill"
	SubscriptionNoMatches           SubscriptionReason = "sub_none"
	SubscriptionBatchLimit          SubscriptionReason = "sub_batch_limit"
	SubscriptionQueued              SubscriptionReason = "sub_queued"
	SubscriptionHandled             SubscriptionReason = "sub_handled"
	SubscriptionUnchanged           SubscriptionReason = "sub_unchanged"
	SubscriptionInQueue             SubscriptionReason = "sub_in_queue"
	SubscriptionAmbiguous           SubscriptionReason = "sub_ambiguous"
	SubscriptionChanged             SubscriptionReason = "sub_changed"
	SubscriptionSelectionChanged    SubscriptionReason = "sub_selection_changed"
	SubscriptionUnexpectedAsset     SubscriptionReason = "sub_unexpected_asset"
	SubscriptionLimitWait           SubscriptionReason = "sub_limit_wait"
	SubscriptionConfirmed           SubscriptionReason = "sub_confirmed"
	SubscriptionNoReason            SubscriptionReason = emptyString
	SubscriptionCooldown            SubscriptionReason = "sub_cooldown"
	SubscriptionUnavailable         SubscriptionReason = "sub_unavailable"
	SubscriptionInaccessible        SubscriptionReason = "sub_inaccessible"
	SubscriptionDestinationConflict SubscriptionReason = "sub_destination_conflict"
	SubscriptionRedownload          SubscriptionReason = "sub_redownload"
	SubscriptionPathError           SubscriptionReason = "sub_path"
	SubscriptionQueueFull           SubscriptionReason = "sub_queue"
)

type HistoryItemState string

const (
	HistoryItemPending      HistoryItemState = "sub_pending"
	HistoryItemSkipped      HistoryItemState = "sub_skipped"
	HistoryItemApproved     HistoryItemState = "sub_approved"
	HistoryItemConflict     HistoryItemState = HistoryItemState(SubscriptionDestinationConflict)
	HistoryItemInaccessible HistoryItemState = HistoryItemState(SubscriptionInaccessible)
	HistoryItemChanged      HistoryItemState = HistoryItemState(SubscriptionChanged)
	HistoryItemCanceled     HistoryItemState = "sub_canceled"
	HistoryItemFailed       HistoryItemState = "sub_failed"
	HistoryItemLinked       HistoryItemState = "sub_linked"
	HistoryItemQueued       HistoryItemState = HistoryItemState(SubscriptionQueued)
	HistoryItemCompleted    HistoryItemState = "sub_completed"
)

type subscriptionJobKind string

const (
	jobHistorical subscriptionJobKind = "historical"
	jobRecurring  subscriptionJobKind = "recurring"
)

type historyEvent string

const (
	historyScanEvent    historyEvent = "history_scan"
	historyEnqueueEvent historyEvent = "history_enqueue"
)

const (
	historyAllReleases     int64 = 0
	historyFirstIndex            = 0
	historyBudgetExhausted       = 0
	historyMinSelection          = 1
	historyRequestBudget         = 4
	historyRetryDelay            = 15 * time.Minute
	historyResumeDelay           = time.Minute
)

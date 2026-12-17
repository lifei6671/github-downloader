package store

const sqlSubscriptionIndexesV7 = `
CREATE UNIQUE INDEX subscription_active_job ON subscription_scan_jobs(repository_id,kind)
 WHERE status NOT IN ('finished','stopped');
CREATE INDEX subscription_jobs_by_repo ON subscription_scan_jobs(repository_id,kind,updated_at);
CREATE INDEX subscription_due ON subscription_scan_jobs(updated_at,retry_at)
 WHERE kind='historical' AND status='waiting';
CREATE UNIQUE INDEX subscription_intent ON subscription_assets(intent_id) WHERE intent_id<>'';
CREATE INDEX subscription_task ON subscription_assets(task_id) WHERE task_id<>'';
CREATE INDEX subscription_authority ON subscription_job_assets(repository_id,release_id,asset_id);

CREATE VIEW active_subscriptions AS
 SELECT e.id, e.repository_id, e.repo, s.revision
 FROM release_subscriptions s
 JOIN active_library_entries e ON e.id=s.entry_id AND e.repository_id=s.repository_id
 WHERE s.enabled=1 AND e.tracking=1;

CREATE TRIGGER stop_subscription AFTER UPDATE OF removed_at ON library_entries
WHEN NEW.removed_at<>-9223372036854775808 BEGIN
 UPDATE release_subscriptions SET enabled=0,revision=revision+1,config='{}' WHERE entry_id=NEW.id;
 DELETE FROM subscription_job_assets WHERE job_id IN (
  SELECT job_id FROM subscription_scan_jobs WHERE repository_id=NEW.repository_id AND kind='recurring'
 );
 DELETE FROM subscription_scan_jobs WHERE repository_id=NEW.repository_id AND kind='recurring';
END;
`

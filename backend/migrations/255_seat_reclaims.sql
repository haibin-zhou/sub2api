-- 255_seat_reclaims.sql
-- 闲置账号池：到期席位回收 / 续费分配记录，以及新客户自动开通的待补席位。只新增表与索引，可重入。
-- kind: reclaim（到期回收） / provision（付款后自动开通；account_id、subscription_id、subscription_expires_at 为空）
-- status: dry_run / open / allocated / manual
-- released_at: 该行绑回的账号在之后一次回收中已离开分组，不再视为“已记账的在位账号”。
-- waiting_since: 系统首次发现待补席位重新有了有效订阅的时间（补号排队依据），再次回收时清空。
CREATE TABLE IF NOT EXISTS seat_reclaims (
  id                      BIGSERIAL PRIMARY KEY,
  group_id                BIGINT NOT NULL,
  kind                    VARCHAR(16) NOT NULL DEFAULT 'reclaim',
  subscription_id         BIGINT,
  subscription_expires_at TIMESTAMPTZ,
  account_id              BIGINT,
  tier                    VARCHAR(16) NOT NULL,
  status                  VARCHAR(16) NOT NULL,
  previous_notes          TEXT NOT NULL DEFAULT '',
  allocated_account_id    BIGINT,
  settled_at              TIMESTAMPTZ,
  released_at             TIMESTAMPTZ,
  waiting_since           TIMESTAMPTZ,
  created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_seat_reclaims_once
  ON seat_reclaims (group_id, account_id, subscription_expires_at, (status = 'dry_run'));
CREATE INDEX IF NOT EXISTS idx_seat_reclaims_open ON seat_reclaims (group_id) WHERE status = 'open';

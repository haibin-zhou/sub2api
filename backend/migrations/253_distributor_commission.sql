-- 253_distributor_commission.sql
-- 渠道分销佣金：分销商 / 佣金明细 / 月度账单。只新增表，可重入。
CREATE TABLE IF NOT EXISTS distributors (
  id               BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE, -- = user_id
  status           VARCHAR(16)  NOT NULL DEFAULT 'active',
  kind             VARCHAR(16)  NOT NULL DEFAULT 'other',
  display_name     VARCHAR(100) NOT NULL DEFAULT '',
  low_amount_usd   DECIMAL(10,2),
  high_amount_usd  DECIMAL(10,2),
  notes            TEXT NOT NULL DEFAULT '',
  certified_by     BIGINT,
  certified_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  active_since     TIMESTAMPTZ NOT NULL DEFAULT NOW(), -- 佣金生效起点：认证/从暂停恢复时刷新
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS distributor_statements (
  id                  BIGSERIAL PRIMARY KEY,
  distributor_id      BIGINT NOT NULL REFERENCES users(id),
  period              VARCHAR(7) NOT NULL,
  settle_date         VARCHAR(10) NOT NULL,
  commission_count    INT NOT NULL DEFAULT 0,
  commission_usd      DECIMAL(12,2) NOT NULL DEFAULT 0,
  adjustment_usd      DECIMAL(12,2) NOT NULL DEFAULT 0,
  total_usd           DECIMAL(12,2) NOT NULL DEFAULT 0,
  adjustments         JSONB NOT NULL DEFAULT '[]',
  status              VARCHAR(8) NOT NULL DEFAULT 'unpaid',
  paid_at             TIMESTAMPTZ,
  paid_by             BIGINT,
  balance_record_id   BIGINT,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_distributor_statements_period ON distributor_statements(distributor_id, period);

CREATE TABLE IF NOT EXISTS distributor_commissions (
  id                  BIGSERIAL PRIMARY KEY,
  distributor_id      BIGINT NOT NULL REFERENCES users(id),
  invitee_user_id     BIGINT NOT NULL REFERENCES users(id),
  order_id            BIGINT NOT NULL REFERENCES payment_orders(id),
  plan_id             BIGINT,
  tier                VARCHAR(8) NOT NULL,
  amount_usd          DECIMAL(10,2) NOT NULL,
  order_completed_at  TIMESTAMPTZ NOT NULL,
  eligible_at         TIMESTAMPTZ NOT NULL,
  status              VARCHAR(16) NOT NULL DEFAULT 'pending',
  void_reason         TEXT NOT NULL DEFAULT '',
  statement_id        BIGINT REFERENCES distributor_statements(id),
  created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_distributor_commissions_invitee ON distributor_commissions(invitee_user_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_distributor_commissions_order ON distributor_commissions(order_id);
CREATE INDEX IF NOT EXISTS idx_distributor_commissions_dist_status ON distributor_commissions(distributor_id, status);

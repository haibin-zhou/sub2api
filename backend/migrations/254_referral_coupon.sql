-- 254_referral_coupon.sql
-- 老用户裂变（邀请得订阅减免券）：邀请奖励 / 订阅减免券 / 订单抵扣额。只新增表与列，可重入。
CREATE TABLE IF NOT EXISTS referral_rewards (
  id                  BIGSERIAL PRIMARY KEY,
  inviter_id          BIGINT NOT NULL REFERENCES users(id),
  invitee_id          BIGINT NOT NULL REFERENCES users(id),
  order_id            BIGINT NOT NULL REFERENCES payment_orders(id),
  order_completed_at  TIMESTAMPTZ NOT NULL,
  eligible_at         TIMESTAMPTZ NOT NULL,
  status              VARCHAR(16) NOT NULL DEFAULT 'pending',
  void_reason         TEXT NOT NULL DEFAULT '',
  coupon_id           BIGINT,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_referral_rewards_invitee ON referral_rewards(invitee_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_referral_rewards_order ON referral_rewards(order_id);
CREATE INDEX IF NOT EXISTS idx_referral_rewards_inviter_status ON referral_rewards(inviter_id, status);

CREATE TABLE IF NOT EXISTS subscription_coupons (
  id                 BIGSERIAL PRIMARY KEY,
  user_id            BIGINT NOT NULL REFERENCES users(id),
  source             VARCHAR(16) NOT NULL DEFAULT 'referral',
  source_ref_id      BIGINT,
  face_usd           DECIMAL(10,2) NOT NULL,
  status             VARCHAR(16) NOT NULL DEFAULT 'available',
  expires_at         TIMESTAMPTZ NOT NULL,
  order_id           BIGINT,
  discount_amount    DECIMAL(12,2),
  discount_currency  VARCHAR(8),
  reserved_at        TIMESTAMPTZ,
  used_at            TIMESTAMPTZ,
  void_reason        TEXT NOT NULL DEFAULT '',
  created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_subscription_coupons_user_status_exp ON subscription_coupons(user_id, status, expires_at);
CREATE INDEX IF NOT EXISTS idx_subscription_coupons_order ON subscription_coupons(order_id);

ALTER TABLE payment_orders ADD COLUMN IF NOT EXISTS discount_amount DECIMAL(20,2) NOT NULL DEFAULT 0;

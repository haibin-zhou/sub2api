-- 257_customer_ownership.sql
-- 销售管理一期：客户归属、归属历史、注册审核、销售联系方式。只新增对象并回填，可重入。
CREATE TABLE IF NOT EXISTS customer_owners (
  user_id    BIGINT PRIMARY KEY REFERENCES users(id),
  owner_id   BIGINT REFERENCES users(id),          -- 一级或二级分销商；NULL=待分配
  updated_by BIGINT,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_customer_owners_owner ON customer_owners(owner_id);

CREATE TABLE IF NOT EXISTS customer_owner_changes (
  id            BIGSERIAL PRIMARY KEY,
  user_id       BIGINT NOT NULL REFERENCES users(id),
  from_owner_id BIGINT,
  to_owner_id   BIGINT,
  source        VARCHAR(16) NOT NULL,              -- migrate / register / review / manager / admin
  actor_id      BIGINT,
  reason        TEXT NOT NULL DEFAULT '',
  effective_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_customer_owner_changes_user ON customer_owner_changes(user_id, effective_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS registration_reviews (
  user_id       BIGINT PRIMARY KEY REFERENCES users(id),
  status        VARCHAR(16) NOT NULL DEFAULT 'pending',   -- pending / approved / rejected
  wechat        VARCHAR(100) NOT NULL DEFAULT '',
  invite_code   VARCHAR(32) NOT NULL DEFAULT '',
  auto_approved BOOLEAN NOT NULL DEFAULT FALSE,
  submitted_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  reviewed_at   TIMESTAMPTZ,
  reviewed_by   BIGINT,
  reject_reason TEXT NOT NULL DEFAULT '',
  notified_at   TIMESTAMPTZ,
  reminded_at   TIMESTAMPTZ,
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_registration_reviews_status ON registration_reviews(status, submitted_at);

CREATE TABLE IF NOT EXISTS sales_contacts (
  user_id    BIGINT PRIMARY KEY REFERENCES users(id),
  wechat     VARCHAR(100) NOT NULL DEFAULT '',
  wechat_qr  TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 回填：邀请人是分销商的存量客户。只为本次新插入的行记一条变更，重跑不重复。
WITH ins AS (
  INSERT INTO customer_owners (user_id, owner_id)
  SELECT ua.user_id, ua.inviter_id
  FROM user_affiliates ua
  JOIN distributors d ON d.id = ua.inviter_id
  JOIN users u ON u.id = ua.user_id
  ON CONFLICT (user_id) DO NOTHING
  RETURNING user_id, owner_id
)
INSERT INTO customer_owner_changes (user_id, to_owner_id, source, effective_at)
SELECT ins.user_id, ins.owner_id, 'migrate', u.created_at
FROM ins JOIN users u ON u.id = ins.user_id;

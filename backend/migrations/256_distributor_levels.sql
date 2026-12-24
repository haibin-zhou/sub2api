-- 256_distributor_levels.sql
-- 二级分销商与续订返佣：层级字段、续订规则、佣金角色与类型。只新增列与索引（并移除被替代的唯一索引），不删数据，可重入。
ALTER TABLE distributors ADD COLUMN IF NOT EXISTS parent_id BIGINT REFERENCES users(id);
ALTER TABLE distributors ADD COLUMN IF NOT EXISTS suspended_by_admin BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX IF NOT EXISTS idx_distributors_parent ON distributors(parent_id);

-- role: direct = 直接邀请人；parent = 一级分成（source_distributor_id 为对应的二级）。存量行均为 direct。
ALTER TABLE distributor_commissions ADD COLUMN IF NOT EXISTS role VARCHAR(8) NOT NULL DEFAULT 'direct';
ALTER TABLE distributor_commissions ADD COLUMN IF NOT EXISTS source_distributor_id BIGINT;

-- 续订返佣规则：renewal_mode 为 NULL 表示一级跟随全局默认、二级不返。
ALTER TABLE distributors ADD COLUMN IF NOT EXISTS renewal_mode VARCHAR(8);
ALTER TABLE distributors ADD COLUMN IF NOT EXISTS renewal_low_usd DECIMAL(10,2);
ALTER TABLE distributors ADD COLUMN IF NOT EXISTS renewal_high_usd DECIMAL(10,2);
ALTER TABLE distributors ADD COLUMN IF NOT EXISTS renewal_percent DECIMAL(5,2);
ALTER TABLE distributors ADD COLUMN IF NOT EXISTS renewal_since TIMESTAMPTZ;
-- kind: first 首单（存量行）；renewal 续订。
ALTER TABLE distributor_commissions ADD COLUMN IF NOT EXISTS kind VARCHAR(8) NOT NULL DEFAULT 'first';

-- 先建新唯一索引，再删旧索引，任一时刻都有唯一约束保护。
-- 同一客户只有首单受唯一约束，续订可多笔。
CREATE UNIQUE INDEX IF NOT EXISTS uq_distributor_commissions_invitee_role_first ON distributor_commissions(invitee_user_id, role) WHERE kind = 'first';
CREATE UNIQUE INDEX IF NOT EXISTS uq_distributor_commissions_order_role ON distributor_commissions(order_id, role);
DROP INDEX IF EXISTS uq_distributor_commissions_invitee;
DROP INDEX IF EXISTS uq_distributor_commissions_order;
DROP INDEX IF EXISTS uq_distributor_commissions_invitee_role; -- 本迁移早期草稿建过的非部分索引
